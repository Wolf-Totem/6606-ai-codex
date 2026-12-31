package config

import (
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	SiteURL             = "https://www.6606.ai"
	DocsURL             = "https://docs.6606.ai"
	MainAPIBaseURL      = "https://api.6606.ai"
	CFAPIBaseURL        = "https://cf.6606.ai"
	ProviderID          = "cwj6606"
	ProviderDisplay     = "6606.ai"
	MCPServerName       = "cwj6606_media"
	R2CodexBaseURL      = "https://dl.6606.ai/codex"
	ServerCodexBaseURL  = "https://www.6606.ai/downloads/codex"
	DefaultManifestURL  = R2CodexBaseURL + "/codex-manifest.json"
	FallbackManifestURL = ServerCodexBaseURL + "/codex-manifest.json"
	DefaultWinCodexURL  = R2CodexBaseURL + "/ChatGPT-x64.msix"
	FallbackWinCodexURL = ServerCodexBaseURL + "/ChatGPT-x64.msix"
	DefaultMacArm64URL  = R2CodexBaseURL + "/Codex-arm64.dmg"
	FallbackMacArm64URL = ServerCodexBaseURL + "/Codex-arm64.dmg"
	DefaultMacAmd64URL  = R2CodexBaseURL + "/Codex-amd64.dmg"
	FallbackMacAmd64URL = ServerCodexBaseURL + "/Codex-amd64.dmg"
)

type Edition string

const (
	EditionMain  Edition = "main"
	EditionAgent Edition = "agent"
)

type APIRouteOption struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description"`
}

// AgentFileConfig 是代理商版同目录 agent.json 的极简配置结构：
// 代理商只需要填写一个 domain 字段，其他品牌名、Logo、API 线路、文档地址全部自动拉取！
type AgentFileConfig struct {
	Domain             string `json:"domain"`
	OfflineDownloadURL string `json:"offline_download_url,omitempty"`
}

type RuntimeProfile struct {
	Edition            Edition
	AgentConfigPath    string
	AgentConfigured    bool
	AgentDomain        string
	AgentOfflineURL    string
	SiteURL            string
	DocsURL            string
	BrandName          string
	ShortBadge         string
	LogoURL            string
	ProviderID         string
	MCPServerName      string
	SkillName          string
	StateSubDir        string
	CatalogFileName    string
	PolicyMarker       string
	TokenPrefix        string
	Routes             []APIRouteOption
	DefaultOfflineURLs map[string]string
}

var (
	runtimeMu      sync.RWMutex
	activeProfile  = MainProfile()
	overrideState  string // 供 cwj-auth / cwj-media-mcp 通过 --state-dir 指定精确状态目录
)

func MainProfile() RuntimeProfile {
	return RuntimeProfile{
		Edition:         EditionMain,
		AgentConfigured: true,
		SiteURL:         SiteURL,
		DocsURL:         DocsURL,
		BrandName:       "6606.ai",
		ShortBadge:      "6606",
		ProviderID:      ProviderID,
		MCPServerName:   MCPServerName,
		SkillName:       "6606-media",
		StateSubDir:     "6606codex",
		CatalogFileName: "cwj6606-models.json",
		PolicyMarker:    "# 6606Codex-Managed-Policy",
		TokenPrefix:     "6606-Codex",
		Routes: []APIRouteOption{
			{ID: "main", Name: "国内直连主线（CN2 GIA）", URL: MainAPIBaseURL, Description: "6606.ai 国内低延迟主线路"},
			{ID: "cf", Name: "CF 全球加速备选线", URL: CFAPIBaseURL, Description: "Cloudflare 全球加速备选线路"},
		},
		DefaultOfflineURLs: map[string]string{
			"windows":      DefaultWinCodexURL,
			"darwin_arm64": DefaultMacArm64URL,
			"darwin_amd64": DefaultMacAmd64URL,
		},
	}
}

func SetActiveProfile(p RuntimeProfile) {
	runtimeMu.Lock()
	activeProfile = p
	runtimeMu.Unlock()
}

