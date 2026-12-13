package installer

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/6606ai/6606codex/internal/config"
)

type CodexVersionItem struct {
	Version     string  `json:"version"`
	Platform    string  `json:"platform"` // windows | darwin
	Arch        string  `json:"arch"`     // amd64 | arm64 | universal
	Filename    string  `json:"filename"`
	URL         string  `json:"url"`
	FallbackURL string  `json:"fallback_url,omitempty"`
	SHA256      string  `json:"sha256,omitempty"`
	SizeMB      float64 `json:"size_mb,omitempty"`
	ReleasedAt  string  `json:"released_at,omitempty"`
	Notes       string  `json:"notes,omitempty"`
	IsLatest    bool    `json:"is_latest,omitempty"`
	SourceTag   string  `json:"source_tag,omitempty"` // R2 加速镜像 / 服务器兜底镜像 / 本地就绪
}

type CodexManifest struct {
	UpdatedAt string             `json:"updated_at"`
	Source    string             `json:"source"`
	Packages  []CodexVersionItem `json:"packages"`
}

// ServerCodexDirURL 返回当前版本的服务器兜底安装包目录（绝不走 GitHub）。
func ServerCodexDirURL() string {
	prof := config.GetActiveProfile()
	if prof.Edition == config.EditionAgent && strings.TrimSpace(prof.SiteURL) != "" {
		return strings.TrimRight(strings.TrimSpace(prof.SiteURL), "/") + "/downloads/codex"
	}
	return config.ServerCodexBaseURL
}

// ServerFallbackURLForFilename 根据文件名拼出服务器兜底下载地址。
func ServerFallbackURLForFilename(filename string) string {
	fn := strings.TrimLeft(strings.TrimSpace(filename), "/")
	if fn == "" {
		return FallbackDownloadURL()
	}
	return ServerCodexDirURL() + "/" + fn
}

