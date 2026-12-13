package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime"
	"strings"

	"github.com/6606ai/6606codex/internal/api6606"
	"github.com/6606ai/6606codex/internal/catalog"
	"github.com/6606ai/6606codex/internal/config"
	"github.com/6606ai/6606codex/internal/installer"
	"github.com/6606ai/6606codex/internal/lockpolicy"
	"github.com/6606ai/6606codex/internal/mcpserver"
	"github.com/6606ai/6606codex/internal/secret"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const roleRootUser = 100

type App struct {
	ctx    context.Context
	client *api6606.Client
}

func NewApp() *App {
	return &App{
		client: api6606.NewClient(),
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
}

type DashboardState struct {
	Config      *config.AppConfig     `json:"config"`
	Codex       installer.CodexStatus `json:"codex"`
	Lock        lockpolicy.LockStatus `json:"lock"`
	SetupReady  bool                  `json:"setup_ready"` // 面向普通用户的简化“6606 接入就绪”状态
	LoggedIn    bool                  `json:"logged_in"`
	IsRoot      bool                  `json:"is_root"` // 仅通过本次 6606 Root 账号实时登录授予，绝不信任本地配置
	UserRole    int                   `json:"user_role"`
	Platform    string                `json:"platform"`
	DefaultURLs map[string]string     `json:"default_urls"`
}

type ActionResult struct {
	Success   bool           `json:"success"`
	Message   string         `json:"message"`
	Dashboard DashboardState `json:"dashboard"`
}

func (a *App) isRoot() bool {
	return a.client != nil && a.client.User != nil && a.client.User.Role >= roleRootUser
}

func (a *App) GetDashboard() DashboardState {
	cfg, _ := config.Load()
	syncRolePresence(cfg)
	ctx := a.bgCtx()
	codexSt := installer.Detect(ctx)
	lockSt := lockpolicy.InspectStatus()
	root := a.isRoot()
	loggedIn := a.client != nil && a.client.User != nil && a.client.User.ID > 0
	userRole := 0
	if loggedIn {
		userRole = a.client.User.Role
	}

	setupReady := lockSt.SystemLocked && lockSt.AuthHelperReady && cfg.Chat.Configured

	// 非 Root 账号严格脱敏：不向普通用户前端暴露系统策略路径、锁死明细、防 CC-Switch 状态与内部接口配置
	viewCfg := *cfg
	viewLock := lockSt
	if !root {
		viewCfg.RemoteCatalogURL = ""
		viewCfg.OfflineDownloadURL = ""
		viewLock = lockpolicy.LockStatus{
			MCPRegistered:  lockSt.MCPRegistered,
			SkillInstalled: lockSt.SkillInstalled,
			CatalogExists:  lockSt.CatalogExists,
		}
	}

	return DashboardState{
		Config:     &viewCfg,
		Codex:      codexSt,
		Lock:       viewLock,
		SetupReady: setupReady,
		LoggedIn:   loggedIn,
		IsRoot:     root,
		UserRole:   userRole,
		Platform:   runtime.GOOS,
		DefaultURLs: map[string]string{
			"site":     config.SiteURL,
			"docs":     config.DocsURL,
			"api_main": config.MainAPIBaseURL,
			"api_cf":   config.CFAPIBaseURL,
		},
	}
}

func (a *App) bgCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func syncRolePresence(cfg *config.AppConfig) {
	check := func(role config.KeyRole, slot *config.RoleSlot) {
		if k, err := secret.Load(role); err == nil {
			slot.Configured = true
			slot.MaskedKey = secret.MaskKey(k)
		} else {
			slot.Configured = false
			slot.MaskedKey = ""
		}
	}
	check(config.RoleChat, &cfg.Chat)
	check(config.RoleImage, &cfg.Image)
	check(config.RoleVideo, &cfg.Video)
}

func (a *App) Login6606(username, password string) (*api6606.LoginResult, error) {
	res, err := a.client.Login(a.bgCtx(), username, password)
	if err != nil {
		return nil, err
	}
	if !res.Need2FA {
		cfg, _ := config.Load()
		cfg.Username = res.User.Username
		cfg.UserID = res.User.ID
		_ = config.Save(cfg)
	}
	return res, nil
}

func (a *App) Verify2FA6606(code string) (*api6606.LoginResult, error) {
	res, err := a.client.Verify2FA(a.bgCtx(), code)
	if err != nil {
		return nil, err
	}
	cfg, _ := config.Load()
	cfg.Username = res.User.Username
	cfg.UserID = res.User.ID
	_ = config.Save(cfg)
	return res, nil
}

func (a *App) Logout6606() *ActionResult {
	a.client = api6606.NewClient()
	return &ActionResult{
		Success:   true,
		Message:   "已退出当前登录状态（已保存的加密密钥不受影响）。",
		Dashboard: a.GetDashboard(),
	}
}

func (a *App) FetchGroups6606() ([]api6606.GroupItem, error) {
	return a.client.GetUserGroups(a.bgCtx())
}

// AutoBindGroupKey 按选定分组自动复用或创建 6606 令牌，并立即按密钥拉取可用模型，加密保存。
func (a *App) AutoBindGroupKey(roleStr, groupName string) (*ActionResult, error) {
	role := config.KeyRole(strings.TrimSpace(roleStr))
	if err := secret.ValidateRole(role); err != nil {
		return nil, err
	}
	tokenName := defaultTokenName(role)
	fullKey, reused, err := a.client.EnsureGroupToken(a.bgCtx(), groupName, tokenName)
	if err != nil {
		return nil, err
	}
	res, err := a.verifyAndStoreKey(role, fullKey, groupName, tokenName)
	if err != nil {
		return nil, err
	}
	action := "已自动创建并加密保存"
	if reused {
		action = "已自动复用账号内已有令牌并加密保存"
	}
	res.Message = fmt.Sprintf("%s「%s」分组密钥（共拉取到 %d 个可用模型）。", action, groupName, roleModelCount(res.Dashboard.Config, role))
	return res, nil
}

// SaveManualKey 手动填入 6606 密钥：先联网调用 /v1/models 核验真伪，再加密保存。
func (a *App) SaveManualKey(roleStr, rawKey, groupLabel string) (*ActionResult, error) {
	role := config.KeyRole(strings.TrimSpace(roleStr))
	if err := secret.ValidateRole(role); err != nil {
		return nil, err
	}
	rawKey = strings.TrimSpace(rawKey)
	if len(rawKey) < 12 || strings.ContainsAny(rawKey, " \t\r\n") {
		return nil, errors.New("密钥格式不正确，请粘贴完整的 sk-... 密钥")
	}
	if strings.TrimSpace(groupLabel) == "" {
		groupLabel = "手动填写"
	}
	res, err := a.verifyAndStoreKey(role, rawKey, strings.TrimSpace(groupLabel), "手动导入")
	if err != nil {
		return nil, err
	}
	res.Message = fmt.Sprintf("密钥核验通过并已安全保存（实时拉取到 %d 个可用模型）。", roleModelCount(res.Dashboard.Config, role))
	return res, nil
}

func (a *App) verifyAndStoreKey(role config.KeyRole, fullKey, groupName, tokenName string) (*ActionResult, error) {
	cfg, _ := config.Load()
	ctx := a.bgCtx()

	var models []string
	switch role {
	case config.RoleChat:
		all, err := api6606.ListModels(ctx, cfg.APIBaseURL(), fullKey)
		if err != nil {
			return nil, errors.New(secret.SanitizeError(err, fullKey))
		}
		models = all
	case config.RoleImage:
		imgModels, err := mcpserver.ListAvailableImageModels(ctx, cfg.APIBaseURL(), fullKey)
		if err != nil {
			return nil, errors.New(secret.SanitizeError(err, fullKey))
		}
		for _, m := range imgModels {
			models = append(models, m.Model)
		}
		if cfg.Media.DefaultImageModel == "" && len(models) > 0 {
			cfg.Media.DefaultImageModel = models[0]
		}
	case config.RoleVideo:
		vidModels, err := mcpserver.ListAvailableVideoModels(ctx, cfg.APIBaseURL(), fullKey)
		if err != nil {
			return nil, errors.New(secret.SanitizeError(err, fullKey))
		}
		for _, m := range vidModels {
			models = append(models, m.Model)
		}
		if cfg.Media.DefaultVideoModel == "" && len(models) > 0 {
			cfg.Media.DefaultVideoModel = models[0]
		}
	}

	if err := secret.Save(role, fullKey); err != nil {
		return nil, err
	}

	slot := roleSlotPtr(cfg, role)
	slot.Configured = true
	slot.MaskedKey = secret.MaskKey(fullKey)
	slot.GroupName = groupName
	slot.TokenName = tokenName
	slot.Models = models
	slot.ModelCount = len(models)
	slot.UpdatedAt = config.NowString()

	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) ClearRoleKey(roleStr string) (*ActionResult, error) {
	role := config.KeyRole(strings.TrimSpace(roleStr))
	if err := secret.ValidateRole(role); err != nil {
		return nil, err
	}
	if err := secret.Delete(role); err != nil {
		return nil, err
	}
	cfg, _ := config.Load()
	slot := roleSlotPtr(cfg, role)
	*slot = config.RoleSlot{}
	_ = config.Save(cfg)
	return &ActionResult{
		Success:   true,
		Message:   "已清除该角色保存的密钥。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) SetRoute(route string) (*ActionResult, error) {
	cfg, _ := config.Load()
	if route != "main" && route != "cf" {
		return nil, errors.New("仅支持在 6606 国内主线和 CF 加速备选线之间切换")
	}
	cfg.Route = route
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	msg := "已切换到 6606 国内直连主线（api.6606.ai），回到首页点一下「一键应用配置并启用」即可生效。"
	if route == "cf" {
		msg = "已切换到 6606 CF 全球加速备选线（cf.6606.ai），回到首页点一下「一键应用配置并启用」即可生效。"
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) SetGuideDismissed(dismissed bool) (*ActionResult, error) {
	cfg, _ := config.Load()
	cfg.GuideDismissed = dismissed
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) OpenExternalURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" {
		return errors.New("仅允许打开合法的 HTTPS 网址")
	}
	host := strings.ToLower(u.Hostname())
	if host != "6606.ai" && !strings.HasSuffix(host, ".6606.ai") && host != "openai.com" && !strings.HasSuffix(host, ".openai.com") {
		return errors.New("仅允许打开 6606.ai 官方相关页面")
	}
	if a.ctx != nil {
		wailsRuntime.BrowserOpenURL(a.ctx, u.String())
	}
	return nil
}

func (a *App) SaveMediaPreferences(media config.MediaSettings) (*ActionResult, error) {
	cfg, _ := config.Load()
	cfg.Media = media
	cfg.Normalize()
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "生图与生视频偏好已保存，Codex 下次生成时立即生效。",
		Dashboard: a.GetDashboard(),
	}, nil
}

