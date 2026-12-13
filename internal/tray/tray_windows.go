//go:build windows

package tray

import (
	_ "embed"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

//go:embed icon.ico
var embeddedIconICO []byte

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW     = user32.NewProc("RegisterClassExW")
	procCreateWindowExW      = user32.NewProc("CreateWindowExW")
	procDefWindowProcW       = user32.NewProc("DefWindowProcW")
	procDestroyWindow        = user32.NewProc("DestroyWindow")
	procGetMessageW          = user32.NewProc("GetMessageW")
	procTranslateMessage     = user32.NewProc("TranslateMessage")
	procDispatchMessageW     = user32.NewProc("DispatchMessageW")
	procPostMessageW         = user32.NewProc("PostMessageW")
	procPostQuitMessage      = user32.NewProc("PostQuitMessage")
	procRegisterWindowMsgW   = user32.NewProc("RegisterWindowMessageW")
	procCreatePopupMenu      = user32.NewProc("CreatePopupMenu")
	procAppendMenuW          = user32.NewProc("AppendMenuW")
	procTrackPopupMenu       = user32.NewProc("TrackPopupMenu")
	procDestroyMenu          = user32.NewProc("DestroyMenu")
	procGetCursorPos         = user32.NewProc("GetCursorPos")
	procSetForegroundWindow  = user32.NewProc("SetForegroundWindow")
	procLoadImageW           = user32.NewProc("LoadImageW")
	procLoadIconW            = user32.NewProc("LoadIconW")
	procDestroyIcon          = user32.NewProc("DestroyIcon")
	procShellNotifyIconW     = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW     = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmNull           = 0x0000
	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmApp            = 0x8000
	wmTrayCallback   = wmApp + 1
	wmShowBalloon    = wmApp + 2
	wmLButtonUp      = 0x0202
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205
	wmContextMenu    = 0x007B

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo = 0x00000001

	mfString    = 0x00000000
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmNonotify    = 0x0080
	tpmReturnCmd   = 0x0100

	imageIcon       = 1
	lrLoadFromFile  = 0x0010
	lrDefaultSize   = 0x0040
	idiApplication  = 32512

	cmdShowWindow   = 1001
	cmdLaunchCodex  = 1002
	cmdRestartCodex = 1003
	cmdQuitApp      = 1099
)

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type point struct {
	X int32
	Y int32
}

type msg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

// notifyIconDataW 严格对应 Windows x64 NOTIFYICONDATAW (976 字节)。
type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         guid
	hBalloonIcon     uintptr
}

type winTray struct {
	mu              sync.Mutex
	hwnd            uintptr
	hIcon           uintptr
	ownIcon         bool
	nid             notifyIconDataW
	cb              Callbacks
	taskbarCreated  uint32
	ready           chan struct{}
	done            chan struct{}
	stopped         bool
	pendingTitle    string
	pendingMessage  string
}

var (
	activeMu   sync.RWMutex
	activeTray *winTray
)

// Start 在独立锁定 OS 线程中创建右下角系统托盘图标并监听点击与右键菜单。
func Start(cb Callbacks) Controller {
	if cb.Tooltip == "" {
		cb.Tooltip = "6606.ai Codex 管家"
	}
	t := &winTray{
		cb:    cb,
		ready: make(chan struct{}),
		done:  make(chan struct{}),
	}
	go t.run()
	<-t.ready
	return t
}

func (t *winTray) Supported() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.hwnd != 0
}

func (t *winTray) ShowBalloon(title, message string) {
	t.mu.Lock()
	if t.stopped || t.hwnd == 0 {
		t.mu.Unlock()
		return
	}
	t.pendingTitle = title
	t.pendingMessage = message
	hwnd := t.hwnd
	t.mu.Unlock()
	_, _, _ = procPostMessageW.Call(hwnd, wmShowBalloon, 0, 0)
}

func (t *winTray) Stop() {
	t.mu.Lock()
	if t.stopped {
		t.mu.Unlock()
		return
	}
	t.stopped = true
	hwnd := t.hwnd
	t.mu.Unlock()
	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
		<-t.done
	}
}

func (t *winTray) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(t.done)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("Codex6606TrayWindowClass")
	tbMsgName, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	tbMsg, _, _ := procRegisterWindowMsgW.Call(uintptr(unsafe.Pointer(tbMsgName)))
	t.taskbarCreated = uint32(tbMsg)

	activeMu.Lock()
	activeTray = t
	activeMu.Unlock()

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(trayWndProc),
		hInstance:     hInst,
		lpszClassName: className,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	titlePtr, _ := syscall.UTF16PtrFromString(t.cb.Tooltip)
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(titlePtr)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		close(t.ready)
		return
	}

	hIcon, own := loadTrayIcon(hInst)

	t.mu.Lock()
	t.hwnd = hwnd
	t.hIcon = hIcon
	t.ownIcon = own
	t.nid = notifyIconDataW{
		cbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		hWnd:             hwnd,
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayCallback,
		hIcon:            hIcon,
	}
	copyUTF16(t.nid.szTip[:], t.cb.Tooltip)
	nidCopy := t.nid
	t.mu.Unlock()

	_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nidCopy)))
	close(t.ready)

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	t.mu.Lock()
	if t.ownIcon && t.hIcon != 0 {
		_, _, _ = procDestroyIcon.Call(t.hIcon)
		t.hIcon = 0
	}
	t.hwnd = 0
	t.mu.Unlock()

	activeMu.Lock()
	if activeTray == t {
		activeTray = nil
	}
	activeMu.Unlock()
}

func trayWndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	activeMu.RLock()
	t := activeTray
	activeMu.RUnlock()

	if t != nil && t.taskbarCreated != 0 && message == t.taskbarCreated {
		t.mu.Lock()
		nidCopy := t.nid
		t.mu.Unlock()
		_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nidCopy)))
		return 0
	}

	switch message {
	case wmTrayCallback:
		if t == nil {
			return 0
		}
		ev := uint32(lParam & 0xFFFF)
		switch ev {
		case wmLButtonUp, wmLButtonDblClk:
			if t.cb.OnShow != nil {
				go t.cb.OnShow()
			}
		case wmRButtonUp, wmContextMenu:
			t.showContextMenu(hwnd)
		}
		return 0

	case wmShowBalloon:
		if t == nil {
			return 0
		}
		t.mu.Lock()
		nidCopy := t.nid
		nidCopy.uFlags = nifInfo
		nidCopy.dwInfoFlags = niifInfo
		copyUTF16(nidCopy.szInfoTitle[:], t.pendingTitle)
		copyUTF16(nidCopy.szInfo[:], t.pendingMessage)
		t.mu.Unlock()
		_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nidCopy)))
		return 0

	case wmClose:
		if t != nil {
			t.mu.Lock()
			nidCopy := t.nid
			t.mu.Unlock()
			_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nidCopy)))
		}
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0

	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(message), wParam, lParam)
	return ret
}

func (t *winTray) showContextMenu(hwnd uintptr) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	appendMenuItem(hMenu, cmdShowWindow, "显示主界面")
	appendMenuItem(hMenu, cmdLaunchCodex, "启动 Codex")
	appendMenuItem(hMenu, cmdRestartCodex, "重启 Codex")
	_, _, _ = procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	appendMenuItem(hMenu, cmdQuitApp, "退出程序")

	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(hwnd)

	cmd, _, _ := procTrackPopupMenu.Call(
		hMenu,
		tpmRightButton|tpmReturnCmd|tpmNonotify,
		uintptr(pt.X),
		uintptr(pt.Y),
		0,
		hwnd,
		0,
	)
	_, _, _ = procPostMessageW.Call(hwnd, wmNull, 0, 0)

	switch uint32(cmd) {
	case cmdShowWindow:
		if t.cb.OnShow != nil {
			go t.cb.OnShow()
		}
	case cmdLaunchCodex:
		if t.cb.OnLaunchCodex != nil {
			go t.cb.OnLaunchCodex()
		}
	case cmdRestartCodex:
		if t.cb.OnRestartCodex != nil {
			go t.cb.OnRestartCodex()
		}
	case cmdQuitApp:
		if t.cb.OnQuit != nil {
			go t.cb.OnQuit()
		}
	}
}

func appendMenuItem(hMenu uintptr, id uint32, label string) {
	ptr, _ := syscall.UTF16PtrFromString(label)
	_, _, _ = procAppendMenuW.Call(hMenu, mfString, uintptr(id), uintptr(unsafe.Pointer(ptr)))
}

func loadTrayIcon(hInst uintptr) (uintptr, bool) {
	if len(embeddedIconICO) > 0 {
		iconPath := filepath.Join(os.TempDir(), "6606codex-tray-icon.ico")
		if err := os.WriteFile(iconPath, embeddedIconICO, 0o600); err == nil {
			ptr, _ := syscall.UTF16PtrFromString(iconPath)
			hIcon, _, _ := procLoadImageW.Call(
				0,
				uintptr(unsafe.Pointer(ptr)),
				imageIcon,
				32,
				32,
				lrLoadFromFile|lrDefaultSize,
			)
			if hIcon != 0 {
				return hIcon, true
			}
		}
	}
	// 兜底尝试从 Wails 打包的 exe 资源（ID=3）或系统默认图标读取
	if hIcon, _, _ := procLoadIconW.Call(hInst, 3); hIcon != 0 {
		return hIcon, false
	}
	hIcon, _, _ := procLoadIconW.Call(0, idiApplication)
	return hIcon, false
}

func copyUTF16(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		dst[0] = 0
		return
	}
	n := len(u16)
	if n > len(dst) {
		n = len(dst)
		u16[n-1] = 0
	}
	copy(dst, u16[:n])
}