func GetActiveProfile() RuntimeProfile {
	runtimeMu.RLock()
	defer runtimeMu.RUnlock()
	p := activeProfile
	if len(p.Routes) > 0 {
		routes := make([]APIRouteOption, len(p.Routes))
		copy(routes, p.Routes)
		p.Routes = routes
	}
	return p
}

func SetStateDirOverride(dir string) {
	runtimeMu.Lock()
	overrideState = strings.TrimSpace(dir)
	runtimeMu.Unlock()
}

// NormalizeAgentDomain 规范化站点域名（支持直接写 demo.example.com 或 https://demo.example.com）。
func NormalizeAgentDomain(raw string) (siteURL string, host string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", "", errors.New("站点域名不能为空")
	}
	if strings.Contains(strings.ToLower(s), "your-agent-domain") || strings.Contains(strings.ToLower(s), "your-site-domain") || strings.Contains(s, "你的代理商域名") || strings.Contains(s, "你的站点域名") {
		return "", "", errors.New("请先将 site.json 中的示例域名替换为您真实的中转站域名")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" {
		return "", "", errors.New("站点域名格式无效，请填写类似 https://ai.example.com 的域名")
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", "", errors.New("站点域名仅支持 https 或 http 协议")
	}
	if u.Scheme == "http" && u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1" {
		u.Scheme = "https"
	}
	cleanHost := strings.ToLower(u.Host)
	return u.Scheme + "://" + cleanHost, strings.ToLower(u.Hostname()), nil
}

func AgentSlugFromHost(host string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(host) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	s := strings.Trim(b.String(), "_")
	for strings.Contains(s, "__") {
		s = strings.ReplaceAll(s, "__", "_")
	}
	if s == "" {
		return "site"
	}
	if len(s) > 36 {
		s = s[:36]
	}
	return s
}

func BuildAgentProfile(domainRaw, cfgPath, customOfflineURL string) (RuntimeProfile, error) {
	siteURL, host, err := NormalizeAgentDomain(domainRaw)
	if err != nil {
		return RuntimeProfile{
			Edition:         EditionAgent,
			AgentConfigPath: cfgPath,
			AgentConfigured: false,
			BrandName:       "Codex 启动器",
			ShortBadge:      "AI",
			PolicyMarker:    "# CodexLauncher-Managed-Policy",
		}, err
	}
	slug := AgentSlugFromHost(host)
	badge := strings.ToUpper(host)
	if parts := strings.Split(host, "."); len(parts) > 0 && len(parts[0]) > 0 {
		badge = strings.ToUpper(parts[0])
	}
	if len(badge) > 4 {
		badge = badge[:4]
	}

	return RuntimeProfile{
		Edition:         EditionAgent,
		AgentConfigPath: cfgPath,
		AgentConfigured: true,
		AgentDomain:     host,
		AgentOfflineURL: strings.TrimSpace(customOfflineURL),
		SiteURL:         siteURL,
		DocsURL:         siteURL + "/docs",
		BrandName:       host,
		ShortBadge:      badge,
		ProviderID:      "agent_" + slug,
		MCPServerName:   "agent_media",
		SkillName:       "agent-media",
		StateSubDir:     "agent-" + slug,
		CatalogFileName: "agent-" + slug + "-models.json",
		PolicyMarker:    "# CodexLauncher-Managed-Policy",
		TokenPrefix:     "Codex-Launcher",
		Routes: []APIRouteOption{
			{ID: "primary", Name: "专属接口主线", URL: siteURL, Description: siteURL},
		},
		DefaultOfflineURLs: map[string]string{
			"windows":      DefaultWinCodexURL,
			"darwin_arm64": DefaultMacArm64URL,
			"darwin_amd64": DefaultMacAmd64URL,
		},
	}, nil
}