// SaveBasicSettings 供所有用户保存基础模型偏好（不含 Root 专属配置）。
func (a *App) SaveBasicSettings(defaultChatModel, defaultReasoning string, autoSync bool) (*ActionResult, error) {
	cfg, _ := config.Load()
	cfg.DefaultChatModel = strings.TrimSpace(defaultChatModel)
	cfg.DefaultReasoning = strings.TrimSpace(defaultReasoning)
	cfg.AutoSyncModels = autoSync
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "默认模型与自动同步设置已保存。",
		Dashboard: a.GetDashboard(),
	}, nil
}

// SaveRootSettings 仅 Root 管理员账号登录后允许修改服务器下载地址与后台目录同步接口。
func (a *App) SaveRootSettings(remoteCatalogURL, offlineDownloadURL string) (*ActionResult, error) {
	if !a.isRoot() {
		return nil, errors.New("权限不足：仅 6606 Root 管理员账号可修改此项设置")
	}
	cfg, _ := config.Load()
	cfg.RemoteCatalogURL = strings.TrimSpace(remoteCatalogURL)
	cfg.OfflineDownloadURL = strings.TrimSpace(offlineDownloadURL)
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "Root 管理员高级配置已保存。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) PickOfflinePackageFile() (string, error) {
	if !a.isRoot() {
		return "", errors.New("权限不足：仅 Root 管理员可手动指定离线包")
	}
	if a.ctx == nil {
		return "", nil
	}
	filter := wailsRuntime.FileFilter{DisplayName: "官方 Codex 离线包", Pattern: "*.msix;*.msixbundle;*.dmg"}
	return wailsRuntime.OpenFileDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title:   "选择官方原版 Codex 离线安装包",
		Filters: []wailsRuntime.FileFilter{filter},
	})
}

