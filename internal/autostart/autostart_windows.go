//go:build windows

package autostart

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const runRegPath = `Software\Microsoft\Windows\CurrentVersion\Run`

func IsEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runRegPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(appEntryID())
	return err == nil && strings.TrimSpace(val) != ""
}

func SetEnabled(enabled bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runRegPath, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("无法写入开机自启配置: %w", err)
	}
	defer k.Close()

	name := appEntryID()
	if !enabled {
		if err := k.DeleteValue(name); err != nil && err != registry.ErrNotExist {
			return fmt.Errorf("关闭开机自启失败: %w", err)
		}
		return nil
	}
	exe, err := currentExePath()
	if err != nil {
		return err
	}
	cmdLine := fmt.Sprintf(`"%s" --autostart`, exe)
	if err := k.SetStringValue(name, cmdLine); err != nil {
		return fmt.Errorf("设置开机自启失败: %w", err)
	}
	return nil
}
