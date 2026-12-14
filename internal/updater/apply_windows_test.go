//go:build windows

package updater

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSwapRunningExeAtomicallyWithParenthesesAndChinesePath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "微信文件 2026-12 [测试]")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	targetExe := filepath.Join(root, "CodexLauncher(4).exe")
	stagedDownload := filepath.Join(t.TempDir(), "downloaded-new.exe")
	marker := filepath.Join(root, "relaunch-ok.txt")

	// 编译一个真实极简 Windows PE exe 作为「新版本主程序」，启动后在同目录写入 relaunch-ok.txt
	srcDir := t.TempDir()
	mainSrc := `package main
import (
	"os"
	"path/filepath"
)
func main() {
	exe, _ := os.Executable()
	_ = os.WriteFile(filepath.Join(filepath.Dir(exe), "relaunch-ok.txt"), []byte("LAUNCHED_OK"), 0o644)
}
`
	if err := os.WriteFile(filepath.Join(srcDir, "main.go"), []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	buildCmd := exec.Command("go", "build", "-o", stagedDownload, filepath.Join(srcDir, "main.go"))
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("compile dummy new exe failed: %v\n%s", err, string(out))
	}

	// 写入旧版占位文件
	if err := os.WriteFile(targetExe, []byte("MZ-OLD-BINARY-CONTENT"), 0o755); err != nil {
		t.Fatal(err)
	}

	oldBak, err := swapRunningExeAtomically(targetExe, stagedDownload)
	if err != nil {
		t.Fatalf("swapRunningExeAtomically failed: %v", err)
	}
	// 1. 原文件名必须已经是合法的新版 PE 二进制（MZ 魔数头）
	gotHead, err := os.ReadFile(targetExe)
	if err != nil || len(gotHead) < 2 || gotHead[0] != 'M' || gotHead[1] != 'Z' {
		t.Fatalf("expected swapped target exe to be valid PE, len=%d err=%v", len(gotHead), err)
	}
	// 2. 严禁残留 .new 文件
	if _, err := os.Stat(targetExe + ".new"); !os.IsNotExist(err) {
		t.Fatalf("expected .new file to be gone, stat err=%v", err)
	}
	// 3. .old 备份里保留着旧版内容
	gotBak, err := os.ReadFile(oldBak)
	if err != nil || string(gotBak) != "MZ-OLD-BINARY-CONTENT" {
		t.Fatalf("expected old backup to hold old binary, got %q err=%v", string(gotBak), err)
	}

	// 4. 实测 PowerShell 重启与清理脚本（带括号、方括号、空格与中文路径，真实拉起替换后的 CodexLauncher(4).exe）
	psPath := filepath.Join(t.TempDir(), "test-relaunch.ps1")
	script := buildRelaunchPSScript(999999, targetExe, oldBak)
	bom := []byte{0xEF, 0xBB, 0xBF}
	if err := os.WriteFile(psPath, append(bom, []byte(script)...), 0o600); err != nil {
		t.Fatal(err)
	}

	psExe := filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`)
	cmd := exec.Command(psExe, "-NoLogo", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", psPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("relaunch powershell script failed: %v\noutput: %s", err, string(out))
	}

	// 验证 .old 已被彻底删除
	if _, err := os.Stat(oldBak); !os.IsNotExist(err) {
		t.Fatalf("expected old backup %s to be deleted by script", oldBak)
	}
	// 验证带括号和中文路径的新版主程序 CodexLauncher(4).exe 已被真实拉起运行
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if b, rerr := os.ReadFile(marker); rerr == nil && strings.Contains(string(b), "LAUNCHED_OK") {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
	t.Fatalf("expected relaunched CodexLauncher(4).exe in %s to write marker %s", root, marker)
}
