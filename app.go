package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/6606ai/6606codex/internal/api6606"
	"github.com/6606ai/6606codex/internal/autostart"
	"github.com/6606ai/6606codex/internal/catalog"
	"github.com/6606ai/6606codex/internal/config"
	"github.com/6606ai/6606codex/internal/installer"
	"github.com/6606ai/6606codex/internal/lockpolicy"
	"github.com/6606ai/6606codex/internal/mcpserver"
	"github.com/6606ai/6606codex/internal/notice"
	"github.com/6606ai/6606codex/internal/secret"
	"github.com/6606ai/6606codex/internal/tray"
	"github.com/6606ai/6606codex/internal/updater"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

const roleRootUser = 100

type App struct {
	ctx              context.Context
	edition          config.Edition
	appVersion       string
	client           *api6606.Client
	agentInitError   string
	autoStarted      bool
	allowQuit        bool
	tray             tray.Controller
	trayNotified     bool
	lastUpdateInfo   *updater.UpdateCheckResult
	lastNoticeURL    string
	pendingLoginPass string

	capMu            sync.RWMutex
	turnstileCheck   bool
	browserAuthReady bool
	siteStatus       *api6606.SiteStatusInfo
	cloudDefaults    *api6606.ClientDefaults
	cloudUpdatedAt   string
	allowedTopUpURLs map[string]struct{}

	browserAuthMu  sync.Mutex
	browserAuthSrv *http.Server
}

func NewApp(edition config.Edition, version string, autoStarted bool) *App {
	if strings.TrimSpace(version) == "" {
		version = "1.0.9"
	}
	app := &App{
		edition:     edition,
		appVersion:  strings.TrimPrefix(strings.TrimSpace(version), "v"),
		client:      api6606.NewClient(),
		autoStarted: autoStarted,
	}
	if edition == config.EditionAgent {
		// 窗口创建前先同步毫秒级读取本地 site.json，确保前端第一帧渲染绝不闪现/卡在“首次站点配置”页
		app.loadLocalAgentProfileSync()
	} else {
		config.SetActiveProfile(config.MainProfile())
	}
	return app
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	// 启动时顺手清理上次自动更新可能残留的 .old / .new 文件
	updater.CleanupLeftoverFiles()
	if a.edition == config.EditionAgent {
		// 后台联网同步站点名称、Logo、文档、人机验证状态和专属线路，完成后主动推送刷新前端界面，不阻塞窗口启动
		go a.loadAndSyncAgentProfile(ctx)
	} else {
		// 主站版后台检测站点 Turnstile 状态与网页一键授权能力
		go a.syncSiteAuthCapabilities(ctx, config.GetActiveProfile().SiteURL)
	}

	// 开机自启默认开启：首次运行自动写入开机启动项；若用户后续在设置里手动关闭，则尊重用户选择不再重开
	if cfg, err := config.Load(); err == nil {
		if !cfg.AutoStartInitialized {
			if autostart.SetEnabled(true) == nil {
				on := true
				cfg.AutoStartInitialized = true
				cfg.AutoStartEnabled = &on
				_ = config.Save(cfg)
			}
		} else if cfg.AutoStartEnabled == nil || *cfg.AutoStartEnabled {
			// 用户未关闭开机自启时，顺手刷新一下当前 exe 路径，防止移动目录后失效
			_ = autostart.SetEnabled(true)
		}
	}

	tooltip := "6606.ai Codex 管家"
	if a.edition == config.EditionAgent {
		prof := config.GetActiveProfile()
		if prof.AgentConfigured && prof.BrandName != "" {
			tooltip = prof.BrandName + " Codex 启动器"
		} else {
			tooltip = "Codex 启动器"
		}
	}
	a.tray = tray.Start(tray.Callbacks{
		Tooltip: tooltip,
		OnShow: func() {
			a.ShowWindow()
		},
		OnLaunchCodex: func() {
			_, _ = a.LaunchCodex()
		},
		OnRestartCodex: func() {
			_, _ = a.RestartCodex()
		},
		OnQuit: func() {
			a.QuitApp()
		},
	})

	if a.autoStarted {
		// 开机自启时默认隐藏到右下角系统托盘，不占用下方任务栏也不打扰桌面操作
		if a.tray != nil && a.tray.Supported() {
			wailsRuntime.WindowHide(ctx)
		} else {
			wailsRuntime.WindowMinimise(ctx)
		}
	}
}

func (a *App) shutdown(ctx context.Context) {
	if a.tray != nil {
		a.tray.Stop()
	}
}

// ShowWindow 从右下角系统托盘恢复并置顶主窗口。
func (a *App) ShowWindow() {
	if a.ctx == nil {
		return
	}
	wailsRuntime.WindowShow(a.ctx)
	wailsRuntime.WindowUnminimise(a.ctx)
	wailsRuntime.WindowSetAlwaysOnTop(a.ctx, true)
	wailsRuntime.WindowSetAlwaysOnTop(a.ctx, false)
}

// beforeClose 当用户点窗口右上角 × 时，若开启了「关闭时收起到右下角系统托盘」，则隐藏窗口而非退出进程。
func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	if a.allowQuit {
		return false
	}
	cfg, _ := config.Load()
	if cfg.MinimizeOnClose == nil || *cfg.MinimizeOnClose {
		wailsRuntime.WindowHide(ctx)
		if !a.trayNotified && a.tray != nil && a.tray.Supported() {
			a.trayNotified = true
			title := "6606.ai Codex 管家"
			if a.edition == config.EditionAgent {
				title = "Codex 启动器"
			}
			a.tray.ShowBalloon(title, "已收起到桌面右下角系统托盘，点击托盘图标随时恢复，右键图标可退出。")
		}
		return true
	}
	return false
}

// QuitApp 供右下角系统托盘右键菜单调用，正常清理托盘并结束进程。
func (a *App) QuitApp() {
	a.allowQuit = true
	if a.tray != nil {
		a.tray.Stop()
	}
	if a.ctx != nil {
		wailsRuntime.Quit(a.ctx)
	}
}

// loadLocalAgentProfileSync 纯本地同步读取 site.json 并立刻写入 ActiveProfile（耗时 < 1ms，不发起网络请求）。
func (a *App) loadLocalAgentProfileSync() *config.RuntimeProfile {
	fileCfg, cfgPath, err := config.LoadAgentConfigFile()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			a.agentInitError = "尚未在程序同目录找到 site.json，请填写您的中转站域名并保存（只需填一行域名，其余全部自动同步）。"
		} else {
			a.agentInitError = err.Error()
		}
		config.SetActiveProfile(config.RuntimeProfile{
			Edition:         config.EditionAgent,
			AgentConfigPath: cfgPath,
			AgentConfigured: false,
			BrandName:       "Codex 启动器",
			ShortBadge:      "CX",
			PolicyMarker:    "# CodexLauncher-Managed-Policy",
		})
		return nil
	}

	prof, err := config.BuildAgentProfile(fileCfg.Domain, cfgPath, fileCfg.OfflineDownloadURL)
	if err != nil {
		a.agentInitError = err.Error()
		config.SetActiveProfile(prof)
		return nil
	}

	a.agentInitError = ""
	config.SetActiveProfile(prof)
	if a.client == nil || !strings.EqualFold(a.client.SiteURL, prof.SiteURL) {
		a.client = api6606.NewClientForSite(prof.SiteURL)
	}
	return &prof
}

func (a *App) loadAndSyncAgentProfile(ctx context.Context) {
	prof := a.loadLocalAgentProfileSync()
	if prof == nil {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "site:profile-updated", a.GetDashboard())
		}
		return
	}
	a.applyAgentDiscovery(ctx, *prof)
}

func (a *App) applyAgentDiscovery(ctx context.Context, prof config.RuntimeProfile) {
	// 发起网络拉取前先保证本地配置已处于激活态
	config.SetActiveProfile(prof)
	if a.client == nil || !strings.EqualFold(a.client.SiteURL, prof.SiteURL) {
		a.client = api6606.NewClientForSite(prof.SiteURL)
	}

	statusInfo, err := api6606.FetchSiteStatus(ctx, prof.SiteURL)
	if err == nil && statusInfo != nil {
		if statusInfo.SystemName != "" {
			prof.BrandName = statusInfo.SystemName
		}
		if statusInfo.Logo != "" {
			prof.LogoURL = statusInfo.Logo
		}
		if statusInfo.DocsLink != "" {
			prof.DocsURL = statusInfo.DocsLink
		}
		if len(statusInfo.Routes) > 0 {
			prof.Routes = statusInfo.Routes
		}
		_, browserReady := a.fetchAndSyncCloudConfig(ctx, prof.SiteURL)
		a.setSiteStatusInfo(statusInfo)
		a.setSiteAuthCapabilities(statusInfo.TurnstileCheck, browserReady)
		a.agentInitError = ""
	} else if err != nil {
		a.agentInitError = "已读取站点域名，但自动拉取站点信息失败（可检查网络后点「刷新状态」）：" + err.Error()
	}

	config.SetActiveProfile(prof)
	if a.client == nil || !strings.EqualFold(a.client.SiteURL, prof.SiteURL) {
		a.client = api6606.NewClientForSite(prof.SiteURL)
	}

	cfg, _ := config.Load()
	cfg.Normalize()
	_ = config.Save(cfg)

	if a.ctx != nil {
		if prof.BrandName != "" {
			wailsRuntime.WindowSetTitle(a.ctx, prof.BrandName+" · Codex 启动器")
		}
		// 主动通知前端立即刷新品牌名、Logo、文档链接与专属线路
		wailsRuntime.EventsEmit(a.ctx, "site:profile-updated", a.GetDashboard())
	}
}

type SiteView struct {
	Edition                 string                  `json:"edition"` // "main" | "agent"
	AgentConfigured         bool                    `json:"agent_configured"`
	AgentConfigPath         string                  `json:"agent_config_path"`
	AgentInitError          string                  `json:"agent_init_error"`
	BrandName               string                  `json:"brand_name"`
	ShortBadge              string                  `json:"short_badge"`
	LogoURL                 string                  `json:"logo_url"`
	SiteURL                 string                  `json:"site_url"`
	DocsURL                 string                  `json:"docs_url"`
	TurnstileCheck          bool                    `json:"turnstile_check"`
	GeetestCheck            bool                    `json:"geetest_check"`
	GeetestCaptchaID        string                  `json:"geetest_captcha_id"`
	BrowserAuthReady        bool                    `json:"browser_auth_ready"`
	RegisterEnabled         bool                    `json:"register_enabled"`
	PasswordRegisterEnabled bool                    `json:"password_register_enabled"`
	EmailVerification       bool                    `json:"email_verification"`
	InvitationCodeRequired  bool                    `json:"invitation_code_required"`
	CurrencySymbol          string                  `json:"currency_symbol"`
	QuotaDisplayType        string                  `json:"quota_display_type"`
	Routes                  []config.APIRouteOption `json:"routes"`
}

type CodexUpdateCheck struct {
	Installed        bool    `json:"installed"`
	InstalledVersion string  `json:"installed_version"`
	LatestVersion    string  `json:"latest_version"`
	HasUpdate        bool    `json:"has_update"`
	UpToDate         bool    `json:"up_to_date"`
	LatestFilename   string  `json:"latest_filename"`
	LatestURL        string  `json:"latest_url"`
	LatestSizeMB     float64 `json:"latest_size_mb"`
	UpdatedAt        string  `json:"updated_at"`
	Source           string  `json:"source"`
}

