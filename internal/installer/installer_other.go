//go:build !windows && !darwin

package installer

import (
	"context"
	"errors"
	"os/exec"
)

func Detect(ctx context.Context) CodexStatus {
	st := CodexStatus{Platform: "other"}
	if p, err := exec.LookPath("codex"); err == nil {
		st.Installed = true
		st.CodexCLIPath = p
	}
	return st
}

func FindOfflinePackage() string { return "" }

func InstallOfflineIfNeeded(ctx context.Context, explicitPath, downloadURL string) (string, error) {
	return "", errors.New("当前系统不支持自动安装桌面离线包")
}

func OpenStoreInstall(ctx context.Context) error   { return nil }
func StopRunningCodex(ctx context.Context) error   { return nil }
func LaunchOfficialCodex(ctx context.Context) error          { return nil }
func LaunchInstallerFile(ctx context.Context, _ string) error { return nil }
func InstallOrUpdateViaWinget(_ context.Context) (string, error) {
	return "", errors.New("当前系统不支持 winget")
}

func ScanAllCodexInstallations(_ context.Context) []InstalledCodexItem { return nil }

func UninstallAllCodex(_ context.Context, deepClean bool) (*UninstallReport, error) {
	rem, warn := CleanUserCodexData(deepClean)
	return &UninstallReport{RemovedItems: rem, Warnings: warn}, nil
}