func (a *App) PickOutputDirectory() (string, error) {
	if a.ctx == nil {
		return "", nil
	}
	return wailsRuntime.OpenDirectoryDialog(a.ctx, wailsRuntime.OpenDialogOptions{
		Title: "选择生成的图片和视频默认保存文件夹",
	})
}

// DownloadAndOpenCodexInstaller 检查当前目录是否已有离线包；没有则从服务器下载到当前目录（实时推送进度“下载 Codex 中.....”），
// 下载完成后自动帮用户打开官方安装向导窗口，剩下的由用户直接点击安装。
func (a *App) DownloadAndOpenCodexInstaller() (*ActionResult, error) {
	ctx := a.bgCtx()
	st := installer.Detect(ctx)
	if st.Installed {
		return &ActionResult{
			Success:   true,
			Message:   fmt.Sprintf("你的电脑已安装官方原版 Codex（版本 %s），无需重复下载安装。", st.Version),
			Dashboard: a.GetDashboard(),
		}, nil
	}

	emitProgress := func(p installer.DownloadProgress) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "codex:download-progress", p)
		}
	}

	// 1. 先检查软件当前目录是否已经附带/下好离线包
	pkgPath := installer.FindOfflinePackage()
	if pkgPath == "" {
		cfg, _ := config.Load()
		dlURL := installer.DefaultDownloadURL(cfg.OfflineDownloadURL)
		dstPath := installer.TargetOfflineSavePath()

		emitProgress(installer.DownloadProgress{
			Status:   "downloading",
			Percent:  0,
			FilePath: dstPath,
			Message:  "下载 Codex 中.....",
		})

		if err := installer.DownloadFileWithProgress(ctx, dlURL, dstPath, emitProgress); err != nil {
			emitProgress(installer.DownloadProgress{
				Status:  "error",
				Message: err.Error(),
			})
			return nil, err
		}
		pkgPath = dstPath
	}

	// 2. 识别到离线包下载完成，自动打开安装程序窗口，剩下的交给用户点击「安装」
	emitProgress(installer.DownloadProgress{
		Status:   "launching",
		Percent:  100,
		FilePath: pkgPath,
		Message:  "下载完成，正在为您自动打开 Codex 安装窗口...",
	})

	if err := installer.LaunchInstallerFile(ctx, pkgPath); err != nil {
		emitProgress(installer.DownloadProgress{
			Status:  "error",
			Message: err.Error(),
		})
		return nil, fmt.Errorf("安装包已下载到 %s，但自动打开失败，请到该目录双击安装: %w", pkgPath, err)
	}

	emitProgress(installer.DownloadProgress{
		Status:   "done",
		Percent:  100,
		FilePath: pkgPath,
		Message:  "安装包已打开，请在弹出的窗口中点击「安装」完成！",
	})

	return &ActionResult{
		Success:   true,
		Message:   "Codex 离线安装包已就绪并为您自动打开！请在弹出的安装窗口中点击「安装」，装完后回到这里点「刷新状态」即可。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) OpenOfficialDownload() error {
	return installer.OpenStoreInstall(a.bgCtx())
}