// FetchAvailableVersions 获取适合当前系统的 Codex 官方安装包版本列表：
// 严格遵循「先从 R2 加速桶获取，连不上自动切换服务器兜底」，绝不依赖 GitHub。
func FetchAvailableVersions(ctx context.Context, customManifestURL, customOfflineURL string) CodexManifest {
	out := CodexManifest{
		Source:   "R2 加速桶（连不上自动切服务器）",
		Packages: make([]CodexVersionItem, 0, 6),
	}

	// 1. 按优先级拉取远程版本清单 codex-manifest.json：管理员自定义 > R2 主地址 > 服务器兜底地址
	type manifestCandidate struct {
		url   string
		label string
	}
	candidates := make([]manifestCandidate, 0, 4)
	if u := strings.TrimSpace(customManifestURL); u != "" {
		candidates = append(candidates, manifestCandidate{url: u, label: "自定义镜像清单"})
	}
	if u := strings.TrimSpace(customOfflineURL); u != "" {
		if idx := strings.LastIndex(u, "/"); idx > 8 {
			candidates = append(candidates, manifestCandidate{url: u[:idx+1] + "codex-manifest.json", label: "自定义服务器清单"})
		}
	}
	candidates = append(candidates,
		manifestCandidate{url: config.DefaultManifestURL, label: "R2 加速镜像"},
		manifestCandidate{url: ServerCodexDirURL() + "/codex-manifest.json", label: "服务器兜底镜像"},
	)

	seen := map[string]bool{}
	for _, cand := range candidates {
		if cand.url == "" || seen[cand.url] {
			continue
		}
		seen[cand.url] = true
		if m, err := fetchManifestJSON(ctx, cand.url); err == nil && len(m.Packages) > 0 {
			filtered := filterForCurrentPlatform(m.Packages)
			if len(filtered) > 0 {
				for i := range filtered {
					if strings.TrimSpace(filtered[i].FallbackURL) == "" {
						filtered[i].FallbackURL = ServerFallbackURLForFilename(filtered[i].Filename)
					}
					if filtered[i].SourceTag == "" {
						filtered[i].SourceTag = cand.label
					}
				}
				out.UpdatedAt = m.UpdatedAt
				out.Source = cand.label
				out.Packages = append(out.Packages, filtered...)
				break
			}
		}
	}

	// 2. 若远程清单暂未返回条目，补充 R2 主链 + 服务器兜底链默认条目
	if len(out.Packages) == 0 {
		primaryURL := DefaultDownloadURL(customOfflineURL)
		fallbackURL := FallbackDownloadURL()
		if runtime.GOOS == "darwin" {
			if runtime.GOARCH == "amd64" {
				out.Packages = append(out.Packages, CodexVersionItem{
					Version:     "最新正式版（Intel Mac）",
					Platform:    "darwin",
					Arch:        "amd64",
					Filename:    "Codex-amd64.dmg",
					URL:         primaryURL,
					FallbackURL: fallbackURL,
					Notes:       "优先从 R2 加速桶下载，异常时自动切服务器兜底；下完自动打开安装窗口",
					IsLatest:    true,
					SourceTag:   "R2 优先 / 服务器兜底",
				})
			} else {
				out.Packages = append(out.Packages, CodexVersionItem{
					Version:     "最新正式版（Apple Silicon M 系列）",
					Platform:    "darwin",
					Arch:        "arm64",
					Filename:    "Codex-arm64.dmg",
					URL:         primaryURL,
					FallbackURL: fallbackURL,
					Notes:       "优先从 R2 加速桶下载，异常时自动切服务器兜底；下完自动打开安装窗口",
					IsLatest:    true,
					SourceTag:   "R2 优先 / 服务器兜底",
				})
			}
		} else {
			out.Packages = append(out.Packages, CodexVersionItem{
				Version:     "官方原版最新版（Windows x64）",
				Platform:    "windows",
				Arch:        "amd64",
				Filename:    "ChatGPT-x64.msix",
				URL:         primaryURL,
				FallbackURL: fallbackURL,
				Notes:       "优先从 R2 加速桶下载，异常时自动切服务器兜底；下完自动打开微软官方安装窗口",
				IsLatest:    true,
				SourceTag:   "R2 优先 / 服务器兜底",
			})
		}
	}

	// 3. 如当前软件目录已存在本地离线包，置顶提示可直接打开安装
	if localPkg := FindOfflinePackage(); localPkg != "" {
		var sizeMB float64
		if fi, err := os.Stat(localPkg); err == nil {
			sizeMB = float64(fi.Size()) / (1024 * 1024)
		}
		out.Packages = append([]CodexVersionItem{{
			Version:   "当前目录已有离线包",
			Platform:  runtime.GOOS,
			Arch:      runtime.GOARCH,
			Filename:  filepath.Base(localPkg),
			URL:       "local://" + localPkg,
			SizeMB:    sizeMB,
			Notes:     "已保存在本软件目录，无需重复下载，点一下立刻打开安装窗口",
			SourceTag: "本地就绪",
		}}, out.Packages...)
	}

	return out
}

func fetchManifestJSON(ctx context.Context, rawURL string) (*CodexManifest, error) {
	if !strings.HasPrefix(rawURL, "https://") {
		return nil, os.ErrInvalid
	}
	tctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(tctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "6606Codex/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, os.ErrNotExist
	}
	var m CodexManifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

func filterForCurrentPlatform(items []CodexVersionItem) []CodexVersionItem {
	out := make([]CodexVersionItem, 0, len(items))
	for _, it := range items {
		if !strings.EqualFold(it.Platform, runtime.GOOS) {
			continue
		}
		if it.Arch != "" && !strings.EqualFold(it.Arch, "universal") && !strings.EqualFold(it.Arch, runtime.GOARCH) {
			continue
		}
		if strings.TrimSpace(it.URL) == "" {
			continue
		}
		out = append(out, it)
	}
	return out
}