// agentConfigSearchDirs 计算 site.json 的查找顺序：
// macOS 上优先查找与 .app 同级目录（方便外部编辑），其次查找 .app/Contents/Resources（拖进「应用程序」或 App Translocation 均不丢配置），
// 再查找 Contents/MacOS、~/Library/Application Support/CodexLauncher 与当前工作目录。
func agentConfigSearchDirs(goos, exePath, homeDir, wd string) []string {
	dirs := make([]string, 0, 5)
	addDir := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		for _, existing := range dirs {
			if existing == d {
				return
			}
		}
		dirs = append(dirs, d)
	}

	if exePath != "" {
		exeDir := filepath.Dir(exePath)
		normalizedExeDir := strings.ReplaceAll(exeDir, "\\", "/")
		if goos == "darwin" && strings.Contains(normalizedExeDir, ".app/Contents/MacOS") {
			contentsDir := filepath.Dir(exeDir)
			appBundleDir := filepath.Dir(contentsDir)
			appParent := filepath.Dir(appBundleDir)
			addDir(appParent)
			addDir(filepath.Join(contentsDir, "Resources"))
			addDir(exeDir)
		} else {
			addDir(exeDir)
		}
	}
	if goos == "darwin" && strings.TrimSpace(homeDir) != "" {
		addDir(filepath.Join(homeDir, "Library", "Application Support", "CodexLauncher"))
	}
	addDir(wd)
	return dirs
}

// FindOrDefaultAgentConfigPath 查找 site.json（向下兼容 agent.json）并返回默认写入路径。
func FindOrDefaultAgentConfigPath() (foundPath string, defaultWritePath string) {
	fileNames := []string{"site.json", "agent.json"}
	exePath, _ := os.Executable()
	homeDir, _ := os.UserHomeDir()
	wd, _ := os.Getwd()
	dirs := agentConfigSearchDirs(runtime.GOOS, exePath, homeDir, wd)

	for _, dir := range dirs {
		for _, fn := range fileNames {
			p := filepath.Join(dir, fn)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
				return p, p
			}
		}
	}
	if len(dirs) > 0 {
		return "", filepath.Join(dirs[0], "site.json")
	}
	return "", "site.json"
}

func LoadAgentConfigFile() (*AgentFileConfig, string, error) {
	found, defPath := FindOrDefaultAgentConfigPath()
	if found == "" {
		return nil, defPath, os.ErrNotExist
	}
	raw, err := os.ReadFile(found)
	if err != nil {
		return nil, found, err
	}
	raw = []byte(strings.TrimPrefix(string(raw), "\uFEFF"))
	var cfg AgentFileConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, found, errors.New("site.json 格式有误，请检查是否为合法 JSON，例如 {\"domain\": \"https://你的域名.com\"}")
	}
	return &cfg, found, nil
}