func (a *App) StopCodex() (*ActionResult, error) {
	if err := installer.StopRunningCodex(a.bgCtx()); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "已关闭正在运行的 Codex。",
		Dashboard: a.GetDashboard(),
	}, nil
}

// SyncChatModelsNow 按当前对话分组密钥实时拉取最新模型，并结合官方原版 Codex 内置模板重写本地目录。
func (a *App) SyncChatModelsNow() (*ActionResult, error) {
	cfg, _ := config.Load()
	chatKey, err := secret.Load(config.RoleChat)
	if err != nil {
		return nil, errors.New("请先在「账号与分组密钥」里配置 6606 对话分组密钥")
	}
	codexSt := installer.Detect(a.bgCtx())
	res, err := catalog.BuildCatalog(a.bgCtx(), cfg, chatKey, codexSt.CodexCLIPath)
	if err != nil {
		return nil, errors.New(secret.SanitizeError(err, chatKey))
	}

	if err := catalog.WriteCatalogAtomic(config.SystemCatalogPath(), res.CatalogBytes); err != nil {
		return nil, fmt.Errorf("模型列表已拉取（%d 个模型），请先点一次「一键应用配置并启用」完成初始化。", len(res.ModelSlugs))
	}

	cfg.Chat.Models = res.ModelSlugs
	cfg.Chat.ModelCount = len(res.ModelSlugs)
	cfg.DefaultChatModel = res.DefaultModel
	cfg.LastCatalogSyncAt = config.NowString()
	cfg.LastCatalogSource = res.Source + "（" + res.TemplateInfo + "）"
	cfg.LastCatalogModelCnt = len(res.ModelSlugs)
	_ = config.Save(cfg)

	_, _ = lockpolicy.ApplyUserConfig(cfg, res.DefaultModel)

	return &ActionResult{
		Success:   true,
		Message:   fmt.Sprintf("已同步最新模型：共 %d 个对话模型（默认：%s），重启 Codex 即可看到最新模型。", len(res.ModelSlugs), res.DefaultModel),
		Dashboard: a.GetDashboard(),
	}, nil
}

