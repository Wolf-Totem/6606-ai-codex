package installer

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/6606ai/6606codex/internal/config"
)

type CodexStatus struct {
	Installed          bool   `json:"installed"`
	Version            string `json:"version"`
	InstallPath        string `json:"install_path"`
	CodexCLIPath       string `json:"codex_cli_path"`
	Running            bool   `json:"running"`
	OfflinePackagePath string `json:"offline_package_path"`
	Platform           string `json:"platform"`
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

// DefaultDownloadURL 根据当前版本（主站版 / 代理商版）和系统返回默认的官方 Codex 离线包地址。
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
	if exe, err := os.Executable(); err == nil {
		tryDirs = append(tryDirs, filepath.Dir(exe))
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
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "6606Codex/1.0")
	hc := &http.Client{Timeout: 60 * time.Minute}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("连接服务器下载 Codex 离线包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("服务器暂未返回 Codex 离线包（HTTP %d），请确认服务器安装包已上传或稍后重试", resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}

	tmp := dstPath + ".downloading"
	f, err := os.Create(tmp)
	if err != nil {
		return fmt.Errorf("无法在当前目录写入安装包: %w", err)
	}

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