func SaveAgentConfigFile(targetPath string, fileCfg AgentFileConfig) error {
	if strings.TrimSpace(targetPath) == "" {
		_, targetPath = FindOrDefaultAgentConfigPath()
	}
	data, err := json.MarshalIndent(fileCfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err == nil {
		if err := os.WriteFile(targetPath, append(data, '\n'), 0o644); err == nil {
			return nil
		}
	}
	// macOS 若 .app 处于只读镜像或 App Translocation 路径，自动降级保存到用户 Application Support 目录
	if runtime.GOOS == "darwin" {
		if homeDir, err := os.UserHomeDir(); err == nil && homeDir != "" {
			fallback := filepath.Join(homeDir, "Library", "Application Support", "CodexLauncher", "site.json")
			if err := os.MkdirAll(filepath.Dir(fallback), 0o755); err != nil {
				return err
			}
			return os.WriteFile(fallback, append(data, '\n'), 0o644)
		}
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
		return err
	}
	return os.WriteFile(targetPath, append(data, '\n'), 0o644)
}

type KeyRole string

const (
	RoleChat  KeyRole = "chat"
	RoleImage KeyRole = "image"
	RoleVideo KeyRole = "video"
)

type MediaMode string

const (
	MediaModeAsk     MediaMode = "ask"     // 每次出图/出视频前先列出可用模型询问用户
	MediaModeDefault MediaMode = "default" // 直接使用用户设置的默认模型，除非用户口头指定别的模型
)

type RoleSlot struct {
	Configured bool     `json:"configured"`
	MaskedKey  string   `json:"masked_key"`
	GroupName  string   `json:"group_name"`
	TokenName  string   `json:"token_name"`
	ModelCount int      `json:"model_count"`
	Models     []string `json:"models"`
	UpdatedAt  string   `json:"updated_at"`
}

type MediaSettings struct {
	ImageMode           MediaMode `json:"image_mode"`
	DefaultImageModel   string    `json:"default_image_model"`
	DefaultImageSize    string    `json:"default_image_size"`
	DefaultImageQuality string    `json:"default_image_quality"`

	VideoMode           MediaMode `json:"video_mode"`
	DefaultVideoModel   string    `json:"default_video_model"`
	DefaultVideoAspect  string    `json:"default_video_aspect"`
	DefaultVideoRes     string    `json:"default_video_resolution"`
	DefaultVideoSeconds int       `json:"default_video_seconds"`
	OutputDir           string    `json:"output_dir"`
}

type AppConfig struct {
	Version             int              `json:"version"`
	Edition             Edition          `json:"edition"`
	BrandName           string           `json:"brand_name"`
	SiteURL             string           `json:"site_url"`
	Route               string           `json:"route"` // 选中的线路 ID（如 main / cf / primary / route_0）
	ActiveAPIBaseURL    string           `json:"active_api_base_url"`
	AllowedAPIBaseURLs  []string         `json:"allowed_api_base_urls"`
	Username             string        `json:"username"`
	UserID               int           `json:"user_id"`
	RememberLogin        *bool         `json:"remember_login,omitempty"`         // 默认 true：加密记住账号密码与登录会话，下次启动自动登录
	DefaultChatModel     string        `json:"default_chat_model"`
	DefaultReasoning    string           `json:"default_reasoning"`
	AutoSyncModels       bool          `json:"auto_sync_models"`
	MinimizeOnClose      *bool         `json:"minimize_on_close,omitempty"`      // 默认 true：点右上角 × 自动收起到右下角系统托盘
	AutoStartInitialized bool          `json:"auto_start_initialized,omitempty"` // 首次启动时自动默认开启开机自启
	AutoStartEnabled     *bool         `json:"auto_start_enabled,omitempty"`
	AutoCheckUpdate      *bool         `json:"auto_check_update,omitempty"`      // 默认 true：启动时自动检查软件新版本并弹窗提醒
	ForceChineseUI       *bool         `json:"force_chinese_ui,omitempty"`       // 默认 true：安装/应用配置时自动把 Codex 界面设为简体中文（zh-CN）
	SkippedUpdateVersion string        `json:"skipped_update_version,omitempty"` // 用户选择“跳过此版本”时记住版本号
	GuideDismissed       bool          `json:"guide_dismissed"`
	TourCompleted        bool          `json:"tour_completed"`
	TourNeverShow        bool          `json:"tour_never_show"`
	RemoteCatalogURL    string           `json:"remote_catalog_url"`
	OfflineDownloadURL  string           `json:"offline_download_url"`
	ManifestURL         string           `json:"manifest_url"`
	Chat                RoleSlot         `json:"chat"`
	Image               RoleSlot         `json:"image"`
	Video               RoleSlot         `json:"video"`
	Media               MediaSettings    `json:"media"`
	LastCatalogSyncAt     string           `json:"last_catalog_sync_at"`
	LastCatalogSource     string           `json:"last_catalog_source"`
	LastCatalogModelCnt   int              `json:"last_catalog_model_count"`
	CloudDefaultsSyncedAt string           `json:"cloud_defaults_synced_at,omitempty"`
	UserCustomizedBasic   bool             `json:"user_customized_basic,omitempty"`
	UserCustomizedMedia   bool             `json:"user_customized_media,omitempty"`
}

// APIBaseURL 仅返回当前版本允许的官方/代理商专属线路，绝不放开外部第三方地址。
func (c *AppConfig) APIBaseURL() string {
	prof := GetActiveProfile()
	if len(prof.Routes) > 0 {
		for _, r := range prof.Routes {
			if r.ID == c.Route && strings.TrimSpace(r.URL) != "" {
				return strings.TrimRight(strings.TrimSpace(r.URL), "/")
			}
		}
		if strings.TrimSpace(prof.Routes[0].URL) != "" {
			return strings.TrimRight(strings.TrimSpace(prof.Routes[0].URL), "/")
		}
	}
	if u := strings.TrimRight(strings.TrimSpace(c.ActiveAPIBaseURL), "/"); u != "" {
		return u
	}
	return MainAPIBaseURL
}

func (c *AppConfig) APIV1URL() string {
	return c.APIBaseURL() + "/v1"
}

func (c *AppConfig) IsAllowedAPIURL(raw string) bool {
	target := strings.TrimRight(strings.TrimSpace(raw), "/")
	if target == "" {
		return false
	}
	prof := GetActiveProfile()
	if prof.Edition == EditionMain {
		return target == MainAPIBaseURL || target == CFAPIBaseURL
	}
	for _, r := range prof.Routes {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(r.URL), "/"), target) {
			return true
		}
	}
	for _, u := range c.AllowedAPIBaseURLs {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(u), "/"), target) {
			return true
		}
	}
	if prof.SiteURL != "" && strings.EqualFold(strings.TrimRight(prof.SiteURL, "/"), target) {
		return true
	}
	if c.ActiveAPIBaseURL != "" && strings.EqualFold(strings.TrimRight(c.ActiveAPIBaseURL, "/"), target) {
		return true
	}
	return false
}