// ApplyLockAndActivate 一键应用配置并启用（底层自动写入防 CC-Switch 系统级规则、同步最新模型并启用生图/生视频插件）。
func (a *App) ApplyLockAndActivate(offlinePkgPath string) (*ActionResult, error) {
	cfg, _ := config.Load()
	ctx := a.bgCtx()

	chatKey, err := secret.Load(config.RoleChat)
	if err != nil {
		return nil, errors.New("请先去「账号与分组密钥」登录 6606 账号一键创建 0.4X 对话密钥，或手动填入 6606 密钥")
	}

	codexSt := installer.Detect(ctx)
	if codexSt.Running {
		return nil, errors.New("检测到 Codex 正在运行，请先点「关闭 Codex」保存工作，然后再点击启用配置")
	}
	if !codexSt.Installed {
		return nil, errors.New("尚未安装 Codex 客户端，请先点击「一键下载并安装 Codex」，在弹出窗口安装完成后再启用配置")
	}

	// 1. 按对话分组密钥实时拉取最新模型 + 提取本机官方 Codex 最新能力模板
	catRes, err := catalog.BuildCatalog(ctx, cfg, chatKey, codexSt.CodexCLIPath)
	if err != nil {
		return nil, errors.New(secret.SanitizeError(err, chatKey))
	}

	// 2. 写入系统级规则与组件（底层防 CC-Switch 切走，普通用户界面不暴露内部细节）
	if err := lockpolicy.PrepareAndApplySystemLock(cfg, catRes.CatalogBytes); err != nil {
		return nil, err
	}

	// 3. 安全更新个人配置（保留其他设置并自动备份）并启用生图/视频插件与指南
	if _, err := lockpolicy.ApplyUserConfig(cfg, catRes.DefaultModel); err != nil {
		return nil, fmt.Errorf("主配置已完成，但启用内置生图/视频功能失败: %w", err)
	}

	cfg.Chat.Models = catRes.ModelSlugs
	cfg.Chat.ModelCount = len(catRes.ModelSlugs)
	cfg.DefaultChatModel = catRes.DefaultModel
	cfg.LastCatalogSyncAt = config.NowString()
	cfg.LastCatalogSource = catRes.Source + "（" + catRes.TemplateInfo + "）"
	cfg.LastCatalogModelCnt = len(catRes.ModelSlugs)
	_ = config.Save(cfg)

	msg := fmt.Sprintf("配置已全部生效！已同步 %d 个最新对话模型并启用内置生图/生视频功能，现在点击「启动 Codex」即可开始使用。", len(catRes.ModelSlugs))
	if a.isRoot() {
		msg = fmt.Sprintf("【Root】系统级防 CC-Switch 锁定已写入！已同步 %d 个对话模型并注册 cwj6606_media MCP 插件。", len(catRes.ModelSlugs))
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) RepairUserMCP() (*ActionResult, error) {
	cfg, _ := config.Load()
	_, err := lockpolicy.ApplyUserConfig(cfg, cfg.DefaultChatModel)
	if err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "已重新同步内置生图/生视频插件配置。",
		Dashboard: a.GetDashboard(),
	}, nil
}

