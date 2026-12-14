//go:build darwin

package lockpolicy

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func RunElevatedApply(planPath string) error {
	if os.Geteuid() == 0 {
		return ExecuteSystemApplyPlan(planPath)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	shellCmd := fmt.Sprintf("%s --apply-system %s", shQuote(exe), shQuote(planPath))
	return runAppleScriptAdmin(shellCmd)
}

func RunElevatedUnlock() error {
	if os.Geteuid() == 0 {
		return ExecuteSystemUnlock()
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	shellCmd := fmt.Sprintf("%s --unlock-system", shQuote(exe))
	return runAppleScriptAdmin(shellCmd)
}

func RunElevatedForceCleanSystemPolicy() error {
	if os.Geteuid() == 0 {
		return ExecuteForceCleanSystemPolicy()
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	shellCmd := fmt.Sprintf("%s --force-clean-system", shQuote(exe))
	return runAppleScriptAdmin(shellCmd)
}

func runAppleScriptAdmin(shellCmd string) error {
	escaped := strings.ReplaceAll(shellCmd, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	script := fmt.Sprintf(`do shell script "%s" with administrator privileges`, escaped)
	cmd := exec.Command("/usr/bin/osascript", "-e", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		if strings.Contains(strings.ToLower(msg), "user canceled") || strings.Contains(msg, "-128") {
			return fmt.Errorf("你取消了 macOS 管理员授权，未写入系统锁定规则")
		}
		return fmt.Errorf("macOS 管理员写入失败: %s", msg)
	}
	return nil
}

func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func grantCatalogWritePermission(catalogPath, ownerUser string) error {
	u := strings.TrimSpace(ownerUser)
	if u == "" {
		return nil
	}
	return exec.Command("/usr/sbin/chown", u, catalogPath).Run()
}
