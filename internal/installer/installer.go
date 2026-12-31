package installer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/6606ai/6606codex/internal/config"
)

type CodexStatus struct {
	Installed          bool                 `json:"installed"`
	Version            string               `json:"version"`
	InstallPath        string               `json:"install_path"`
	CodexCLIPath       string               `json:"codex_cli_path"`
	Running            bool                 `json:"running"`
	OfflinePackagePath string               `json:"offline_package_path"`
	Platform           string               `json:"platform"`
	AllInstallations   []InstalledCodexItem `json:"all_installations"`
	OtherVersionsCount int                  `json:"other_versions_count"`
}

type DownloadProgress struct {
	Status       string  `json:"status"` // downloading / launching / done / error
	Percent      float64 `json:"percent"`
	DownloadedMB float64 `json:"downloaded_mb"`
	TotalMB      float64 `json:"total_mb"`
	SpeedMB      float64 `json:"speed_mb"`
	FilePath     string  `json:"file_path"`
	Message      string  `json:"message"`
}

func SearchDirsForOfflinePackage() []string {
	dirs := make([]string, 0, 5)
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		dirs = append(dirs, exeDir, filepath.Join(exeDir, "offline_packages"), filepath.Dir(exeDir))
	}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, wd, filepath.Join(wd, "offline_packages"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dirs = append(dirs, filepath.Join(home, "Downloads"))
	}
	return dirs
}

// DefaultDownloadURL 根据当前版本和系统返回默认的官方 Codex 离线包主下载地址（默认优先 R2 加速桶）。
func DefaultDownloadURL(customURL string) string {
	if u := strings.TrimSpace(customURL); u != "" {
		return u
	}
	prof := config.GetActiveProfile()
	if prof.AgentOfflineURL != "" {
		return prof.AgentOfflineURL
	}
	if runtime.GOOS == "darwin" {
		if runtime.GOARCH == "amd64" {
			if u := prof.DefaultOfflineURLs["darwin_amd64"]; u != "" {
				return u
			}
			return config.DefaultMacAmd64URL
		}
		if u := prof.DefaultOfflineURLs["darwin_arm64"]; u != "" {
			return u
		}
		return config.DefaultMacArm64URL
	}
	if u := prof.DefaultOfflineURLs["windows"]; u != "" {
		return u
	}
	return config.DefaultWinCodexURL
}

// FallbackDownloadURL 返回 R2 下载失败或超时时的服务器兜底下载地址（绝不走 GitHub）。
func FallbackDownloadURL() string {
	dir := ServerCodexDirURL()
	if runtime.GOOS == "darwin" {
		if runtime.GOARCH == "amd64" {
			return dir + "/Codex-amd64.dmg"
		}
		return dir + "/Codex-arm64.dmg"
	}
	return dir + "/ChatGPT-x64.msix"
}

// DownloadFileWithFallback 优先从 R2 加速地址下载，如果连不上、返回错误或卡顿超时，自动无缝切到服务器兜底地址继续下载。
func DownloadFileWithFallback(ctx context.Context, primaryURL, fallbackURL, dstPath string, onProgress func(DownloadProgress)) error {
	primaryURL = strings.TrimSpace(primaryURL)
	fallbackURL = strings.TrimSpace(fallbackURL)

	err1 := DownloadFileWithProgress(ctx, primaryURL, dstPath, onProgress)
	if err1 == nil {
		return nil
	}
	if fallbackURL == "" || strings.EqualFold(primaryURL, fallbackURL) {
		return err1
	}

	if onProgress != nil {
		onProgress(DownloadProgress{
			Status:   "downloading",
			Percent:  1,
			FilePath: dstPath,
			Message:  "R2 节点连接受阻，已自动切换服务器下载 Codex 中.....",
		})
	}
	err2 := DownloadFileWithProgress(ctx, fallbackURL, dstPath, onProgress)
	if err2 == nil {
		return nil
	}
	return fmt.Errorf("R2 节点下载失败（%v），自动切换服务器兜底后也失败（%v）", err1, err2)
}