// UnlockSystemPolicy 仅 Root 管理员账号登录后允许解除系统级锁定。
func (a *App) UnlockSystemPolicy() (*ActionResult, error) {
	if !a.isRoot() {
		return nil, errors.New("权限不足：仅 6606 Root 管理员账号可执行此操作")
	}
	if err := lockpolicy.RunElevatedUnlock(); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "【Root】已解除 6606 系统级锁定（原策略已留存备份）。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) LaunchCodex() (*ActionResult, error) {
	cfg, _ := config.Load()
	lockSt := lockpolicy.InspectStatus()
	syncNote := ""
	if cfg.AutoSyncModels && lockSt.SystemLocked && lockSt.CatalogWritable {
		if chatKey, err := secret.Load(config.RoleChat); err == nil {
			codexSt := installer.Detect(a.bgCtx())
			if res, err := catalog.BuildCatalog(a.bgCtx(), cfg, chatKey, codexSt.CodexCLIPath); err == nil {
				if catalog.WriteCatalogAtomic(config.SystemCatalogPath(), res.CatalogBytes) == nil {
					cfg.LastCatalogSyncAt = config.NowString()
					cfg.LastCatalogModelCnt = len(res.ModelSlugs)
					cfg.Chat.Models = res.ModelSlugs
					cfg.Chat.ModelCount = len(res.ModelSlugs)
					_ = config.Save(cfg)
					syncNote = fmt.Sprintf("（已自动同步最新 %d 个模型）", len(res.ModelSlugs))
				}
			}
		}
	}
	if err := installer.LaunchOfficialCodex(a.bgCtx()); err != nil {
		return nil, fmt.Errorf("启动 Codex 失败，请先点击「一键下载并安装 Codex」完成安装: %w", err)
	}
	return &ActionResult{
		Success:   true,
		Message:   "正在为您启动 Codex" + syncNote + "！",
		Dashboard: a.GetDashboard(),
	}, nil
}

func defaultTokenName(role config.KeyRole) string {
	switch role {
	case config.RoleImage:
		return "6606-Codex-Image"
	case config.RoleVideo:
		return "6606-Codex-Video"
	default:
		return "6606-Codex"
	}
}

func roleSlotPtr(cfg *config.AppConfig, role config.KeyRole) *config.RoleSlot {
	switch role {
	case config.RoleImage:
		return &cfg.Image
	case config.RoleVideo:
		return &cfg.Video
	default:
		return &cfg.Chat
	}
}

func roleModelCount(cfg *config.AppConfig, role config.KeyRole) int {
	return roleSlotPtr(cfg, role).ModelCount
}