func (a *App) setSiteStatusInfo(st *api6606.SiteStatusInfo) {
	if st == nil {
		return
	}
	cp := *st
	a.capMu.Lock()
	a.siteStatus = &cp
	a.capMu.Unlock()
}

func (a *App) getSiteStatusInfo() *api6606.SiteStatusInfo {
	a.capMu.RLock()
	defer a.capMu.RUnlock()
	if a.siteStatus == nil {
		return nil
	}
	cp := *a.siteStatus
	return &cp
}

func (a *App) ensureSiteStatus(ctx context.Context) *api6606.SiteStatusInfo {
	if st := a.getSiteStatusInfo(); st != nil {
		return st
	}
	siteURL := config.GetActiveProfile().SiteURL
	if a.client != nil && strings.TrimSpace(a.client.SiteURL) != "" {
		siteURL = a.client.SiteURL
	}
	if st, err := api6606.FetchSiteStatus(ctx, siteURL); err == nil && st != nil {
		a.setSiteStatusInfo(st)
		return st
	}
	return nil
}

func (a *App) registerAllowedTopUpURLs(info *api6606.TopUpInfo) {
	if info == nil {
		return
	}
	a.capMu.Lock()
	defer a.capMu.Unlock()
	if a.allowedTopUpURLs == nil {
		a.allowedTopUpURLs = make(map[string]struct{})
	}
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if u, err := url.Parse(raw); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" {
			a.allowedTopUpURLs[strings.ToLower(u.Hostname())] = struct{}{}
		}
	}
	add(info.TopUpLink)
	for _, item := range info.TopUpLinks {
		add(item.URL)
	}
}

func (a *App) isAllowedTopUpHost(host string) bool {
	a.capMu.RLock()
	defer a.capMu.RUnlock()
	if len(a.allowedTopUpURLs) == 0 {
		return false
	}
	_, ok := a.allowedTopUpURLs[strings.ToLower(strings.TrimSpace(host))]
	return ok
}

func (a *App) setSiteAuthCapabilities(turnstileCheck, browserAuthReady bool) {
	a.capMu.Lock()
	a.turnstileCheck = turnstileCheck
	a.browserAuthReady = browserAuthReady
	a.capMu.Unlock()
}

func (a *App) getSiteAuthCapabilities() (turnstileCheck, browserAuthReady bool) {
	a.capMu.RLock()
	turnstileCheck = a.turnstileCheck
	browserAuthReady = a.browserAuthReady
	a.capMu.RUnlock()
	return
}

func (a *App) setCloudClientConfig(cc *api6606.CloudClientConfig) {
	if cc == nil {
		return
	}
	cp := cc.Defaults
	a.capMu.Lock()
	a.cloudDefaults = &cp
	a.cloudUpdatedAt = strings.TrimSpace(cc.UpdatedAt)
	if cc.AuthReady {
		a.browserAuthReady = true
	}
	a.capMu.Unlock()
}

func (a *App) getCloudDefaults() *api6606.ClientDefaults {
	a.capMu.RLock()
	defer a.capMu.RUnlock()
	if a.cloudDefaults == nil {
		return nil
	}
	cp := *a.cloudDefaults
	return &cp
}

// applyCloudDefaultsToConfig 将站点云端下发的默认模型与生图/生视频偏好同步到本地配置，
// 仅在用户尚未手动自定义过对应分区时生效，绝不覆盖用户已经改过的设置。
func applyCloudDefaultsToConfig(cfg *config.AppConfig, cc *api6606.CloudClientConfig) bool {
	if cfg == nil || cc == nil {
		return false
	}
	d := cc.Defaults
	changed := false
	if !cfg.UserCustomizedBasic {
		if d.DefaultChatModel != "" && cfg.DefaultChatModel != d.DefaultChatModel {
			cfg.DefaultChatModel = d.DefaultChatModel
			changed = true
		}
		if d.DefaultReasoning != "" && cfg.DefaultReasoning != d.DefaultReasoning {
			cfg.DefaultReasoning = d.DefaultReasoning
			changed = true
		}
	}
	if !cfg.UserCustomizedMedia {
		wantImgMode := config.MediaModeDefault
		if d.ImageAskBeforeGen {
			wantImgMode = config.MediaModeAsk
		}
		if cfg.Media.ImageMode != wantImgMode {
			cfg.Media.ImageMode = wantImgMode
			changed = true
		}
		wantVidMode := config.MediaModeDefault
		if d.VideoAskBeforeGen {
			wantVidMode = config.MediaModeAsk
		}
		if cfg.Media.VideoMode != wantVidMode {
			cfg.Media.VideoMode = wantVidMode
			changed = true
		}
		if d.DefaultImageModel != "" && cfg.Media.DefaultImageModel != d.DefaultImageModel {
			cfg.Media.DefaultImageModel = d.DefaultImageModel
			changed = true
		}
		if d.DefaultVideoModel != "" && cfg.Media.DefaultVideoModel != d.DefaultVideoModel {
			cfg.Media.DefaultVideoModel = d.DefaultVideoModel
			changed = true
		}
		if d.DefaultImageAspect != "" && cfg.Media.DefaultImageSize != d.DefaultImageAspect {
			cfg.Media.DefaultImageSize = d.DefaultImageAspect
			changed = true
		}
		if d.DefaultImageSize != "" && cfg.Media.DefaultImageQuality != d.DefaultImageSize {
			cfg.Media.DefaultImageQuality = d.DefaultImageSize
			changed = true
		}
		if d.DefaultVideoAspect != "" && cfg.Media.DefaultVideoAspect != d.DefaultVideoAspect {
			cfg.Media.DefaultVideoAspect = d.DefaultVideoAspect
			changed = true
		}
		if d.DefaultVideoRes != "" && cfg.Media.DefaultVideoRes != d.DefaultVideoRes {
			cfg.Media.DefaultVideoRes = d.DefaultVideoRes
			changed = true
		}
		if d.DefaultVideoDuration > 0 && cfg.Media.DefaultVideoSeconds != d.DefaultVideoDuration {
			cfg.Media.DefaultVideoSeconds = d.DefaultVideoDuration
			changed = true
		}
	}
	syncedTag := strings.TrimSpace(cc.UpdatedAt)
	if syncedTag == "" {
		syncedTag = "synced"
	}
	if cfg.CloudDefaultsSyncedAt != syncedTag {
		cfg.CloudDefaultsSyncedAt = syncedTag
		changed = true
	}
	return changed
}

// fetchAndSyncCloudConfig 优先拉取站点 /api/codex-client/config（云端下发默认分组与偏好）；
// 若站点尚未升级此接口，则静默降级探测 /api/codex-client/auth-ready。
func (a *App) fetchAndSyncCloudConfig(ctx context.Context, siteURL string) (*api6606.CloudClientConfig, bool) {
	if cc, err := api6606.FetchCloudClientConfig(ctx, siteURL); err == nil && cc != nil {
		a.setCloudClientConfig(cc)
		if cfg, lerr := config.Load(); lerr == nil && applyCloudDefaultsToConfig(cfg, cc) {
			_ = config.Save(cfg)
		}
		return cc, cc.AuthReady
	}
	return nil, api6606.CheckBrowserAuthReady(ctx, siteURL)
}

func (a *App) syncSiteAuthCapabilities(ctx context.Context, siteURL string) {
	var turnstileOn bool
	if st, err := api6606.FetchSiteStatus(ctx, siteURL); err == nil && st != nil {
		a.setSiteStatusInfo(st)
		turnstileOn = st.TurnstileCheck
	}
	_, browserReady := a.fetchAndSyncCloudConfig(ctx, siteURL)
	a.setSiteAuthCapabilities(turnstileOn, browserReady)
	if a.ctx != nil {
		wailsRuntime.EventsEmit(a.ctx, "site:profile-updated", a.GetDashboard())
	}
}

type DashboardState struct {
	Site             SiteView                `json:"site"`
	Config           *config.AppConfig       `json:"config"`
	CloudDefaults    *api6606.ClientDefaults `json:"cloud_defaults,omitempty"`
	Balance          *api6606.AccountBalance `json:"balance,omitempty"`
	Codex            installer.CodexStatus   `json:"codex"`
	Lock             lockpolicy.LockStatus   `json:"lock"`
	SetupReady       bool                    `json:"setup_ready"`
	LoggedIn         bool                    `json:"logged_in"`
	HasSavedAccount  bool                    `json:"has_saved_account"`
	IsRoot           bool                    `json:"is_root"`
	UserRole         int                     `json:"user_role"`
	AutoStartEnabled bool                    `json:"auto_start_enabled"`
	AppVersion       string                  `json:"app_version"`
	Platform         string                  `json:"platform"`
}

type HuifuQueryResult struct {
	TradeNo   string         `json:"trade_no"`
	Status    string         `json:"status"`
	Paid      bool           `json:"paid"`
	Message   string         `json:"message"`
	Dashboard DashboardState `json:"dashboard"`
}

type ActionResult struct {
	Success          bool           `json:"success"`
	Message          string         `json:"message"`
	NeedRestartCodex bool           `json:"need_restart_codex,omitempty"`
	RestartReason    string         `json:"restart_reason,omitempty"`
	Dashboard        DashboardState `json:"dashboard"`
}

type AutoLoginResult struct {
	LoggedIn         bool                `json:"logged_in"`
	AutoRestored     bool                `json:"auto_restored"`
	RestoredKeys     []string            `json:"restored_keys,omitempty"`
	Message          string              `json:"message,omitempty"`
	NeedRestartCodex bool                `json:"need_restart_codex,omitempty"`
	RestartReason    string              `json:"restart_reason,omitempty"`
	Groups           []api6606.GroupItem `json:"groups,omitempty"`
	Dashboard        DashboardState      `json:"dashboard"`
}

type AutoProvisionResult struct {
	Success          bool                `json:"success"`
	Provisioned      []string            `json:"provisioned,omitempty"`
	Skipped          []string            `json:"skipped,omitempty"`
	Warnings         []string            `json:"warnings,omitempty"`
	UsedCloudConfig  bool                `json:"used_cloud_config"`
	NeedManualLogin  bool                `json:"need_manual_login,omitempty"`
	Message          string              `json:"message"`
	NeedRestartCodex bool                `json:"need_restart_codex,omitempty"`
	RestartReason    string              `json:"restart_reason,omitempty"`
	Groups           []api6606.GroupItem `json:"groups,omitempty"`
	Dashboard        DashboardState      `json:"dashboard"`
}

func (a *App) isAdminPrivileged() bool {
	if a.client == nil || a.client.User == nil {
		return false
	}
	if a.client.User.Role >= roleRootUser {
		return true
	}
	if a.edition == config.EditionAgent && a.client.User.IsAgent {
		return true
	}
	return false
}

