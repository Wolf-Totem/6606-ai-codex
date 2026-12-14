//go:build !windows && !darwin

package updater

import "errors"

func CleanupLeftoverFiles() {}

func ApplyDownloadedUpdate(downloadedPath string) (bool, string, error) {
	return false, "", errors.New("当前系统不支持自动覆盖更新，请手动替换: " + downloadedPath)
}