func CodexHomeDir() (string, error) {
	if v := strings.TrimSpace(os.Getenv("CODEX_HOME")); v != "" {
		abs, err := filepath.Abs(v)
		if err != nil {
			return "", err
		}
		return abs, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".codex"), nil
}

func StateDir() (string, error) {
	runtimeMu.RLock()
	ov := overrideState
	sub := activeProfile.StateSubDir
	runtimeMu.RUnlock()
	if ov != "" {
		return ov, nil
	}
	if sub == "" {
		sub = "6606codex"
	}
	codexHome, err := CodexHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(codexHome, sub), nil
}

func ConfigPath() (string, error) {
	dir, err := StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func SystemPolicyDir() string {
	if runtime.GOOS == "windows" {
		pd := os.Getenv("ProgramData")
		if pd == "" {
			pd = `C:\ProgramData`
		}
		return filepath.Join(pd, "OpenAI", "Codex")
	}
	return "/etc/codex"
}

func SystemBinDir() string {
	if runtime.GOOS == "windows" {
		return SystemPolicyDir()
	}
	if runtime.GOOS == "darwin" {
		return "/Library/Application Support/CodexManager"
	}
	return "/usr/local/lib/codexmanager"
}

func SystemRequirementsPath() string {
	return filepath.Join(SystemPolicyDir(), "requirements.toml")
}

func SystemCatalogPath() string {
	name := GetActiveProfile().CatalogFileName
	if name == "" {
		name = "cwj6606-models.json"
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(SystemPolicyDir(), name)
	}
	return filepath.Join(SystemBinDir(), name)
}

func SystemAuthBinPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(SystemBinDir(), "cwj-auth.exe")
	}
	return filepath.Join(SystemBinDir(), "cwj-auth")
}

func SystemMCPBinPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(SystemBinDir(), "cwj-media-mcp.exe")
	}
	return filepath.Join(SystemBinDir(), "cwj-media-mcp")
}

func DefaultOutputDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "codex-media"
	}
	prof := GetActiveProfile()
	folder := "6606Codex"
	if prof.Edition == EditionAgent {
		folder = "CodexMedia"
	}
	return filepath.Join(home, "Pictures", folder)
}