func (a *App) GetDashboard() DashboardState {
	prof := config.GetActiveProfile()
	cfg, _ := config.Load()
	syncRolePresence(cfg)
	ctx := a.bgCtx()
	codexSt := installer.Detect(ctx)
	lockSt := lockpolicy.InspectStatus()
	admin := a.isAdminPrivileged()
	loggedIn := a.client != nil && a.client.User != nil && a.client.User.ID > 0
	userRole := 0
	if loggedIn {
		userRole = a.client.User.Role
	}

	setupReady := lockSt.SystemLocked && lockSt.AuthHelperReady && cfg.Chat.Configured

	viewCfg := *cfg
	viewLock := lockSt
	if !admin {
		viewCfg.RemoteCatalogURL = ""
		viewCfg.OfflineDownloadURL = ""
		viewCfg.ManifestURL = ""
		viewLock = lockpolicy.LockStatus{
			MCPBinaryReady:   lockSt.MCPBinaryReady,
			MCPRegistered:    lockSt.MCPRegistered,
			SkillInstalled:   lockSt.SkillInstalled,
			SkillPaths:       lockSt.SkillPaths,
			MCPBinaryPath:    lockSt.MCPBinaryPath,
			CatalogExists:    lockSt.CatalogExists,
			ChineseUIEnabled: lockSt.ChineseUIEnabled,
		}
	}

	turnstileOn, browserReady := a.getSiteAuthCapabilities()
	siteSt := a.getSiteStatusInfo()
	geetestOn := false
	geetestCaptchaID := ""
	registerEnabled := true
	passwordRegisterEnabled := true
	emailVerification := true
	inviteRequired := false
	currencySymbol := "¥"
	quotaDisplayType := "CNY"
	if siteSt != nil {
		geetestOn = siteSt.GeetestCheck && strings.TrimSpace(siteSt.GeetestCaptchaID) != ""
		geetestCaptchaID = strings.TrimSpace(siteSt.GeetestCaptchaID)
		registerEnabled = siteSt.RegisterEnabled
		passwordRegisterEnabled = siteSt.PasswordRegisterEnabled
		emailVerification = siteSt.EmailVerification
		inviteRequired = siteSt.InvitationCodeRequired
		if dt := strings.ToUpper(strings.TrimSpace(siteSt.QuotaDisplayType)); dt != "" {
			quotaDisplayType = dt
		}
		_, currencySymbol = api6606.FormatQuota(0, siteSt)
	}

	var balance *api6606.AccountBalance
	if loggedIn {
		balance = api6606.BuildAccountBalance(a.client.User, siteSt)
	}

	return DashboardState{
		Site: SiteView{
			Edition:                 string(prof.Edition),
			AgentConfigured:         prof.AgentConfigured,
			AgentConfigPath:         prof.AgentConfigPath,
			AgentInitError:          a.agentInitError,
			BrandName:               prof.BrandName,
			ShortBadge:              prof.ShortBadge,
			LogoURL:                 prof.LogoURL,
			SiteURL:                 prof.SiteURL,
			DocsURL:                 prof.DocsURL,
			TurnstileCheck:          turnstileOn,
			GeetestCheck:            geetestOn,
			GeetestCaptchaID:        geetestCaptchaID,
			BrowserAuthReady:        browserReady,
			RegisterEnabled:         registerEnabled,
			PasswordRegisterEnabled: passwordRegisterEnabled,
			EmailVerification:       emailVerification,
			InvitationCodeRequired:  inviteRequired,
			CurrencySymbol:          currencySymbol,
			QuotaDisplayType:        quotaDisplayType,
			Routes:                  prof.Routes,
		},
		Config:           &viewCfg,
		CloudDefaults:    a.getCloudDefaults(),
		Balance:          balance,
		Codex:            codexSt,
		Lock:             viewLock,
		SetupReady:       setupReady,
		LoggedIn:         loggedIn,
		HasSavedAccount:  secret.HasSavedAccount(),
		IsRoot:           admin,
		UserRole:         userRole,
		AutoStartEnabled: autostart.IsEnabled(),
		AppVersion:       a.appVersion,
		Platform:         runtime.GOOS,
	}
}

func (a *App) bgCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) brand() string {
	b := config.GetActiveProfile().BrandName
	if b == "" {
		return "当前站点"
	}
	return b
}

func (a *App) ConfigureAgentDomain(domain string) (*ActionResult, error) {
	if a.edition != config.EditionAgent {
		return nil, errors.New("主站版无需配置外部站点域名")
	}
	siteURL, _, err := config.NormalizeAgentDomain(domain)
	if err != nil {
		return nil, err
	}
	_, targetPath := config.FindOrDefaultAgentConfigPath()
	existingOffline := ""
	if oldCfg, _, rerr := config.LoadAgentConfigFile(); rerr == nil && oldCfg != nil {
		existingOffline = oldCfg.OfflineDownloadURL
	}
	if err := config.SaveAgentConfigFile(targetPath, config.AgentFileConfig{
		Domain:             siteURL,
		OfflineDownloadURL: existingOffline,
	}); err != nil {
		return nil, fmt.Errorf("保存 site.json 失败: %w", err)
	}

	prof, err := config.BuildAgentProfile(siteURL, targetPath, existingOffline)
	if err != nil {
		return nil, err
	}
	a.applyAgentDiscovery(a.bgCtx(), prof)

	d := a.GetDashboard()
	msg := fmt.Sprintf("已保存站点域名并自动同步「%s」配置（共识别 %d 条专属线路）！", d.Site.BrandName, len(d.Site.Routes))
	if a.agentInitError != "" {
		msg = a.agentInitError
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: d,
	}, nil
}

func (a *App) ReloadAgentSite() *ActionResult {
	if a.edition == config.EditionAgent {
		a.loadAndSyncAgentProfile(a.bgCtx())
	} else {
		a.syncSiteAuthCapabilities(a.bgCtx(), config.GetActiveProfile().SiteURL)
	}
	return &ActionResult{
		Success:   true,
		Message:   "已重新同步站点信息、云端默认配置与状态。",
		Dashboard: a.GetDashboard(),
	}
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

func rememberLoginEnabled(cfg *config.AppConfig) bool {
	if cfg == nil || cfg.RememberLogin == nil {
		return true
	}
	return *cfg.RememberLogin
}

func (a *App) persistAccountLogin(cfg *config.AppConfig, user api6606.UserInfo, password string) {
	if !rememberLoginEnabled(cfg) {
		return
	}
	if a.client == nil || strings.TrimSpace(user.Username) == "" {
		return
	}
	// 如果本次仅通过 Cookie 刷新未带明文密码或 AccessToken，保留此前已加密存过的对应字段
	pw := password
	accTok := strings.TrimSpace(a.client.AccessToken)
	if existing, err := secret.LoadAccount(); err == nil && existing != nil &&
		strings.EqualFold(existing.SiteURL, a.client.SiteURL) &&
		(strings.EqualFold(existing.Username, user.Username) || (existing.UserID > 0 && existing.UserID == user.ID)) {
		if pw == "" {
			pw = existing.Password
		}
		if accTok == "" {
			accTok = existing.AccessToken
		}
	}
	_ = secret.SaveAccount(secret.AccountCredential{
		SiteURL:     a.client.SiteURL,
		Username:    user.Username,
		Password:    pw,
		AccessToken: accTok,
		UserID:      user.ID,
		Cookies:     a.client.ExportCookies(),
	})
}

func roleLabelCN(role config.KeyRole) string {
	switch role {
	case config.RoleImage:
		return "图像生成"
	case config.RoleVideo:
		return "视频生成"
	default:
		return "对话"
	}
}

func containsString(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

// restoreMissingRoleKeysFromAccount 登录成功后，若本地尚未配置某角色密钥，自动从账号内找回本工具此前建过的同名启用令牌并加密保存。
func (a *App) restoreMissingRoleKeysFromAccount(ctx context.Context) []string {
	if a.client == nil || a.client.User == nil || a.client.User.ID <= 0 {
		return nil
	}
	cfg, _ := config.Load()
	syncRolePresence(cfg)
	restored := make([]string, 0, 3)
	for _, role := range []config.KeyRole{config.RoleChat, config.RoleImage, config.RoleVideo} {
		if roleSlotPtr(cfg, role).Configured {
			continue
		}
		tok, fullKey, err := a.client.FindLatestActiveToken(ctx, defaultTokenName(role))
		if err != nil || tok == nil || fullKey == "" {
			continue
		}
		grp := strings.TrimSpace(tok.Group)
		if grp == "" {
			grp = "默认分组"
		}
		if _, err := a.verifyAndStoreKey(role, fullKey, grp, tok.Name); err == nil {
			restored = append(restored, fmt.Sprintf("%s（%s）", roleLabelCN(role), grp))
		}
	}
	return restored
}

// autoProvisionMissingKeysInternal 登录完成后按云端下发默认分组（未下发时按智能打分兜底）
// 自动为「尚未配置」的对话/生图/视频角色创建或复用分组密钥；已经配置好的角色绝不覆盖，用户手动改下拉框才会改！
func (a *App) autoProvisionMissingKeysInternal(ctx context.Context, createOptionalMedia bool) (*AutoProvisionResult, error) {
	if a.client == nil || a.client.User == nil || a.client.User.ID <= 0 {
		return nil, errors.New("请先登录账号")
	}

	_, _ = a.fetchAndSyncCloudConfig(ctx, a.client.SiteURL)
	cloudDefaults := a.getCloudDefaults()

	groups, err := a.client.GetUserGroups(ctx)
	if err != nil {
		return nil, err
	}

	cfg, _ := config.Load()
	syncRolePresence(cfg)

	res := &AutoProvisionResult{
		Success:     true,
		Provisioned: make([]string, 0, 3),
		Skipped:     make([]string, 0, 3),
		Warnings:    make([]string, 0, 3),
		Groups:      groups,
	}

	autoProvisionOn := cloudDefaults == nil || cloudDefaults.AutoProvisionOnLogin
	if !autoProvisionOn {
		restored := a.restoreMissingRoleKeysFromAccount(ctx)
		res.Provisioned = append(res.Provisioned, restored...)
		res.Dashboard = a.GetDashboard()
		if len(restored) > 0 {
			res.Message = "已按站点设置跳过自动新建，仅找回已有密钥：" + strings.Join(restored, "、") + "。"
		} else {
			res.Message = fmt.Sprintf("已加载 %d 个可用分组（站点关闭了登录后自动建密，可在下方下拉框随时选择分组自动保存）。", len(groups))
		}
		return res, nil
	}

	roles := []config.KeyRole{config.RoleChat}
	if createOptionalMedia {
		roles = append(roles, config.RoleImage, config.RoleVideo)
	}

	for _, role := range roles {
		slot := roleSlotPtr(cfg, role)
		if slot.Configured {
			res.Skipped = append(res.Skipped, fmt.Sprintf("%s（保持现有：%s）", roleLabelCN(role), slot.GroupName))
			continue
		}
		targetGroup, fromCloud := api6606.PickBestGroupForRole(groups, string(role), cloudDefaults)
		if targetGroup == "" {
			continue
		}
		tokenName := defaultTokenName(role)
		fullKey, _, terr := a.client.EnsureGroupToken(ctx, targetGroup, tokenName)
		if terr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s（%s）自动创建密钥未完成：%v", roleLabelCN(role), targetGroup, terr))
			continue
		}
		storeRes, serr := a.verifyAndStoreKey(role, fullKey, targetGroup, tokenName)
		if serr != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s（%s）模型核验未通过：%v", roleLabelCN(role), targetGroup, serr))
			continue
		}
		if fromCloud {
			res.UsedCloudConfig = true
		}
		res.Provisioned = append(res.Provisioned, fmt.Sprintf("%s（%s）", roleLabelCN(role), targetGroup))
		if storeRes != nil && storeRes.NeedRestartCodex {
			res.NeedRestartCodex = true
			res.RestartReason = storeRes.RestartReason
		}
	}

	res.Dashboard = a.GetDashboard()
	switch {
	case len(res.Provisioned) > 0:
		sourceTag := ""
		if res.UsedCloudConfig {
			sourceTag = "（按站点云端推荐分组）"
		}
		res.Message = fmt.Sprintf("已自动同步并保存 %s 密钥%s！以后仅在你修改下拉分组时才会自动更新。", strings.Join(res.Provisioned, "、"), sourceTag)
		if len(res.Warnings) > 0 {
			res.Message += " 另有 " + strconv.Itoa(len(res.Warnings)) + " 项未自动匹配，可在下方按需手动选分组。"
		}
	case len(res.Skipped) > 0:
		res.Message = fmt.Sprintf("已加载 %d 个可用分组，原有分组密钥保持不变（如需更换直接切换下拉分组即自动生效）。", len(groups))
	default:
		res.Message = fmt.Sprintf("已加载 %d 个可用分组，请直接选择下方分组下拉框即可自动创建并保存密钥。", len(groups))
	}
	return res, nil
}