// TargetOfflineSavePath 优先将离线包下载到当前软件所在目录；若当前目录无写权限则回退到工作目录或下载目录。
func TargetOfflineSavePath() string {
	filename := "ChatGPT-x64.msix"
	if runtime.GOOS == "darwin" {
		if runtime.GOARCH == "amd64" {
			filename = "Codex-amd64.dmg"
		} else {
			filename = "Codex-arm64.dmg"
		}
	}

	tryDirs := make([]string, 0, 3)
	if runtime.GOOS == "darwin" {
		// macOS 从 .app/Contents/MacOS 启动时优先保存到 ~/Downloads，避免把 600MB 镜像塞进 .app 包内部
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			tryDirs = append(tryDirs, filepath.Join(home, "Downloads"))
		}
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		if !(runtime.GOOS == "darwin" && strings.Contains(filepath.ToSlash(exeDir), ".app/Contents/MacOS")) {
			tryDirs = append(tryDirs, exeDir)
		}
	}
	if wd, err := os.Getwd(); err == nil {
		tryDirs = append(tryDirs, wd)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		tryDirs = append(tryDirs, filepath.Join(home, "Downloads"))
	}

	for _, dir := range tryDirs {
		if dir == "" {
			continue
		}
		probe := filepath.Join(dir, ".6606-write-probe")
		if f, err := os.Create(probe); err == nil {
			_ = f.Close()
			_ = os.Remove(probe)
			return filepath.Join(dir, filename)
		}
	}
	return filepath.Join(os.TempDir(), filename)
}

func DownloadFile(ctx context.Context, rawURL, dstPath string) error {
	return DownloadFileWithProgress(ctx, rawURL, dstPath, nil)
}

func DownloadFileWithProgress(ctx context.Context, rawURL, dstPath string, onProgress func(DownloadProgress)) error {
	if !strings.HasPrefix(rawURL, "https://") {
		return fmt.Errorf("出于安全限制，仅允许通过 HTTPS 下载官方离线包")
	}
	reqCtx, cancelReq := context.WithCancel(ctx)
	defer cancelReq()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "6606Codex/1.0")
	transport := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	}
	hc := &http.Client{Transport: transport, Timeout: 60 * time.Minute}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("连接下载节点失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载地址暂不可用（HTTP %d）", resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}

	tmp := dstPath + ".downloading"
	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("无法在当前目录写入安装包: %w", err)
	}

	// 下载卡顿看门狗：如果连续 25 秒无任何新数据流，主动断开以便自动切到服务器兜底下载
	progressPing := make(chan struct{}, 1)
	stallDone := make(chan struct{})
	stalled := false
	go func() {
		timer := time.NewTimer(25 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-stallDone:
				return
			case <-progressPing:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(25 * time.Second)
			case <-timer.C:
				stalled = true
				cancelReq()
				return
			}
		}
	}()
	defer close(stallDone)

	total := resp.ContentLength
	var downloaded int64
	buf := make([]byte, 256*1024)
	started := time.Now()
	lastEmit := time.Time{}

	emit := func(force bool) {
		if onProgress == nil {
			return
		}
		now := time.Now()
		if !force && now.Sub(lastEmit) < 200*time.Millisecond {
			return
		}
		lastEmit = now
		elapsed := now.Sub(started).Seconds()
		speedMB := 0.0
		if elapsed > 0.1 {
			speedMB = (float64(downloaded) / (1024 * 1024)) / elapsed
		}
		pct := 0.0
		if total > 0 {
			pct = float64(downloaded) * 100.0 / float64(total)
			if pct > 100 {
				pct = 100
			}
		}
		onProgress(DownloadProgress{
			Status:       "downloading",
			Percent:      pct,
			DownloadedMB: float64(downloaded) / (1024 * 1024),
			TotalMB:      float64(total) / (1024 * 1024),
			SpeedMB:      speedMB,
			FilePath:     dstPath,
			Message:      "下载 Codex 中.....",
		})
	}

	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			select {
			case progressPing <- struct{}{}:
			default:
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				_ = os.Remove(tmp)
				return fmt.Errorf("写入下载文件失败: %w", werr)
			}
			downloaded += int64(n)
			emit(false)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = f.Close()
			_ = os.Remove(tmp)
			if stalled {
				return errors.New("下载长时间无响应（超时断开）")
			}
			return fmt.Errorf("下载中断: %w", rerr)
		}
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if downloaded < 1024*1024 {
		_ = os.Remove(tmp)
		return errors.New("下载到的文件体积异常（不足 1MB），可能服务器地址尚未配置有效安装包")
	}
	emit(true)

	if err := os.Rename(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("保存安装包到当前目录失败: %w", err)
	}
	return nil
}
