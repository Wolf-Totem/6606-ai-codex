//go:build windows

package tray

import (
	"testing"
	"unsafe"
)

func TestNotifyIconDataStructSizeAndEmbeddedIcon(t *testing.T) {
	if got := unsafe.Sizeof(notifyIconDataW{}); got != 976 {
		t.Fatalf("expected NOTIFYICONDATAW size 976 on amd64, got %d", got)
	}
	if len(embeddedIconICO) < 100 {
		t.Fatalf("expected embedded icon.ico, got %d bytes", len(embeddedIconICO))
	}
	hIcon, own := loadTrayIcon(0)
	if hIcon == 0 {
		t.Fatalf("failed to load tray icon from embedded icon.ico")
	}
	if own {
		_, _, _ = procDestroyIcon.Call(hIcon)
	}
}