// AutoProvisionMissingKeys 供前端登录完成后调用：按云端下发配置自动补齐未配置的对话/生图/视频密钥，已配好的保持不动。
func (a *App) AutoProvisionMissingKeys() (*AutoProvisionResult, error) {
	return a.autoProvisionMissingKeysInternal(a.bgCtx(), true)
}

func (a *App) Login6606(username, password string) (*api6606.LoginResult, error) {
	return a.Login6606WithCaptcha(username, password, api6606.CaptchaPayload{})
}

func (a *App) Login6606WithCaptcha(username, password string, captcha api6606.CaptchaPayload) (*api6606.LoginResult, error) {
	if a.edition == config.EditionAgent && !config.GetActiveProfile().AgentConfigured {
		return nil, errors.New("请先在程序同目录的 site.json 中填写站点域名")
	}
	ctx := a.bgCtx()
	st := a.ensureSiteStatus(ctx)
	if st != nil && st.GeetestCheck && !captcha.HasGeetest() {
		return nil, errors.New("请先完成下方的「极验人机验证」滑块/点击校验，再点登录")
	}
	res, err := a.client.LoginWithCaptcha(ctx, username, password, &captcha)
	if err != nil {
		a.pendingLoginPass = ""
		return nil, err
	}
	if res.Need2FA {
		a.pendingLoginPass = password
		return res, nil
	}
	a.pendingLoginPass = ""
	a.ensureSiteStatus(ctx)
	if fullUser, uerr := a.client.GetSelf(ctx); uerr == nil && fullUser != nil {
		res.User = *fullUser
	}
	cfg, _ := config.Load()
	cfg.Username = res.User.Username
	cfg.UserID = res.User.ID
	_ = config.Save(cfg)
	a.persistAccountLogin(cfg, res.User, password)
	return res, nil
}

func (a *App) Verify2FA6606(code string) (*api6606.LoginResult, error) {
	res, err := a.client.Verify2FA(a.bgCtx(), code)
	if err != nil {
		return nil, err
	}
	pw := a.pendingLoginPass
	a.pendingLoginPass = ""
	a.ensureSiteStatus(a.bgCtx())
	if fullUser, uerr := a.client.GetSelf(a.bgCtx()); uerr == nil && fullUser != nil {
		res.User = *fullUser
	}
	cfg, _ := config.Load()
	cfg.Username = res.User.Username
	cfg.UserID = res.User.ID
	_ = config.Save(cfg)
	a.persistAccountLogin(cfg, res.User, pw)
	return res, nil
}

// LoginWithAccessToken 使用中转站「系统访问令牌 (Access Token)」与用户 ID 登录（官方原生接口，完美支持开启 Turnstile 人机验证与两步验证的站点，且永不过期）。
func (a *App) LoginWithAccessToken(userID int, accessToken string) (*api6606.LoginResult, error) {
	if a.edition == config.EditionAgent && !config.GetActiveProfile().AgentConfigured {
		return nil, errors.New("请先在程序同目录的 site.json 中填写站点域名")
	}
	a.ensureSiteStatus(a.bgCtx())
	user, err := a.client.LoginWithAccessToken(a.bgCtx(), userID, accessToken)
	if err != nil {
		return nil, err
	}
	cfg, _ := config.Load()
	cfg.Username = user.Username
	cfg.UserID = user.ID
	_ = config.Save(cfg)
	a.persistAccountLogin(cfg, *user, "")
	return &api6606.LoginResult{User: *user}, nil
}

// StartBrowserAuth 启动 RFC 8252 本地回环监听并打开真实浏览器进入站点授权页（用户在真实浏览器完成 Turnstile/微信/两步验证后一键回传授权，绝不绕过人机验证）。
func (a *App) StartBrowserAuth() (*ActionResult, error) {
	prof := config.GetActiveProfile()
	if a.edition == config.EditionAgent && !prof.AgentConfigured {
		return nil, errors.New("请先在程序同目录的 site.json 中填写站点域名")
	}
	siteBase := strings.TrimRight(strings.TrimSpace(prof.SiteURL), "/")
	if siteBase == "" {
		siteBase = config.SiteURL
	}

	// 点击时实时探测站点云端配置与 /codex-auth 一键回传页（避免站点刚升级上线时桌面端仍用旧缓存）
	_, ready := a.fetchAndSyncCloudConfig(a.bgCtx(), siteBase)
	a.capMu.Lock()
	a.browserAuthReady = ready
	a.capMu.Unlock()

	if !ready {
		profileURL := siteBase + "/profile?tab=account-settings"
		if a.ctx != nil {
			wailsRuntime.BrowserOpenURL(a.ctx, profileURL)
		}
		return &ActionResult{
			Success:   true,
			Message:   "已为您在浏览器打开网页个人设置！当前站点暂未上线 /codex-auth 一键回传页，请在浏览器完成登录和人机验证后，复制「用户 ID」与「系统访问令牌 (Access Token)」粘贴到下方即可免验证登录（一次保存，以后永久自动登录）。",
			Dashboard: a.GetDashboard(),
		}, nil
	}

	nonceBytes := make([]byte, 24)
	if _, err := rand.Read(nonceBytes); err != nil {
		return nil, fmt.Errorf("生成安全状态码失败: %w", err)
	}
	state := hex.EncodeToString(nonceBytes)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("无法启动本地授权回调服务: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port

	mux := http.NewServeMux()
	var srv *http.Server
	var finishOnce sync.Once
	stopServer := func() {
		finishOnce.Do(func() {
			go func() {
				time.Sleep(1200 * time.Millisecond)
				if srv != nil {
					_ = srv.Shutdown(context.Background())
				}
			}()
		})
	}

	mux.HandleFunc("/callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		gotState := strings.TrimSpace(r.URL.Query().Get("state"))
		if subtle.ConstantTimeCompare([]byte(gotState), []byte(state)) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><body style="font-family:sans-serif;padding:40px;text-align:center"><h2>授权状态校验失败</h2><p>请回到桌面软件重新点击「浏览器一键授权登录」。</p></body>`))
			return
		}
		uidStr := strings.TrimSpace(r.URL.Query().Get("uid"))
		tok := strings.TrimSpace(r.URL.Query().Get("token"))
		uid, uerr := strconv.Atoi(uidStr)
		if uerr != nil || uid <= 0 || tok == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><body style="font-family:sans-serif;padding:40px;text-align:center"><h2>未收到完整授权凭据</h2><p>请确认已在网页登录并重新点击「确认授权」。</p></body>`))
			return
		}

		loginRes, lerr := a.LoginWithAccessToken(uid, tok)
		if lerr != nil {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><body style="font-family:sans-serif;padding:40px;text-align:center"><h2>授权验证未通过</h2><p>` + lerr.Error() + `</p></body>`))
			return
		}

		provRes, perr := a.autoProvisionMissingKeysInternal(context.Background(), true)
		var groups []api6606.GroupItem
		var restoredKeys []string
		needRestart := false
		restartReason := ""
		msg := fmt.Sprintf("网页一键授权登录成功！欢迎 %s，已加密记住登录态。", loginRes.User.Username)
		if perr == nil && provRes != nil {
			groups = provRes.Groups
			restoredKeys = provRes.Provisioned
			needRestart = provRes.NeedRestartCodex
			restartReason = provRes.RestartReason
			if len(provRes.Provisioned) > 0 {
				msg = fmt.Sprintf("网页一键授权登录成功！欢迎 %s，已自动同步并创建分组密钥：%s。", loginRes.User.Username, strings.Join(provRes.Provisioned, "、"))
			} else {
				msg = fmt.Sprintf("网页一键授权登录成功！欢迎 %s，已加载 %d 个可用分组（已有密钥保持不变）。", loginRes.User.Username, len(groups))
			}
		} else {
			groups, _ = a.client.GetUserGroups(context.Background())
		}
		payload := AutoLoginResult{
			LoggedIn:         true,
			AutoRestored:     true,
			RestoredKeys:     restoredKeys,
			Message:          msg,
			NeedRestartCodex: needRestart,
			RestartReason:    restartReason,
			Groups:           groups,
			Dashboard:        a.GetDashboard(),
		}
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "auth:browser-done", payload)
		}
		go a.ShowWindow()
		stopServer()

		_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>授权成功</title><body style="font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif;background:#f8fafc;color:#0f172a;display:grid;place-items:center;min-height:100vh;margin:0"><div style="background:#fff;border:1px solid #bfdbfe;border-radius:16px;padding:32px 36px;max-width:440px;text-align:center;box-shadow:0 12px 32px rgba(15,23,42,.08)"><div style="font-size:38px;margin-bottom:8px">✅</div><h2 style="margin:0 0 10px">桌面端授权登录成功！</h2><p style="color:#475569;font-size:14px;line-height:1.6;margin:0">账号已安全同步回桌面软件，现在可以关闭这个网页标签，直接回到 Codex 管家继续操作。</p></div><script>setTimeout(function(){window.close();},2200);</script></body>`))
	})

	srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	a.browserAuthMu.Lock()
	if a.browserAuthSrv != nil {
		_ = a.browserAuthSrv.Close()
	}
	a.browserAuthSrv = srv
	a.browserAuthMu.Unlock()

	go func() {
		_ = srv.Serve(ln)
	}()
	// 最长等待 5 分钟自动关闭本地回调端口
	time.AfterFunc(5*time.Minute, stopServer)

	authURL := fmt.Sprintf("%s/codex-auth?port=%d&state=%s", siteBase, port, url.QueryEscape(state))
	if a.ctx != nil {
		wailsRuntime.BrowserOpenURL(a.ctx, authURL)
	}
	return &ActionResult{
		Success:   true,
		Message:   "已为您打开浏览器授权页面！请在浏览器完成登录（含人机验证）后点击「确认授权」，桌面端会自动完成登录并拉取分组。",
		Dashboard: a.GetDashboard(),
	}, nil
}

