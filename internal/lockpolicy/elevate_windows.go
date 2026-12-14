//go:build windows

package lockpolicy

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func isElevated() bool {
	var sid *windows.SID
	err := windows.AllocateAndInitializeSid(
		&windows.SECURITY_NT_AUTHORITY,
		2,
		windows.SECURITY_BUILTIN_DOMAIN_RID,
		windows.DOMAIN_ALIAS_RID_ADMINS,
		0, 0, 0, 0, 0, 0,
		&sid,
	)
	if err != nil {
		return false
	}
	defer windows.FreeSid(sid)
	member, err := windows.Token(0).IsMember(sid)
	return err == nil && member
}

func RunElevatedApply(planPath string) error {
	if isElevated() {
		return ExecuteSystemApplyPlan(planPath)
	}
	return runSelfElevated(fmt.Sprintf(`--apply-system "%s"`, planPath))
}

func RunElevatedUnlock() error {
	if isElevated() {
		return ExecuteSystemUnlock()
	}
	return runSelfElevated("--unlock-system")
}

func RunElevatedForceCleanSystemPolicy() error {
	if isElevated() {
		return ExecuteForceCleanSystemPolicy()
	}
	return runSelfElevated("--force-clean-system")
}

type shellExecuteInfo struct {
	cbSize         uint32
	fMask          uint32
	hwnd           uintptr
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       uintptr
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      uintptr
	dwHotKey       uint32
	hIconOrMonitor uintptr
	hProcess       windows.Handle
}

func runSelfElevated(params string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verbPtr, _ := windows.UTF16PtrFromString("runas")
	filePtr, _ := windows.UTF16PtrFromString(exe)
	paramPtr, _ := windows.UTF16PtrFromString(params)
	dirPtr, _ := windows.UTF16PtrFromString(os.Getenv("SystemRoot"))

	const seeMaskNoCloseProcess = 0x00000040
	sei := shellExecuteInfo{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		fMask:        seeMaskNoCloseProcess,
		lpVerb:       verbPtr,
		lpFile:       filePtr,
		lpParameters: paramPtr,
		lpDirectory:  dirPtr,
		nShow:        windows.SW_HIDE,
	}

	shell32 := windows.NewLazySystemDLL("shell32.dll")
	proc := shell32.NewProc("ShellExecuteExW")
	ret, _, callErr := proc.Call(uintptr(unsafe.Pointer(&sei)))
	if ret == 0 {
		if errors.Is(callErr, syscall.Errno(1223)) {
			return errors.New("你取消了管理员权限确认，未写入系统锁定规则")
		}
		return fmt.Errorf("申请管理员权限失败: %w", callErr)
	}
	if sei.hProcess == 0 {
		return errors.New("未能启动管理员配置进程")
	}
	defer windows.CloseHandle(sei.hProcess)

	_, _ = windows.WaitForSingleObject(sei.hProcess, windows.INFINITE)
	var exitCode uint32
	if err := windows.GetExitCodeProcess(sei.hProcess, &exitCode); err != nil {
		return err
	}
	if exitCode != 0 {
		return fmt.Errorf("系统锁定配置写入失败（退出码 %d），请先彻底退出 Codex 后重试", exitCode)
	}
	return nil
}

// grantCatalogWritePermission 仅授权当前用户对模型目录 JSON 可写，而 requirements.toml 与 cwj-auth 仍由管理员独占保护。
func grantCatalogWritePermission(catalogPath, ownerUser string) error {
	u := strings.TrimSpace(ownerUser)
	if u == "" {
		return nil
	}
	cmd := exec.Command("icacls", catalogPath, "/grant", u+":(M)")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Run()
}
