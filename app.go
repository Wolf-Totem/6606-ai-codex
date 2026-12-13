package main

import (
	"context"
	"errors"
	"fmt"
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
	Config   *config.AppConfig     `json:"config"`
	Codex    installer.CodexStatus `json:"codex"`
	Lock     lockpolicy.LockStatus `json:"lock"`
	LoggedIn bool                  `json:"logged_in"`
	Platform string                `json:"platform"`
}

type ActionResult struct {
	Success   bool           `json:"success"`
	Message   string         `json:"message"`
	Dashboard DashboardState `json:"dashboard"`
}

func (a *App) GetDashboard() DashboardState {
	cfg, _ := config.Load()
	syncRolePresence(cfg)
	ctx := a.bgCtx()
	return DashboardState{
		Config:   cfg,
		Codex:    installer.Detect(ctx),
		Lock:     lockpolicy.InspectStatus(),
		LoggedIn: a.client != nil && a.client.User != nil && a.client.User.ID > 0,
		Platform: runtime.GOOS,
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
	res.Message = fmt.Sprintf("密钥核验通过并已系统加密保存（实时拉取到 %d 个可用模型）。", roleModelCount(res.Dashboard.Config, role))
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
		Message:   "已清除该角色保存的加密密钥。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) SetRoute(route string) (*ActionResult, error) {
	cfg, _ := config.Load()
	if route != "main" && route != "cf" {
		return nil, errors.New("仅允许在 6606 国内主线和 CF 备选加速线路之间切换")
	}
	cfg.Route = route
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	msg := "已切换到 6606 国内直连主线（api.6606.ai）。若已锁定系统，请再点一次「一键锁定并生效」以更新系统策略。"
	if route == "cf" {
		msg = "已切换到 6606 CF 全球加速备选线（cf.6606.ai）。若已锁定系统，请再点一次「一键锁定并生效」以更新系统策略。"
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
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
		Message:   "生图与生视频偏好已保存，Codex 下次调用工具时立即生效。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) SaveAdvancedSettings(defaultChatModel, defaultReasoning string, autoSync bool, remoteCatalogURL, offlineDownloadURL string) (*ActionResult, error) {
	cfg, _ := config.Load()
	cfg.DefaultChatModel = strings.TrimSpace(defaultChatModel)
	cfg.DefaultReasoning = strings.TrimSpace(defaultReasoning)
	cfg.AutoSyncModels = autoSync
	cfg.RemoteCatalogURL = strings.TrimSpace(remoteCatalogURL)
	cfg.OfflineDownloadURL = strings.TrimSpace(offlineDownloadURL)
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "对话模型与更新选项已保存。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) PickOfflinePackageFile() (string, error) {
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

func (a *App) InstallOfficialCodex(explicitPath string) (*ActionResult, error) {
	cfg, _ := config.Load()
	msg, err := installer.InstallOfflineIfNeeded(a.bgCtx(), explicitPath, cfg.OfflineDownloadURL)
	if err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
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
		Message:   "已关闭正在运行的 Codex 进程。",
		Dashboard: a.GetDashboard(),
	}, nil
}

// SyncChatModelsNow 按当前对话分组密钥实时拉取最新模型，并结合官方原版 Codex 内置模板重写本地目录（已锁定后无需管理员弹窗）。
func (a *App) SyncChatModelsNow() (*ActionResult, error) {
	cfg, _ := config.Load()
	chatKey, err := secret.Load(config.RoleChat)
	if err != nil {
		return nil, errors.New("请先配置 6606 对话分组密钥")
	}
	codexSt := installer.Detect(a.bgCtx())
	res, err := catalog.BuildCatalog(a.bgCtx(), cfg, chatKey, codexSt.CodexCLIPath)
	if err != nil {
		return nil, errors.New(secret.SanitizeError(err, chatKey))
	}

	if err := catalog.WriteCatalogAtomic(config.SystemCatalogPath(), res.CatalogBytes); err != nil {
		return nil, fmt.Errorf("模型目录已生成（%d 个模型），但尚未初始化系统锁定目录，请点击「一键锁定 6606 并生效」完成首次部署。", len(res.ModelSlugs))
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
		Message:   fmt.Sprintf("模型已实时同步完成：共 %d 个对话模型（默认：%s），重启 Codex 即可在下拉框看到最新模型。", len(res.ModelSlugs), res.DefaultModel),
		Dashboard: a.GetDashboard(),
	}, nil
}

// ApplyLockAndActivate 一键执行：检查离线包首装 -> 按密钥拉取最新模型 -> 提权写入系统级防 CC-Switch 锁死规则 -> 注册生图/视频 MCP 与 Skill。
func (a *App) ApplyLockAndActivate(offlinePkgPath string) (*ActionResult, error) {
	cfg, _ := config.Load()
	ctx := a.bgCtx()

	chatKey, err := secret.Load(config.RoleChat)
	if err != nil {
		return nil, errors.New("请先在上方登录 6606 账号自动创建 0.4X 对话密钥，或手动填入有效的 6606 对话密钥")
	}

	codexSt := installer.Detect(ctx)
	if codexSt.Running {
		return nil, errors.New("检测到 Codex 正在运行，请先点「关闭正在运行的 Codex」并保存工作，然后再一键锁定生效")
	}

	// 1. 如未安装官方 Codex 且有离线包/下载地址，先自动安装官方原版
	installNote := ""
	if !codexSt.Installed && (strings.TrimSpace(offlinePkgPath) != "" || codexSt.OfflinePackagePath != "" || strings.TrimSpace(cfg.OfflineDownloadURL) != "") {
		msg, ierr := installer.InstallOfflineIfNeeded(ctx, offlinePkgPath, cfg.OfflineDownloadURL)
		if ierr != nil {
			return nil, ierr
		}
		installNote = msg + " "
		codexSt = installer.Detect(ctx)
	}

	// 2. 按对话分组密钥实时拉取最新模型 + 提取本机官方 Codex 最新能力模板
	catRes, err := catalog.BuildCatalog(ctx, cfg, chatKey, codexSt.CodexCLIPath)
	if err != nil {
		return nil, errors.New(secret.SanitizeError(err, chatKey))
	}

	// 3. 提权部署系统管理员锁定层（requirements.toml + cwj-auth + cwj-media-mcp + 用户可写的模型目录）
	if err := lockpolicy.PrepareAndApplySystemLock(cfg, catRes.CatalogBytes); err != nil {
		return nil, err
	}

	// 4. 安全合并 ~/.codex/config.toml（保留其他配置并自动备份）并安装 6606-media Skill
	backupPath, err := lockpolicy.ApplyUserConfig(cfg, catRes.DefaultModel)
	if err != nil {
		return nil, fmt.Errorf("系统锁定已写入，但更新个人配置与生图视频插件失败: %w", err)
	}

	cfg.Chat.Models = catRes.ModelSlugs
	cfg.Chat.ModelCount = len(catRes.ModelSlugs)
	cfg.DefaultChatModel = catRes.DefaultModel
	cfg.LastCatalogSyncAt = config.NowString()
	cfg.LastCatalogSource = catRes.Source + "（" + catRes.TemplateInfo + "）"
	cfg.LastCatalogModelCnt = len(catRes.ModelSlugs)
	_ = config.Save(cfg)

	msg := fmt.Sprintf("%s已成功启用 6606 系统级锁死（防 CC-Switch 切走）！已同步 %d 个对话模型并注册 6606 生图/生视频插件。", installNote, len(catRes.ModelSlugs))
	if backupPath != "" {
		msg += " 原配置已自动备份至 " + backupPath
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

// RepairUserMCP 免提权修复个人 ~/.codex/config.toml 中的生图/视频 MCP 与默认模型（即便 CC-Switch 改过个人配置，系统锁死依然生效）。
func (a *App) RepairUserMCP() (*ActionResult, error) {
	cfg, _ := config.Load()
	_, err := lockpolicy.ApplyUserConfig(cfg, cfg.DefaultChatModel)
	if err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "已重新同步个人配置与 6606 生图/视频 MCP 插件。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) UnlockSystemPolicy() (*ActionResult, error) {
	if err := lockpolicy.RunElevatedUnlock(); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "已解除 6606 系统级锁定（原策略已留存备份）。",
		Dashboard: a.GetDashboard(),
	}, nil
}

// LaunchCodex 启动前如开启自动更新且模型目录可写，先静默按对话密钥拉取一次最新模型，再拉起官方原版 Codex。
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
		return nil, fmt.Errorf("启动官方 Codex 失败，请确认是否已安装官方原版 Codex: %w", err)
	}
	return &ActionResult{
		Success:   true,
		Message:   "正在启动官方原版 Codex" + syncNote + "！",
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