// TryAutoLogin 启动时自动从系统加密存储读取上次保存的中转站会话/账号密码并完成免密登录，同时自动拉取分组与找回已有密钥。
func (a *App) TryAutoLogin() AutoLoginResult {
	ctx := a.bgCtx()
	if a.edition == config.EditionAgent && !config.GetActiveProfile().AgentConfigured {
		return AutoLoginResult{Dashboard: a.GetDashboard()}
	}
	// 如果内存里已经是已登录态，直接拉一次分组返回
	if a.client != nil && a.client.User != nil && a.client.User.ID > 0 {
		groups, _ := a.client.GetUserGroups(ctx)
		return AutoLoginResult{
			LoggedIn:  true,
			Groups:    groups,
			Dashboard: a.GetDashboard(),
		}
	}

	cfg, _ := config.Load()
	if !rememberLoginEnabled(cfg) {
		return AutoLoginResult{Dashboard: a.GetDashboard()}
	}
	cred, err := secret.LoadAccount()
	if err != nil || cred == nil {
		return AutoLoginResult{Dashboard: a.GetDashboard()}
	}
	if a.client == nil || !strings.EqualFold(cred.SiteURL, a.client.SiteURL) {
		return AutoLoginResult{Dashboard: a.GetDashboard()}
	}

	var loggedUser *api6606.UserInfo
	// 1. 优先恢复加密保存的系统访问令牌（永久有效、天然免 Turnstile 人机验证与两步验证）
	if strings.TrimSpace(cred.AccessToken) != "" && cred.UserID > 0 {
		if u, uerr := a.client.LoginWithAccessToken(ctx, cred.UserID, cred.AccessToken); uerr == nil && u != nil && u.ID > 0 {
			loggedUser = u
		}
	}
	// 2. 其次恢复加密保存的登录会话 Cookie（兼容两步验证账号）
	if loggedUser == nil && len(cred.Cookies) > 0 {
		a.client.ImportCookies(cred.Cookies, cred.UserID)
		if u, uerr := a.client.GetSelf(ctx); uerr == nil && u != nil && u.ID > 0 {
			loggedUser = u
		}
	}
	// 3. 若会话已过期且站点未开 Turnstile/极验 且本地加密存有密码，自动静默重新登录刷新会话
	turnstileOn, _ := a.getSiteAuthCapabilities()
	st := a.getSiteStatusInfo()
	geetestOn := st != nil && st.GeetestCheck
	if loggedUser == nil && !turnstileOn && !geetestOn && strings.TrimSpace(cred.Password) != "" {
		freshClient := api6606.NewClientForSite(a.client.SiteURL)
		if loginRes, lerr := freshClient.Login(ctx, cred.Username, cred.Password); lerr == nil && loginRes != nil && !loginRes.Need2FA && loginRes.User.ID > 0 {
			a.client = freshClient
			if fullUser, uerr := a.client.GetSelf(ctx); uerr == nil && fullUser != nil {
				loggedUser = fullUser
			} else {
				u := loginRes.User
				loggedUser = &u
			}
		}
	}
	if loggedUser == nil {
		return AutoLoginResult{Dashboard: a.GetDashboard()}
	}

	a.ensureSiteStatus(ctx)
	cfg.Username = loggedUser.Username
	cfg.UserID = loggedUser.ID
	_ = config.Save(cfg)
	a.persistAccountLogin(cfg, *loggedUser, cred.Password)
	syncRolePresence(cfg)
	var restored []string
	var groups []api6606.GroupItem
	needRestart := false
	restartReason := ""
	if !cfg.Chat.Configured {
		if provRes, perr := a.autoProvisionMissingKeysInternal(ctx, true); perr == nil && provRes != nil {
			restored = provRes.Provisioned
			groups = provRes.Groups
			needRestart = provRes.NeedRestartCodex
			restartReason = provRes.RestartReason
		}
	}
	if len(groups) == 0 {
		_, _ = a.fetchAndSyncCloudConfig(ctx, a.client.SiteURL)
		groups, _ = a.client.GetUserGroups(ctx)
	}

	msg := fmt.Sprintf("已自动登录账号 %s，并加载了 %d 个可用分组", loggedUser.Username, len(groups))
	if len(restored) > 0 {
		msg += "（已自动同步创建分组密钥：" + strings.Join(restored, "、") + "）"
	}
	msg += "。"

	return AutoLoginResult{
		LoggedIn:         true,
		AutoRestored:     true,
		RestoredKeys:     restored,
		Message:          msg,
		NeedRestartCodex: needRestart,
		RestartReason:    restartReason,
		Groups:           groups,
		Dashboard:        a.GetDashboard(),
	}
}