func Default() *AppConfig {
	prof := GetActiveProfile()
	defaultRoute := "main"
	if len(prof.Routes) > 0 {
		defaultRoute = prof.Routes[0].ID
	}
	allowed := make([]string, 0, len(prof.Routes))
	for _, r := range prof.Routes {
		allowed = append(allowed, strings.TrimRight(r.URL, "/"))
	}
	activeURL := MainAPIBaseURL
	if len(allowed) > 0 {
		activeURL = allowed[0]
	}
	trueVal := true
	return &AppConfig{
		Version:            1,
		Edition:            prof.Edition,
		BrandName:          prof.BrandName,
		SiteURL:            prof.SiteURL,
		Route:              defaultRoute,
		ActiveAPIBaseURL:   activeURL,
		AllowedAPIBaseURLs: allowed,
		DefaultReasoning:   "medium",
		AutoSyncModels:     true,
		MinimizeOnClose:    &trueVal,
		ForceChineseUI:     &trueVal,
		Media: MediaSettings{
			ImageMode:           MediaModeAsk,
			DefaultImageSize:    "1:1",
			DefaultImageQuality: "1K",
			VideoMode:           MediaModeAsk,
			DefaultVideoAspect:  "16:9",
			DefaultVideoRes:     "720p",
			DefaultVideoSeconds: 5,
			OutputDir:           DefaultOutputDir(),
		},
	}
}

func Load() (*AppConfig, error) {
	p, err := ConfigPath()
	if err != nil {
		return Default(), err
	}
	data, err := os.ReadFile(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		return Default(), err
	}
	cfg := Default()
	if err := json.Unmarshal(data, cfg); err != nil {
		return Default(), err
	}
	cfg.Normalize()
	return cfg, nil
}

func (c *AppConfig) Normalize() {
	prof := GetActiveProfile()
	if c.Edition == "" {
		c.Edition = prof.Edition
	}
	if prof.BrandName != "" {
		c.BrandName = prof.BrandName
	}
	if prof.SiteURL != "" {
		c.SiteURL = prof.SiteURL
	}
	if len(prof.Routes) > 0 {
		found := false
		allowed := make([]string, 0, len(prof.Routes))
		for _, r := range prof.Routes {
			u := strings.TrimRight(strings.TrimSpace(r.URL), "/")
			if u != "" {
				allowed = append(allowed, u)
			}
			if r.ID == c.Route {
				found = true
				c.ActiveAPIBaseURL = u
			}
		}
		if !found {
			c.Route = prof.Routes[0].ID
			c.ActiveAPIBaseURL = strings.TrimRight(strings.TrimSpace(prof.Routes[0].URL), "/")
		}
		c.AllowedAPIBaseURLs = allowed
	}
	if c.DefaultReasoning == "" {
		c.DefaultReasoning = "medium"
	}
	if c.Media.ImageMode != MediaModeDefault {
		c.Media.ImageMode = MediaModeAsk
	}
	if c.Media.VideoMode != MediaModeDefault {
		c.Media.VideoMode = MediaModeAsk
	}
	if strings.TrimSpace(c.Media.DefaultImageSize) == "" {
		c.Media.DefaultImageSize = "1:1"
	}
	if strings.TrimSpace(c.Media.DefaultVideoAspect) == "" {
		c.Media.DefaultVideoAspect = "16:9"
	}
	if strings.TrimSpace(c.Media.DefaultVideoRes) == "" {
		c.Media.DefaultVideoRes = "720p"
	}
	if c.Media.DefaultVideoSeconds <= 0 {
		c.Media.DefaultVideoSeconds = 5
	}
	if c.MinimizeOnClose == nil {
		t := true
		c.MinimizeOnClose = &t
	}
	if c.ForceChineseUI == nil {
		t := true
		c.ForceChineseUI = &t
	}
	if strings.TrimSpace(c.Media.OutputDir) == "" {
		c.Media.OutputDir = DefaultOutputDir()
	}
}

// ShouldForceChineseUI 返回是否自动将 Codex 客户端界面切换为简体中文（默认 true）。
func (c *AppConfig) ShouldForceChineseUI() bool {
	if c == nil || c.ForceChineseUI == nil {
		return true
	}
	return *c.ForceChineseUI
}

func Save(cfg *AppConfig) error {
	cfg.Normalize()
	p, err := ConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func NowString() string {
	return time.Now().Format("2006-01-02 15:04:05")
}
