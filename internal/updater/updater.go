package updater

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/6606ai/6606codex/internal/config"
	"github.com/6606ai/6606codex/internal/installer"
)

const (
	// PrimaryAdminAppManURL 优先直连后台「Codex 管理工具」合并清单（R2 最新安装包 + 后台强制更新/文案覆盖）。
	PrimaryAdminAppManURL = "https://www.6606.ai/api/codex-client/app-manifest"
	R2AppBaseURL          = "https://dl.6606.ai/app"
	ServerAppBaseURL      = "https://www.6606.ai/downloads/app"
	DefaultAppManURL      = R2AppBaseURL + "/app-manifest.json"
	FallbackAppManURL     = ServerAppBaseURL + "/app-manifest.json"
)

type AppAssetItem struct {
	Edition     string  `json:"edition"`  // main | agent
	Platform    string  `json:"platform"` // windows | darwin
	Arch        string  `json:"arch"`     // amd64 | arm64
	Filename    string  `json:"filename"`
	URL         string  `json:"url"`
	FallbackURL string  `json:"fallback_url,omitempty"`
	SHA256      string  `json:"sha256,omitempty"`
	SizeMB      float64 `json:"size_mb,omitempty"`
}

type AppManifest struct {
	Version    string         `json:"version"`
	ReleasedAt string         `json:"released_at"`
	Notes      string         `json:"notes"`
	Force      bool           `json:"force,omitempty"`
	Assets     []AppAssetItem `json:"assets"`
}

type UpdateCheckResult struct {
	CurrentVersion string  `json:"current_version"`
	LatestVersion  string  `json:"latest_version"`
	HasUpdate      bool    `json:"has_update"`
	Skipped        bool    `json:"skipped"`
	Force          bool    `json:"force"`
	ReleasedAt     string  `json:"released_at"`
	Notes          string  `json:"notes"`
	Filename       string  `json:"filename"`
	DownloadURL    string  `json:"download_url"`
	FallbackURL    string  `json:"fallback_url"`
	SHA256         string  `json:"sha256"`
	SizeMB         float64 `json:"size_mb"`
	SourceLabel    string  `json:"source_label"`
	Error          string  `json:"error,omitempty"`
}

type UpdateProgress struct {
	Status       string  `json:"status"` // downloading / verifying / applying / done / error
	Percent      float64 `json:"percent"`
	DownloadedMB float64 `json:"downloaded_mb"`
	TotalMB      float64 `json:"total_mb"`
	SpeedMB      float64 `json:"speed_mb"`
	Message      string  `json:"message"`
}

// CompareVersions 比较语义化版本号（如 "1.0.3" 与 "v1.0.4"）：a < b 返回 -1，a == b 返回 0，a > b 返回 1。
func CompareVersions(a, b string) int {
	pa := parseSemverParts(a)
	pb := parseSemverParts(b)
	maxLen := len(pa)
	if len(pb) > maxLen {
		maxLen = len(pb)
	}
	for i := 0; i < maxLen; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va < vb {
			return -1
		}
		if va > vb {
			return 1
		}
	}
	return 0
}

func parseSemverParts(raw string) []int {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(raw, "v"), "V"))
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	if s == "" {
		return []int{0}
	}
	fields := strings.Split(s, ".")
	out := make([]int, 0, len(fields))
	for _, f := range fields {
		n, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil {
			n = 0
		}
		out = append(out, n)
	}
	return out
}

func serverAppDirURL() string {
	prof := config.GetActiveProfile()
	if prof.Edition == config.EditionAgent && strings.TrimSpace(prof.SiteURL) != "" {
		return strings.TrimRight(strings.TrimSpace(prof.SiteURL), "/") + "/downloads/app"
	}
	return ServerAppBaseURL
}

// CheckForUpdate 优先从 R2 加速桶检测最新版本，失败自动回退到站点服务器（绝不依赖 GitHub）。
func CheckForUpdate(ctx context.Context, currentVersion string, edition config.Edition, skippedVersion string) UpdateCheckResult {
	res := UpdateCheckResult{
		CurrentVersion: normalizeVersion(currentVersion),
		LatestVersion:  normalizeVersion(currentVersion),
	}

	type cand struct {
		url   string
		label string
	}
	candidates := []cand{
		{url: PrimaryAdminAppManURL, label: "云端实时节点"},
		{url: DefaultAppManURL, label: "R2 加速节点"},
		{url: serverAppDirURL() + "/app-manifest.json", label: "服务器兜底节点"},
	}

	var manifest *AppManifest
	var sourceLabel string
	var lastErr error
	seen := map[string]bool{}
	for _, c := range candidates {
		if c.url == "" || seen[c.url] {
			continue
		}
		seen[c.url] = true
		m, err := fetchAppManifest(ctx, c.url)
		if err == nil && m != nil && strings.TrimSpace(m.Version) != "" && len(m.Assets) > 0 {
			manifest = m
			sourceLabel = c.label
			break
		}
		lastErr = err
	}
	if manifest == nil {
		if lastErr != nil {
			res.Error = "暂时无法连接更新节点，稍后再试"
		}
		return res
	}

	res.LatestVersion = normalizeVersion(manifest.Version)
	res.ReleasedAt = manifest.ReleasedAt
	res.Notes = strings.TrimSpace(manifest.Notes)
	res.Force = manifest.Force
	res.SourceLabel = sourceLabel

	if CompareVersions(res.CurrentVersion, res.LatestVersion) >= 0 {
		return res
	}

	asset := matchAsset(manifest.Assets, edition, runtime.GOOS, runtime.GOARCH)
	if asset == nil {
		return res
	}

	res.HasUpdate = true
	res.Filename = asset.Filename
	res.DownloadURL = strings.TrimSpace(asset.URL)
	res.FallbackURL = strings.TrimSpace(asset.FallbackURL)
	if res.FallbackURL == "" && asset.Filename != "" {
		res.FallbackURL = serverAppDirURL() + "/" + asset.Filename
	}
	res.SHA256 = strings.ToLower(strings.TrimSpace(asset.SHA256))
	res.SizeMB = asset.SizeMB
	if !res.Force && skippedVersion != "" && normalizeVersion(skippedVersion) == res.LatestVersion {
		res.Skipped = true
	}
	return res
}