// SetRememberLogin 开关「记住账号密码与登录态，下次启动自动登录」。关闭时立即清除本地已加密保存的登录凭据。
func (a *App) SetRememberLogin(enabled bool) (*ActionResult, error) {
	cfg, _ := config.Load()
	v := enabled
	cfg.RememberLogin = &v
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	if !enabled {
		_ = secret.DeleteAccount()
		return &ActionResult{
			Success:   true,
			Message:   "已关闭自动登录，并已清除本地保存的账号登录凭据（已绑定的分组密钥不受影响）。",
			Dashboard: a.GetDashboard(),
		}, nil
	}
	if a.client != nil && a.client.User != nil && a.client.User.ID > 0 {
		a.persistAccountLogin(cfg, *a.client.User, "")
	}
	return &ActionResult{
		Success:   true,
		Message:   "已开启「系统加密记住登录状态」，下次打开软件将自动登录并读取分组与密钥。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) Logout6606() *ActionResult {
	a.pendingLoginPass = ""
	a.client = api6606.NewClientForSite(config.GetActiveProfile().SiteURL)
	_ = secret.DeleteAccount()
	return &ActionResult{
		Success:   true,
		Message:   "已退出当前登录状态并清除自动登录凭据（已保存的加密分组密钥不受影响）。",
		Dashboard: a.GetDashboard(),
	}
}

func (a *App) FetchGroups6606() ([]api6606.GroupItem, error) {
	return a.client.GetUserGroups(a.bgCtx())
}

// RefreshAccountBalance 刷新当前登录账号的实时余额、已用额度与请求次数（走 /api/user/self，不触发 /v1/models 限频）。
func (a *App) RefreshAccountBalance() (*ActionResult, error) {
	if a.client == nil || a.client.User == nil || a.client.User.ID <= 0 {
		return nil, errors.New("请先登录账号后再查询余额")
	}
	ctx := a.bgCtx()
	a.ensureSiteStatus(ctx)
	user, err := a.client.GetSelf(ctx)
	if err != nil {
		return nil, err
	}
	bal := api6606.BuildAccountBalance(user, a.getSiteStatusInfo())
	msg := fmt.Sprintf("余额已刷新：当前可用 %s（累计已用 %s，调用 %d 次）。", bal.BalanceText, bal.UsedText, bal.RequestCount)
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

// SendRegisterEmailCode 发送注册邮箱验证码（无验证码模式）。
func (a *App) SendRegisterEmailCode(email string) (*ActionResult, error) {
	return a.SendRegisterEmailCodeWithCaptcha(email, api6606.CaptchaPayload{})
}

// SendRegisterEmailCodeWithCaptcha 发送注册邮箱验证码（原生支持极验 4.0 人机验证；开启 Turnstile 时引导网页注册）。
func (a *App) SendRegisterEmailCodeWithCaptcha(email string, captcha api6606.CaptchaPayload) (*ActionResult, error) {
	if a.edition == config.EditionAgent && !config.GetActiveProfile().AgentConfigured {
		return nil, errors.New("请先在程序同目录的 site.json 中填写站点域名")
	}
	ctx := a.bgCtx()
	st := a.ensureSiteStatus(ctx)
	if st != nil && st.TurnstileCheck {
		return nil, errors.New("当前站点已开启 Cloudflare 人机验证，请点「去网页免费注册」完成注册后再回到软件登录")
	}
	if st != nil && st.GeetestCheck && !captcha.HasGeetest() {
		return nil, errors.New("请先完成下方的「极验安全验证」，再点击发送邮箱验证码")
	}
	if err := a.client.SendRegisterEmailCodeWithCaptcha(ctx, email, &captcha); err != nil {
		return nil, err
	}
	msg := "验证码已发送至你的邮箱（如 1 分钟内未收到请检查垃圾箱，或确认该邮箱尚未注册过）。"
	if st != nil && st.GeetestCheck {
		msg += " 极验验证已自动重置，填好邮箱验证码后再点一次验证即可提交注册。"
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

// RegisterAccount 在桌面端注册新账号（无验证码模式）。
func (a *App) RegisterAccount(username, password, email, verificationCode, affCode string) (*AutoProvisionResult, error) {
	return a.RegisterAccountWithCaptcha(username, password, email, verificationCode, affCode, api6606.CaptchaPayload{})
}

// RegisterAccountWithCaptcha 在桌面端注册新账号（原生支持极验 4.0 校验；未开启极验时自动登录并建密，开启极验时引导点一次验证登录）。
func (a *App) RegisterAccountWithCaptcha(username, password, email, verificationCode, affCode string, captcha api6606.CaptchaPayload) (*AutoProvisionResult, error) {
	if a.edition == config.EditionAgent && !config.GetActiveProfile().AgentConfigured {
		return nil, errors.New("请先在程序同目录的 site.json 中填写站点域名")
	}
	ctx := a.bgCtx()
	st := a.ensureSiteStatus(ctx)
	geetestOn := false
	if st != nil {
		if !st.RegisterEnabled || !st.PasswordRegisterEnabled {
			return nil, errors.New("当前站点暂未开放账号密码注册，请前往官网查看")
		}
		if st.TurnstileCheck {
			return nil, errors.New("当前站点开启了 Cloudflare 人机验证，请点击「去网页免费注册」完成人机校验注册，再点「浏览器一键授权登录」")
		}
		geetestOn = st.GeetestCheck
		if geetestOn && !captcha.HasGeetest() {
			return nil, errors.New("请先完成下方的「极验安全验证」，再点击立即注册")
		}
		if st.EmailVerification && (strings.TrimSpace(email) == "" || strings.TrimSpace(verificationCode) == "") {
			return nil, errors.New("请先填写邮箱并输入收到的邮箱验证码")
		}
		if st.InvitationCodeRequired && strings.TrimSpace(affCode) == "" {
			return nil, errors.New("当前站点要求填写邀请码才能注册")
		}
	}

	if err := a.client.RegisterWithCaptcha(ctx, api6606.RegisterRequest{
		Username:         username,
		Password:         password,
		Email:            email,
		VerificationCode: verificationCode,
		AffCode:          affCode,
	}, &captcha); err != nil {
		return nil, err
	}

	// 若站点开启了极验（单次票据用完即失效），注册成功后引导用户在登录栏点一次极验即可登录并自动配齐密钥
	if geetestOn {
		return &AutoProvisionResult{
			Success:         true,
			NeedManualLogin: true,
			Message:         fmt.Sprintf("账号 %s 注册成功！已为你自动填好用户名和密码，完成下方「极验安全验证」后点登录即可自动建好所有分组密钥。", strings.TrimSpace(username)),
			Dashboard:       a.GetDashboard(),
		}, nil
	}

	// 未开极验时注册成功后直接自动登录并自动建好推荐分组密钥，做到真正零门槛上手
	loginRes, err := a.Login6606(username, password)
	if err != nil {
		return &AutoProvisionResult{
			Success:   true,
			Message:   fmt.Sprintf("账号 %s 注册成功！自动登录时遇到提示：%v，请在下方手动登录一次。", strings.TrimSpace(username), err),
			Dashboard: a.GetDashboard(),
		}, nil
	}
	if loginRes.Need2FA {
		return &AutoProvisionResult{
			Success:   true,
			Message:   fmt.Sprintf("账号 %s 注册成功！请完成两步验证登录。", strings.TrimSpace(username)),
			Dashboard: a.GetDashboard(),
		}, nil
	}
	prov, perr := a.autoProvisionMissingKeysInternal(ctx, true)
	if perr != nil || prov == nil {
		return &AutoProvisionResult{
			Success:   true,
			Message:   fmt.Sprintf("账号 %s 注册并自动登录成功！", loginRes.User.Username),
			Dashboard: a.GetDashboard(),
		}, nil
	}
	prov.Message = fmt.Sprintf("注册并自动登录成功！欢迎 %s，%s", loginRes.User.Username, prov.Message)
	return prov, nil
}

// GetTopUpInfo 查询站点可用的充值方式、推荐金额档位、折扣与发卡链接。
func (a *App) GetTopUpInfo() (*api6606.TopUpInfo, error) {
	if a.client == nil || a.client.User == nil || a.client.User.ID <= 0 {
		return nil, errors.New("请先登录账号后再打开充值中心")
	}
	ctx := a.bgCtx()
	a.ensureSiteStatus(ctx)
	info, err := a.client.GetTopUpInfo(ctx)
	if err != nil {
		return nil, err
	}
	a.registerAllowedTopUpURLs(info)
	return info, nil
}

// PreviewHuifuAmount 实时计算支付宝扫码充值的实付人民币金额（含站点折扣）。
func (a *App) PreviewHuifuAmount(amount int64) (string, error) {
	return a.client.PreviewHuifuAmount(a.bgCtx(), amount)
}

// CreateHuifuAlipayOrder 创建支付宝扫码充值订单并在本地生成付款二维码。
func (a *App) CreateHuifuAlipayOrder(amount int64) (*api6606.HuifuOrder, error) {
	return a.client.CreateHuifuAlipayOrder(a.bgCtx(), amount)
}

// QueryHuifuOrder 轮询检查支付宝扫码订单状态；支付成功后自动刷新实时余额。
func (a *App) QueryHuifuOrder(tradeNo string) (*HuifuQueryResult, error) {
	ctx := a.bgCtx()
	st, err := a.client.QueryHuifuOrder(ctx, tradeNo)
	if err != nil {
		return nil, err
	}
	paid := strings.EqualFold(st.Status, "success")
	msg := "等待扫码支付中..."
	switch strings.ToLower(st.Status) {
	case "success":
		_, _ = a.client.GetSelf(ctx)
		bal := api6606.BuildAccountBalance(a.client.User, a.getSiteStatusInfo())
		if bal != nil {
			msg = fmt.Sprintf("充值到账成功！当前账户余额：%s", bal.BalanceText)
		} else {
			msg = "充值到账成功！"
		}
	case "failed":
		msg = "该笔订单支付失败，请重新发起充值。"
	case "closed":
		msg = "该笔订单已关闭或超时取消。"
	}
	return &HuifuQueryResult{
		TradeNo:   st.TradeNo,
		Status:    st.Status,
		Paid:      paid,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

// CloseHuifuOrder 取消未支付的支付宝扫码订单。
func (a *App) CloseHuifuOrder(tradeNo string) error {
	return a.client.CloseHuifuOrder(a.bgCtx(), tradeNo)
}

// RedeemTopUpCode 使用兑换码给当前账号充值并自动刷新最新余额。
func (a *App) RedeemTopUpCode(code string) (*ActionResult, error) {
	ctx := a.bgCtx()
	a.ensureSiteStatus(ctx)
	quotaAdded, err := a.client.RedeemTopUpCode(ctx, code)
	if err != nil {
		return nil, err
	}
	_, _ = a.client.GetSelf(ctx)
	st := a.getSiteStatusInfo()
	addedText, _ := api6606.FormatQuota(quotaAdded, st)
	bal := api6606.BuildAccountBalance(a.client.User, st)
	msg := fmt.Sprintf("兑换码充值成功！已到账 %s。", addedText)
	if bal != nil {
		msg = fmt.Sprintf("兑换码充值成功！本次到账 %s，当前最新余额 %s。", addedText, bal.BalanceText)
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

// SetForceChineseUI 开关「自动将官方 Codex 界面切换为简体中文（zh-CN）」并立即写入 ~/.codex/config.toml。
func (a *App) SetForceChineseUI(enabled bool) (*ActionResult, error) {
	cfg, _ := config.Load()
	v := enabled
	cfg.ForceChineseUI = &v
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	if err := lockpolicy.EnsureCodexChineseUI(enabled); err != nil {
		return nil, fmt.Errorf("写入 Codex 语言配置失败: %w", err)
	}
	codexSt := installer.Detect(a.bgCtx())
	msg := "已开启「自动设为简体中文界面」并写入 ~/.codex/config.toml（localeOverride = \"zh-CN\"），重启 Codex 即可生效！"
	reason := "已将 Codex 菜单与设置界面切换为简体中文（zh-CN），重启 Codex 后即可看到全中文界面。"
	if !enabled {
		msg = "已关闭自动简体中文覆盖并移除 localeOverride，Codex 将按系统默认或你在 Codex 内的手动语言设置显示。"
		reason = "已恢复 Codex 默认语言设置，重启 Codex 后生效。"
	}
	return &ActionResult{
		Success:          true,
		Message:          msg,
		NeedRestartCodex: codexSt.Installed,
		RestartReason:    reason,
		Dashboard:        a.GetDashboard(),
	}, nil
}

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
	if res.NeedRestartCodex && res.RestartReason != "" {
		res.Message = res.RestartReason
	} else {
		res.Message = fmt.Sprintf("%s「%s」分组密钥（共拉取到 %d 个可用模型）。", action, groupName, roleModelCount(res.Dashboard.Config, role))
	}
	return res, nil
}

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
	if res.NeedRestartCodex && res.RestartReason != "" {
		res.Message = res.RestartReason
	} else {
		res.Message = fmt.Sprintf("密钥核验通过并已安全保存（实时拉取到 %d 个可用模型）。", roleModelCount(res.Dashboard.Config, role))
	}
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
		if len(models) > 0 && (cfg.Media.DefaultImageModel == "" || !containsString(models, cfg.Media.DefaultImageModel)) {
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
		if len(models) > 0 && (cfg.Media.DefaultVideoModel == "" || !containsString(models, cfg.Media.DefaultVideoModel)) {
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

	needRestart := false
	restartReason := ""
	lockSt := lockpolicy.InspectStatus()
	if lockSt.SystemLocked {
		switch role {
		case config.RoleChat:
			// 已完成初始化后，切换对话分组直接免管理员权限重算并写入新分组模型目录 + 默认模型，重启 Codex 即生效！
			if lockSt.CatalogWritable {
				codexSt := installer.Detect(ctx)
				if catRes, cerr := catalog.BuildCatalog(ctx, cfg, fullKey, codexSt.CodexCLIPath); cerr == nil {
					if catalog.WriteCatalogAtomic(config.SystemCatalogPath(), catRes.CatalogBytes) == nil {
						cfg.Chat.Models = catRes.ModelSlugs
						cfg.Chat.ModelCount = len(catRes.ModelSlugs)
						cfg.DefaultChatModel = catRes.DefaultModel
						cfg.LastCatalogSyncAt = config.NowString()
						cfg.LastCatalogSource = catRes.Source + "（" + catRes.TemplateInfo + "）"
						cfg.LastCatalogModelCnt = len(catRes.ModelSlugs)
						_, _ = lockpolicy.ApplyUserConfig(cfg, catRes.DefaultModel)
						needRestart = true
						restartReason = fmt.Sprintf("已将对话分组切换为「%s」，并免授权自动同步了该分组的 %d 个模型（默认：%s）！重启 Codex 即可立即使用新分组的模型。", groupName, len(catRes.ModelSlugs), catRes.DefaultModel)
					}
				}
			}
		case config.RoleImage, config.RoleVideo:
			_, _, _ = lockpolicy.InstallMediaSkillAndMCP(cfg)
			needRestart = true
			restartReason = fmt.Sprintf("已将%s分组切换为「%s」（共 %d 个可用模型），并已自动同步内置生图/生视频插件！重启 Codex 后立即生效。", roleLabelCN(role), groupName, len(models))
		}
	}

	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:          true,
		NeedRestartCodex: needRestart,
		RestartReason:    restartReason,
		Dashboard:        a.GetDashboard(),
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

func (a *App) SetRoute(routeID string) (*ActionResult, error) {
	prof := config.GetActiveProfile()
	var matched *config.APIRouteOption
	for i := range prof.Routes {
		if prof.Routes[i].ID == routeID {
			matched = &prof.Routes[i]
			break
		}
	}
	if matched == nil {
		return nil, errors.New("仅允许在当前站点官方提供的线路之间切换")
	}
	cfg, _ := config.Load()
	cfg.Route = matched.ID
	cfg.ActiveAPIBaseURL = matched.URL
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   fmt.Sprintf("已切换到「%s」（%s），回到首页点一下「一键应用配置并启用」即可生效。", matched.Name, matched.URL),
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

func (a *App) SetTourCompleted(done bool) (*ActionResult, error) {
	cfg, _ := config.Load()
	cfg.TourCompleted = done
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) SetTourNeverShow(neverShow bool) (*ActionResult, error) {
	cfg, _ := config.Load()
	cfg.TourNeverShow = neverShow
	if neverShow {
		cfg.TourCompleted = true
	}
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	msg := "已开启每次启动自动弹出新手引导。"
	if neverShow {
		msg = "已设为「不再自动显示引导弹窗」，随时可点顶部「一步步引导」或左侧「小白新手指南」再次打开。"
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) SetMinimizeOnClose(enabled bool) (*ActionResult, error) {
	cfg, _ := config.Load()
	v := enabled
	cfg.MinimizeOnClose = &v
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	msg := "已开启「点击关闭按钮自动收起到右下角系统托盘」。点击右下角托盘图标即可恢复，右键托盘图标可退出程序。"
	if !enabled {
		msg = "已设为「点击关闭按钮直接退出程序」。"
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) SetAutoStart(enabled bool) (*ActionResult, error) {
	if err := autostart.SetEnabled(enabled); err != nil {
		return nil, err
	}
	if cfg, err := config.Load(); err == nil {
		v := enabled
		cfg.AutoStartInitialized = true
		cfg.AutoStartEnabled = &v
		_ = config.Save(cfg)
	}
	msg := "已开启开机自动启动（开机后自动隐藏在右下角系统托盘，不打扰使用）。"
	if !enabled {
		msg = "已关闭开机自动启动。"
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

// CheckAppUpdate 检查本软件（主站版或 Codex 启动器）是否有新版本，优先从 R2 加速节点拉取清单。
func (a *App) CheckAppUpdate(ignoreSkipped bool) updater.UpdateCheckResult {
	cfg, _ := config.Load()
	skipped := cfg.SkippedUpdateVersion
	if ignoreSkipped {
		skipped = ""
	}
	res := updater.CheckForUpdate(a.bgCtx(), a.appVersion, a.edition, skipped)
	if res.HasUpdate {
		cp := res
		a.lastUpdateInfo = &cp
	}
	return res
}

// DownloadAndInstallAppUpdate 下载最新软件版本（R2 优先 + 服务器自动兜底），校验哈希后自动替换并重启本程序。
func (a *App) DownloadAndInstallAppUpdate() (*ActionResult, error) {
	ctx := a.bgCtx()
	info := updater.CheckForUpdate(ctx, a.appVersion, a.edition, "")
	if !info.HasUpdate && a.lastUpdateInfo != nil && a.lastUpdateInfo.HasUpdate {
		info = *a.lastUpdateInfo
	}
	if !info.HasUpdate || strings.TrimSpace(info.DownloadURL) == "" {
		return &ActionResult{
			Success:   true,
			Message:   fmt.Sprintf("当前已是最新版本 v%s，无需更新。", a.appVersion),
			Dashboard: a.GetDashboard(),
		}, nil
	}

	emit := func(p updater.UpdateProgress) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "app:update-progress", p)
		}
	}

	pkgPath, err := updater.DownloadAndVerify(ctx, info, emit)
	if err != nil {
		return nil, err
	}

	emit(updater.UpdateProgress{
		Status:  "applying",
		Percent: 100,
		Message: "校验通过！正在为您安装新版本并重启...",
	})
	needQuit, msg, err := updater.ApplyDownloadedUpdate(pkgPath)
	if err != nil {
		emit(updater.UpdateProgress{Status: "error", Message: err.Error()})
		return nil, err
	}

	emit(updater.UpdateProgress{
		Status:  "done",
		Percent: 100,
		Message: msg,
	})
	if needQuit {
		go func() {
			time.Sleep(400 * time.Millisecond)
			a.QuitApp()
			// 兜底确保旧进程在 1.5 秒内彻底退出，彻底释放 SingleInstanceLock 让新版自动拉起
			time.Sleep(1500 * time.Millisecond)
			os.Exit(0)
		}()
	}

	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

// SkipAppUpdateVersion 记住用户跳过的版本号，下次启动不再对同一版本弹窗（有更新的版本时仍会自动提醒）。
func (a *App) SkipAppUpdateVersion(version string) (*ActionResult, error) {
	cfg, _ := config.Load()
	cfg.SkippedUpdateVersion = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   fmt.Sprintf("已跳过 v%s 更新提醒（以后发布更新的版本时会再次提醒，也可在设置里随时手动检查更新）。", cfg.SkippedUpdateVersion),
		Dashboard: a.GetDashboard(),
	}, nil
}

// SetAutoCheckUpdate 开关「启动时自动检查软件更新」。
func (a *App) SetAutoCheckUpdate(enabled bool) (*ActionResult, error) {
	cfg, _ := config.Load()
	v := enabled
	cfg.AutoCheckUpdate = &v
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	msg := "已开启启动时自动检查软件更新。"
	if !enabled {
		msg = "已关闭自动弹窗提醒（仍可在设置里随时手动点「立即检查更新」）。"
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: a.GetDashboard(),
	}, nil
}

// GetAnnouncement 获取当前版本对应的流动醒目公告（主站单独拉 main，所有代理站启动器统一拉 launcher）。
func (a *App) GetAnnouncement() notice.Announcement {
	ann := notice.FetchForEdition(a.bgCtx(), a.edition)
	if strings.HasPrefix(strings.TrimSpace(ann.LinkURL), "https://") {
		a.lastNoticeURL = strings.TrimSpace(ann.LinkURL)
	} else {
		a.lastNoticeURL = ""
	}
	return ann
}

// OpenNoticeLink 安全打开来自官方公告配置中的跳转链接。
func (a *App) OpenNoticeLink() error {
	target := strings.TrimSpace(a.lastNoticeURL)
	if !strings.HasPrefix(target, "https://") {
		return errors.New("当前公告未设置跳转链接")
	}
	if a.ctx != nil {
		wailsRuntime.BrowserOpenURL(a.ctx, target)
	}
	return nil
}

func (a *App) OpenExternalURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return errors.New("仅允许打开合法的网址")
	}
	host := strings.ToLower(u.Hostname())
	prof := config.GetActiveProfile()
	allowed := false

	if host == "openai.com" || strings.HasSuffix(host, ".openai.com") || host == "github.com" {
		allowed = true
	}
	if prof.Edition == config.EditionMain && (host == "6606.ai" || strings.HasSuffix(host, ".6606.ai")) {
		allowed = true
	}
	for _, candidate := range []string{prof.SiteURL, prof.DocsURL} {
		if cu, cerr := url.Parse(candidate); cerr == nil && cu.Hostname() != "" {
			ch := strings.ToLower(cu.Hostname())
			if host == ch || strings.HasSuffix(host, "."+ch) {
				allowed = true
			}
		}
	}
	for _, r := range prof.Routes {
		if ru, rerr := url.Parse(r.URL); rerr == nil && ru.Hostname() != "" {
			if host == strings.ToLower(ru.Hostname()) {
				allowed = true
			}
		}
	}
	if a.isAllowedTopUpHost(host) {
		allowed = true
	}
	if !allowed {
		return errors.New("出于安全限制，仅允许打开当前站点相关网址")
	}
	if a.ctx != nil {
		wailsRuntime.BrowserOpenURL(a.ctx, u.String())
	}
	return nil
}

type UninstallActionResult struct {
	Success   bool                       `json:"success"`
	Message   string                     `json:"message"`
	Report    *installer.UninstallReport `json:"report"`
	Dashboard DashboardState             `json:"dashboard"`
}

func (a *App) SaveMediaPreferences(media config.MediaSettings) (*ActionResult, error) {
	cfg, _ := config.Load()
	cfg.Media = media
	cfg.UserCustomizedMedia = true
	cfg.Normalize()
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	// 保存偏好时顺手确保生图/生视频技能包（SKILL.md + openai.yaml）与 MCP 已装进 Codex 技能目录
	_, _, _ = lockpolicy.InstallMediaSkillAndMCP(cfg)
	locked := lockpolicy.InspectStatus().SystemLocked
	return &ActionResult{
		Success:          true,
		Message:          "生图与生视频偏好已保存，并已同步最新 Codex 技能包！重启 Codex 后立即生效。",
		NeedRestartCodex: locked,
		RestartReason:    "生图与生视频偏好和内置技能包已保存同步，重启 Codex 后即可按新偏好生效。",
		Dashboard:        a.GetDashboard(),
	}, nil
}

// InstallMediaSkillNow 免管理员一键将生图/生视频技能包（SKILL.md + agents/openai.yaml）安装到 Codex 双技能目录并注册 MCP 工具。
func (a *App) InstallMediaSkillNow() (*ActionResult, error) {
	cfg, _ := config.Load()
	skillPaths, mcpPath, err := lockpolicy.InstallMediaSkillAndMCP(cfg)
	if err != nil {
		return nil, err
	}
	msg := fmt.Sprintf("生图/生视频技能包已安装到 Codex（共 %d 个技能目录）并已注册 MCP 工具（%s）！点「重启 Codex」后在对话框说“画一张图”或“做一个视频”即可自动识别触发。", len(skillPaths), filepath.Base(mcpPath))
	return &ActionResult{
		Success:          true,
		Message:          msg,
		NeedRestartCodex: true,
		RestartReason:    fmt.Sprintf("已将生图/生视频技能包写入 %d 个 Codex 技能目录并注册 MCP 工具，重启 Codex 后在对话框直接说画图或做视频即可自动触发。", len(skillPaths)),
		Dashboard:        a.GetDashboard(),
	}, nil
}

// ScanInstalledCodex 扫描本机全部已安装的 Codex 版本（官方版、其他发布者/魔改版、运行库、传统安装版与 CLI）。
func (a *App) ScanInstalledCodex() []installer.InstalledCodexItem {
	return installer.ScanAllCodexInstallations(a.bgCtx())
}

// UninstallCodex 彻底卸载本机全部版本的 Codex；deepClean=true 时同时清空旧配置缓存与任意残留的系统锁定策略（保留本软件加密密钥）。
func (a *App) UninstallCodex(deepClean bool) (*UninstallActionResult, error) {
	ctx := a.bgCtx()
	report, err := installer.UninstallAllCodex(ctx, deepClean)
	if err != nil {
		return nil, err
	}

	if deepClean {
		if _, serr := os.Stat(config.SystemRequirementsPath()); serr == nil {
			if cerr := lockpolicy.RunElevatedForceCleanSystemPolicy(); cerr != nil {
				report.Warnings = append(report.Warnings, "未移除系统锁定文件 requirements.toml: "+cerr.Error())
			} else {
				report.RemovedItems = append(report.RemovedItems, "已备份并移除系统锁定文件: "+config.SystemRequirementsPath())
			}
		}
	}

	var msg string
	if len(report.Remaining) == 0 {
		if len(report.RemovedItems) == 0 {
			msg = "当前电脑未检测到已安装的 Codex，已保持干净状态。"
		} else {
			msg = fmt.Sprintf("已彻底卸载电脑上的全部 Codex（共清理 %d 项）！现在可以直接点「安装包与版本」重新安装官方原版 Codex。", len(report.RemovedItems))
		}
	} else {
		msg = fmt.Sprintf("已清理 %d 项，但仍有 %d 项残留需要你查看下方提示（如系统只读项或重启电脑后生效）。", len(report.RemovedItems), len(report.Remaining))
	}

	return &UninstallActionResult{
		Success:   len(report.Remaining) == 0,
		Message:   msg,
		Report:    report,
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) SaveBasicSettings(defaultChatModel, defaultReasoning string, autoSync bool) (*ActionResult, error) {
	cfg, _ := config.Load()
	cfg.DefaultChatModel = strings.TrimSpace(defaultChatModel)
	cfg.DefaultReasoning = strings.TrimSpace(defaultReasoning)
	cfg.AutoSyncModels = autoSync
	cfg.UserCustomizedBasic = true
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	needRestart := false
	restartReason := ""
	if lockpolicy.InspectStatus().SystemLocked {
		_, _ = lockpolicy.ApplyUserConfig(cfg, cfg.DefaultChatModel)
		needRestart = true
		restartReason = "默认对话模型与思考深度已写入 Codex 配置，重启 Codex 后立即生效。"
	}
	return &ActionResult{
		Success:          true,
		Message:          "默认模型与自动同步设置已保存。",
		NeedRestartCodex: needRestart,
		RestartReason:    restartReason,
		Dashboard:        a.GetDashboard(),
	}, nil
}

func (a *App) SaveRootSettings(remoteCatalogURL, offlineDownloadURL, manifestURL string) (*ActionResult, error) {
	if !a.isAdminPrivileged() {
		return nil, errors.New("权限不足：仅管理员账号可修改此项设置")
	}
	cfg, _ := config.Load()
	cfg.RemoteCatalogURL = strings.TrimSpace(remoteCatalogURL)
	cfg.OfflineDownloadURL = strings.TrimSpace(offlineDownloadURL)
	cfg.ManifestURL = strings.TrimSpace(manifestURL)
	if err := config.Save(cfg); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "管理员高级配置已保存。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) PickOfflinePackageFile() (string, error) {
	if !a.isAdminPrivileged() {
		return "", errors.New("权限不足：仅管理员可手动指定离线包")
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

// FetchCodexVersions 获取可用于安装/升级的官方 Codex 版本清单（无论当前电脑是否已安装均可浏览与按版本安装）。
func (a *App) FetchCodexVersions() installer.CodexManifest {
	cfg, _ := config.Load()
	return installer.FetchAvailableVersions(a.bgCtx(), cfg.ManifestURL, cfg.OfflineDownloadURL)
}

func isNumericVersion(v string) bool {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V"))
	if s == "" || !strings.Contains(s, ".") {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

// CheckCodexUpdate 对比本机已安装 Codex 版本与云端最新原版离线包版本，绝不误把旧版标为可升级。
func (a *App) CheckCodexUpdate() CodexUpdateCheck {
	ctx := a.bgCtx()
	codexSt := installer.Detect(ctx)
	manifest := a.FetchCodexVersions()
	res := CodexUpdateCheck{
		Installed:        codexSt.Installed,
		InstalledVersion: strings.TrimSpace(codexSt.Version),
		UpdatedAt:        manifest.UpdatedAt,
		Source:           manifest.Source,
	}

	var best *installer.CodexVersionItem
	for i := range manifest.Packages {
		p := &manifest.Packages[i]
		if strings.HasPrefix(p.URL, "local://") || !isNumericVersion(p.Version) {
			continue
		}
		if best == nil || updater.CompareVersions(p.Version, best.Version) > 0 {
			best = p
		}
	}
	if best == nil {
		return res
	}
	res.LatestVersion = strings.TrimSpace(best.Version)
	res.LatestFilename = best.Filename
	res.LatestURL = best.URL
	res.LatestSizeMB = best.SizeMB

	if codexSt.Installed && isNumericVersion(codexSt.Version) {
		cmp := updater.CompareVersions(codexSt.Version, best.Version)
		res.HasUpdate = cmp < 0
		res.UpToDate = cmp >= 0
	}
	return res
}

// DownloadCodexVersion 优先从 R2 加速地址下载官方安装包到当前目录；如连不上或下载超时，自动切换到服务器兜底地址继续下载。
func (a *App) DownloadCodexVersion(rawURL, filename string) (*ActionResult, error) {
	ctx := a.bgCtx()
	rawURL = strings.TrimSpace(rawURL)

	emitProgress := func(p installer.DownloadProgress) {
		if a.ctx != nil {
			wailsRuntime.EventsEmit(a.ctx, "codex:download-progress", p)
		}
	}

	var pkgPath string
	if strings.HasPrefix(rawURL, "local://") {
		pkgPath = strings.TrimPrefix(rawURL, "local://")
	} else {
		cfg, _ := config.Load()
		if rawURL == "" {
			rawURL = installer.DefaultDownloadURL(cfg.OfflineDownloadURL)
		}
		dstPath := installer.TargetOfflineSavePath()
		cleanFn := strings.TrimSpace(filename)
		if cleanFn != "" && !strings.ContainsAny(cleanFn, `/\`) {
			dstPath = filepath.Join(filepath.Dir(dstPath), cleanFn)
		} else {
			cleanFn = filepath.Base(dstPath)
		}

		fallbackURL := installer.ServerFallbackURLForFilename(cleanFn)
		if u := strings.TrimSpace(cfg.OfflineDownloadURL); u != "" && !strings.EqualFold(u, rawURL) {
			fallbackURL = u
		}

		// 若当前目录已经存在同名完整包（> 10MB），直接复用打开，避免重复下载
		if fi, err := os.Stat(dstPath); err == nil && !fi.IsDir() && fi.Size() > 10*1024*1024 {
			pkgPath = dstPath
		} else {
			emitProgress(installer.DownloadProgress{
				Status:   "downloading",
				Percent:  0,
				FilePath: dstPath,
				Message:  "下载 Codex 中.....（优先 R2 加速节点）",
			})
			if err := installer.DownloadFileWithFallback(ctx, rawURL, fallbackURL, dstPath, emitProgress); err != nil {
				emitProgress(installer.DownloadProgress{Status: "error", Message: err.Error()})
				return nil, err
			}
			pkgPath = dstPath
		}
	}

	// 顺手预先写入简体中文语言配置，确保用户装完首次打开 Codex 直接就是中文菜单
	if cfg, cerr := config.Load(); cerr == nil && cfg.ShouldForceChineseUI() {
		_ = lockpolicy.EnsureCodexChineseUI(true)
	}

	emitProgress(installer.DownloadProgress{
		Status:   "launching",
		Percent:  100,
		FilePath: pkgPath,
		Message:  "下载完成，正在为您自动打开 Codex 安装窗口...",
	})
	if err := installer.LaunchInstallerFile(ctx, pkgPath); err != nil {
		emitProgress(installer.DownloadProgress{Status: "error", Message: err.Error()})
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
		Message:   "Codex 官方安装包已就绪并为您自动打开！请在弹出窗口中点击「安装 / 更新」，完成后点「刷新状态」即可。",
		Dashboard: a.GetDashboard(),
	}, nil
}

// DownloadAndOpenCodexInstaller 一键下载最新版（或打开当前目录已有包）。
func (a *App) DownloadAndOpenCodexInstaller() (*ActionResult, error) {
	manifest := a.FetchCodexVersions()
	if len(manifest.Packages) > 0 {
		return a.DownloadCodexVersion(manifest.Packages[0].URL, manifest.Packages[0].Filename)
	}
	return a.DownloadCodexVersion("", "")
}

// InstallCodexViaOfficialSource Windows 上一键走微软商店 winget 直接拉官方最新，macOS 走官方直链下载。
func (a *App) InstallCodexViaOfficialSource() (*ActionResult, error) {
	if runtime.GOOS == "darwin" {
		return a.DownloadCodexVersion(installer.DefaultDownloadURL(""), "")
	}
	msg, err := installer.InstallOrUpdateViaWinget(a.bgCtx())
	if err != nil {
		return nil, err
	}
	if cfg, cerr := config.Load(); cerr == nil && cfg.ShouldForceChineseUI() {
		_ = lockpolicy.EnsureCodexChineseUI(true)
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
	d := a.GetDashboard()
	msg := "已彻底关闭 Codex。"
	if d.Codex.Running {
		msg = "已发送退出信号，如托盘仍残留图标请右键托盘退出 Codex 后再点刷新。"
	}
	return &ActionResult{
		Success:   true,
		Message:   msg,
		Dashboard: d,
	}, nil
}

// RestartCodex 彻底关闭 Codex -> 自动按密钥同步最新模型（如开启）-> 重新拉起官方 Codex。
func (a *App) RestartCodex() (*ActionResult, error) {
	ctx := a.bgCtx()
	if err := installer.StopRunningCodex(ctx); err != nil {
		return nil, err
	}
	time.Sleep(800 * time.Millisecond)

	res, err := a.LaunchCodex()
	if err != nil {
		return nil, err
	}
	res.Message = strings.Replace(res.Message, "正在为您启动 Codex", "已为您重启 Codex", 1)
	return res, nil
}

func (a *App) SyncChatModelsNow() (*ActionResult, error) {
	cfg, _ := config.Load()
	chatKey, err := secret.Load(config.RoleChat)
	if err != nil {
		return nil, fmt.Errorf("请先在「账号与分组密钥」里配置 %s 对话分组密钥", a.brand())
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

	syncMsg := fmt.Sprintf("已同步最新模型：共 %d 个对话模型（默认：%s），点击「重启 Codex」即可看到最新模型。", len(res.ModelSlugs), res.DefaultModel)
	restartMsg := fmt.Sprintf("已按当前分组密钥同步了最新 %d 个对话模型（默认：%s），重启 Codex 即可立即看到并选用最新模型。", len(res.ModelSlugs), res.DefaultModel)
	if res.ReusedCache {
		waitHint := ""
		if res.RateLimitWaitSec > 0 {
			waitHint = fmt.Sprintf("（距离下次可联网刷新还需约 %d 秒）", res.RateLimitWaitSec)
		}
		syncMsg = fmt.Sprintf("刚刚已同步过最新模型，站点防刷规则限制 /v1/models 每 5 分钟仅查询 1 次%s；已自动复用当前最新的 %d 个模型写入生效，无需重复同步。", waitHint, len(res.ModelSlugs))
		restartMsg = fmt.Sprintf("当前最新的 %d 个模型（默认：%s）已写入生效，重启 Codex 即可正常使用。", len(res.ModelSlugs), res.DefaultModel)
	}

	return &ActionResult{
		Success:          true,
		Message:          syncMsg,
		NeedRestartCodex: true,
		RestartReason:    restartMsg,
		Dashboard:        a.GetDashboard(),
	}, nil
}

func (a *App) ApplyLockAndActivate(offlinePkgPath string) (*ActionResult, error) {
	cfg, _ := config.Load()
	ctx := a.bgCtx()

	chatKey, err := secret.Load(config.RoleChat)
	if err != nil {
		return nil, fmt.Errorf("请先去「账号与分组密钥」登录 %s 账号一键创建对话密钥，或手动填入密钥", a.brand())
	}

	codexSt := installer.Detect(ctx)
	if !codexSt.Installed {
		return nil, errors.New("尚未安装 Codex 客户端，请先去左侧「线路与模型设置」点「安装包与版本」下载安装，完成后再启用配置")
	}
	// 如果 Codex 正在运行，自动先温和关闭再应用，省去用户手动去关的麻烦
	if codexSt.Running {
		if cerr := installer.StopRunningCodex(ctx); cerr != nil {
			return nil, fmt.Errorf("自动关闭运行中的 Codex 失败，请先到「线路与模型设置」手动关闭后再试: %w", cerr)
		}
		time.Sleep(600 * time.Millisecond)
	}

	catRes, err := catalog.BuildCatalog(ctx, cfg, chatKey, codexSt.CodexCLIPath)
	if err != nil {
		return nil, errors.New(secret.SanitizeError(err, chatKey))
	}

	if err := lockpolicy.PrepareAndApplySystemLock(cfg, catRes.CatalogBytes); err != nil {
		return nil, err
	}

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

	chineseHint := ""
	if cfg.ShouldForceChineseUI() {
		chineseHint = "、已自动将 Codex 界面设为简体中文"
	}
	msg := fmt.Sprintf("配置已全部生效！已同步 %d 个最新对话模型%s，并已自动将生图/生视频技能包与插件装进 Codex 技能目录，现在点击「启动 / 重启 Codex」即可使用。", len(catRes.ModelSlugs), chineseHint)
	if a.isAdminPrivileged() {
		msg = fmt.Sprintf("【管理员】系统级防切走锁定已写入（%s）！已同步 %d 个对话模型%s并注册多媒体 MCP 插件。", cfg.APIV1URL(), len(catRes.ModelSlugs), chineseHint)
	}
	return &ActionResult{
		Success:          true,
		Message:          msg,
		NeedRestartCodex: true,
		RestartReason:    fmt.Sprintf("所有配置已写入生效！已同步当前分组的 %d 个对话模型（默认：%s）%s，并已安装好内置生图/生视频技能包。", len(catRes.ModelSlugs), catRes.DefaultModel, chineseHint),
		Dashboard:        a.GetDashboard(),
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

func (a *App) UnlockSystemPolicy() (*ActionResult, error) {
	if !a.isAdminPrivileged() {
		return nil, errors.New("权限不足：仅管理员账号可执行此操作")
	}
	if err := lockpolicy.RunElevatedUnlock(); err != nil {
		return nil, err
	}
	return &ActionResult{
		Success:   true,
		Message:   "【管理员】已解除系统级锁定（原策略已留存备份）。",
		Dashboard: a.GetDashboard(),
	}, nil
}

func (a *App) LaunchCodex() (*ActionResult, error) {
	cfg, _ := config.Load()
	if cfg.ShouldForceChineseUI() {
		_ = lockpolicy.EnsureCodexChineseUI(true)
	}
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
		return nil, fmt.Errorf("启动 Codex 失败，请先点击「下载并安装 Codex」完成安装: %w", err)
	}
	return &ActionResult{
		Success:   true,
		Message:   "正在为您启动 Codex" + syncNote + "！",
		Dashboard: a.GetDashboard(),
	}, nil
}

func defaultTokenName(role config.KeyRole) string {
	prefix := config.GetActiveProfile().TokenPrefix
	if prefix == "" {
		prefix = "Codex"
	}
	switch role {
	case config.RoleImage:
		return prefix + "-Image"
	case config.RoleVideo:
		return prefix + "-Video"
	default:
		return prefix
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
