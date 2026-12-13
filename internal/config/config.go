package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	SiteURL             = "https://www.6606.ai"
	DocsURL             = "https://docs.6606.ai"
	MainAPIBaseURL      = "https://api.6606.ai"
	CFAPIBaseURL        = "https://cf.6606.ai"
	ProviderID          = "cwj6606"
	ProviderDisplay     = "创无界 6606"
	MCPServerName       = "cwj6606_media"
	DefaultWinCodexURL  = "https://www.6606.ai/downloads/codex/ChatGPT-x64.msix"
	DefaultMacArm64URL  = "https://www.6606.ai/downloads/codex/Codex-arm64.dmg"
	DefaultMacAmd64URL  = "https://www.6606.ai/downloads/codex/Codex-amd64.dmg"
)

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

	VideoMode            MediaMode `json:"video_mode"`
	DefaultVideoModel    string    `json:"default_video_model"`
	DefaultVideoAspect   string    `json:"default_video_aspect"`
	DefaultVideoRes      string    `json:"default_video_resolution"`
	DefaultVideoSeconds  int       `json:"default_video_seconds"`
	OutputDir            string    `json:"output_dir"`
}

type AppConfig struct {
	Version              int           `json:"version"`
	Route                string        `json:"route"` // "main" (api.6606.ai) 或 "cf" (cf.6606.ai)
	Username             string        `json:"username"`
	UserID               int           `json:"user_id"`
	DefaultChatModel     string        `json:"default_chat_model"`
	DefaultReasoning     string        `json:"default_reasoning"`
	AutoSyncModels       bool          `json:"auto_sync_models"`
	GuideDismissed       bool          `json:"guide_dismissed"`
	RemoteCatalogURL     string        `json:"remote_catalog_url"`      // 预留：未来对接 6606 后台可视化开关接口
	OfflineDownloadURL   string        `json:"offline_download_url"`    // 服务器存放的官方原版离线包下载地址
	Chat                 RoleSlot      `json:"chat"`
	Image                RoleSlot      `json:"image"`
	Video                RoleSlot      `json:"video"`
	Media                MediaSettings `json:"media"`
	LastCatalogSyncAt    string        `json:"last_catalog_sync_at"`
	LastCatalogSource    string        `json:"last_catalog_source"`
	LastCatalogModelCnt  int           `json:"last_catalog_model_count"`
}

// AllowedAPIBaseURL 强制限制仅允许 6606.ai 官方两条线路，绝不允许外部地址。
func (c *AppConfig) APIBaseURL() string {
	if strings.EqualFold(strings.TrimSpace(c.Route), "cf") {
		return CFAPIBaseURL
	}
	return MainAPIBaseURL
}

func (c *AppConfig) APIV1URL() string {
	return c.APIBaseURL() + "/v1"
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
	codexHome, err := CodexHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(codexHome, "6606codex"), nil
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
		return "/Library/Application Support/6606Codex"
	}
	return "/usr/local/lib/6606codex"
}

func SystemRequirementsPath() string {
	return filepath.Join(SystemPolicyDir(), "requirements.toml")
}

func SystemCatalogPath() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(SystemPolicyDir(), "cwj6606-models.json")
	}
	return filepath.Join(SystemBinDir(), "cwj6606-models.json")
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
		return "6606-media"
	}
	return filepath.Join(home, "Pictures", "6606Codex")
}

func Default() *AppConfig {
	return &AppConfig{
		Version:          1,
		Route:            "main",
		DefaultReasoning: "medium",
		AutoSyncModels:   true,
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
	if c.Route != "main" && c.Route != "cf" {
		c.Route = "main"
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
	if strings.TrimSpace(c.Media.OutputDir) == "" {
		c.Media.OutputDir = DefaultOutputDir()
	}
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