func normalizeVersion(v string) string {
	s := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V"))
	if s == "" {
		return "0.0.0"
	}
	return s
}

func matchAsset(assets []AppAssetItem, edition config.Edition, goos, goarch string) *AppAssetItem {
	ed := string(edition)
	if ed == "" {
		ed = string(config.EditionMain)
	}
	for i := range assets {
		a := &assets[i]
		if !strings.EqualFold(a.Edition, ed) {
			continue
		}
		if !strings.EqualFold(a.Platform, goos) {
			continue
		}
		if a.Arch != "" && !strings.EqualFold(a.Arch, goarch) && !strings.EqualFold(a.Arch, "universal") {
			continue
		}
		if strings.TrimSpace(a.URL) != "" {
			return a
		}
	}
	return nil
}

func fetchAppManifest(ctx context.Context, rawURL string) (*AppManifest, error) {
	if !strings.HasPrefix(rawURL, "https://") {
		return nil, errors.New("仅允许 HTTPS 更新清单")
	}
	tctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(tctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "6606Codex-Updater/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 6 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var m AppManifest
	if err := json.NewDecoder(resp.Body).Decode(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

// DownloadAndVerify 下载更新包（R2 优先 + 服务器自动兜底）并校验 SHA-256 哈希。
func DownloadAndVerify(ctx context.Context, info UpdateCheckResult, onProgress func(UpdateProgress)) (string, error) {
	if strings.TrimSpace(info.DownloadURL) == "" {
		return "", errors.New("未找到适合当前系统的更新包下载地址")
	}
	fn := strings.TrimSpace(info.Filename)
	if fn == "" {
		fn = fmt.Sprintf("update-%s.bin", info.LatestVersion)
	}
	stageDir := filepath.Join(os.TempDir(), "6606codex-selfupdate-"+info.LatestVersion)
	if err := os.MkdirAll(stageDir, 0o755); err != nil {
		return "", err
	}
	dstPath := filepath.Join(stageDir, fn)

	emit := func(p UpdateProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	emit(UpdateProgress{
		Status:  "downloading",
		Percent: 0,
		Message: "正在从 R2 加速节点下载新版程序...",
	})

	err := installer.DownloadFileWithFallback(ctx, info.DownloadURL, info.FallbackURL, dstPath, func(dp installer.DownloadProgress) {
		msg := "正在下载新版本..."
		if strings.Contains(dp.Message, "切换服务器") {
			msg = "R2 连接受阻，已自动切换服务器下载新版本..."
		}
		emit(UpdateProgress{
			Status:       "downloading",
			Percent:      dp.Percent,
			DownloadedMB: dp.DownloadedMB,
			TotalMB:      dp.TotalMB,
			SpeedMB:      dp.SpeedMB,
			Message:      msg,
		})
	})
	if err != nil {
		emit(UpdateProgress{Status: "error", Message: err.Error()})
		return "", err
	}

	emit(UpdateProgress{
		Status:  "verifying",
		Percent: 100,
		Message: "下载完成，正在校验文件完整性...",
	})
	if info.SHA256 != "" {
		got, err := sha256File(dstPath)
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(got, info.SHA256) {
			_ = os.Remove(dstPath)
			return "", errors.New("更新包完整性校验未通过（SHA-256 不一致），已取消更新以保证安全")
		}
	}
	return dstPath, nil
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// extractExeFromZip 从 CodexLauncher-windows-x64.zip 中仅提取 .exe 主程序，绝不触碰用户的 site.json。
func extractExeFromZip(zipPath, dstExePath string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("打开更新压缩包失败: %w", err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(f.Name), ".exe") {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			out, err := os.Create(dstExePath)
			if err != nil {
				return err
			}
			if _, err := io.Copy(out, rc); err != nil {
				_ = out.Close()
				_ = os.Remove(dstExePath)
				return err
			}
			return out.Close()
		}
	}
	return errors.New("更新压缩包中未找到可执行的 .exe 主程序")
}

func verifyPEExecutable(path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if fi.Size() < 3*1024*1024 {
		return errors.New("新版本程序体积异常，已中止替换")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	var hdr [2]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return err
	}
	if hdr[0] != 'M' || hdr[1] != 'Z' {
		return errors.New("新版本文件头校验失败，不是合法的 Windows 程序")
	}
	return nil
}
