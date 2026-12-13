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
	Version    string  `json:"version"`
	Platform   string  `json:"platform"` // windows | darwin
	Arch       string  `json:"arch"`     // amd64 | arm64 | universal
	Filename   string  `json:"filename"`
	URL        string  `json:"url"`
	SHA256     string  `json:"sha256,omitempty"`
	SizeMB     float64 `json:"size_mb,omitempty"`
	ReleasedAt string  `json:"released_at,omitempty"`
	Notes      string  `json:"notes,omitempty"`
	IsLatest   bool    `json:"is_latest,omitempty"`
	SourceTag  string  `json:"source_tag,omitempty"` // 镜像服务器 / OpenAI 官方直链 / 本地离线包
}

type CodexManifest struct {
	UpdatedAt string             `json:"updated_at"`
	Source    string             `json:"source"`
	Packages  []CodexVersionItem `json:"packages"`
}

// FetchAvailableVersions 获取适合当前系统的 Codex 官方安装包版本列表（支持多版本选择安装）。
func FetchAvailableVersions(ctx context.Context, customManifestURL, customOfflineURL string) CodexManifest {
	out := CodexManifest{
		Source:   "官方默认来源",
		Packages: make([]CodexVersionItem, 0, 6),
	}

	// 1. 优先尝试拉取远程版本清单 codex-manifest.json（由定时同步工作流或站长服务器自动维护）
	manifestURLs := make([]string, 0, 3)
	if u := strings.TrimSpace(customManifestURL); u != "" {
		manifestURLs = append(manifestURLs, u)
	}
	if u := strings.TrimSpace(customOfflineURL); u != "" {
		if idx := strings.LastIndex(u, "/"); idx > 8 {
			manifestURLs = append(manifestURLs, u[:idx+1]+"codex-manifest.json")
		}
	}
	manifestURLs = append(manifestURLs, config.DefaultManifestURL)

	for _, mu := range manifestURLs {
		if m, err := fetchManifestJSON(ctx, mu); err == nil && len(m.Packages) > 0 {
			filtered := filterForCurrentPlatform(m.Packages)
			if len(filtered) > 0 {
				out.UpdatedAt = m.UpdatedAt
				out.Source = "自动同步版本清单"
				out.Packages = append(out.Packages, filtered...)
				break
			}
		}
	}

	// 2. 若远程清单暂未包含条目，补充默认服务器直链 / 官方直链（保证随时可用）
	if len(out.Packages) == 0 {
		if runtime.GOOS == "darwin" {
			if runtime.GOARCH == "amd64" {
				out.Packages = append(out.Packages, CodexVersionItem{
					Version:   "最新正式版（Intel Mac）",
					Platform:  "darwin",
					Arch:      "amd64",
					Filename:  "Codex-latest-x64.dmg",
					URL:       DefaultDownloadURL(customOfflineURL),
					Notes:     "OpenAI 官方直链，下载到当前目录后自动打开安装",
					IsLatest:  true,
					SourceTag: "OpenAI 官方直链",
				})
			} else {
				out.Packages = append(out.Packages, CodexVersionItem{
					Version:   "最新正式版（Apple Silicon M 系列）",
					Platform:  "darwin",
					Arch:      "arm64",
					Filename:  "Codex.dmg",
					URL:       DefaultDownloadURL(customOfflineURL),
					Notes:     "OpenAI 官方直链，下载到当前目录后自动打开安装",
					IsLatest:  true,
					SourceTag: "OpenAI 官方直链",
				})
			}
		} else {
			out.Packages = append(out.Packages, CodexVersionItem{
				Version:   "服务器托管最新版（Windows x64）",
				Platform:  "windows",
				Arch:      "amd64",
				Filename:  "ChatGPT-x64.msix",
				URL:       DefaultDownloadURL(customOfflineURL),
				Notes:     "下载到当前目录后自动打开微软官方安装窗口，点击安装即可",
				IsLatest:  true,
				SourceTag: "服务器离线镜像",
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
	req.Header.Set("User-Agent", "CodexLauncher/1.0")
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
