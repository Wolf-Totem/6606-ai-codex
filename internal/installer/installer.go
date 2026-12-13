package installer

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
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

func SearchDirsForOfflinePackage() []string {
	dirs := make([]string, 0, 4)
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		dirs = append(dirs, exeDir, filepath.Join(exeDir, "offline_packages"), filepath.Dir(exeDir))
	}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, wd, filepath.Join(wd, "offline_packages"))
	}
	return dirs
}

func DownloadFile(ctx context.Context, rawURL, dstPath string) error {
	if !strings.HasPrefix(rawURL, "https://") {
		return fmt.Errorf("出于安全限制，仅允许通过 HTTPS 下载官方离线包")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "6606Codex/1.0")
	hc := &http.Client{Timeout: 30 * time.Minute}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("下载离线安装包失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载离线安装包失败（HTTP %d）", resp.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	tmp := dstPath + ".part"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(f, resp.Body)
	closeErr := f.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	return os.Rename(tmp, dstPath)
}
