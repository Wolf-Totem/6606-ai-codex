package installer

import (
	"os"
	"path/filepath"
	"testing"
)

func createFakeMacApp(t *testing.T, root, appFilename, plistContent string, cliRelPath string) string {
	t.Helper()
	appDir := filepath.Join(root, appFilename)
	contentsDir := filepath.Join(appDir, "Contents")
	if err := os.MkdirAll(contentsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if plistContent != "" {
		if err := os.WriteFile(filepath.Join(contentsDir, "Info.plist"), []byte(plistContent), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if cliRelPath != "" {
		cliPath := filepath.Join(appDir, cliRelPath)
		if err := os.MkdirAll(filepath.Dir(cliPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(cliPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return appDir
}

func TestInspectMacAppBundleRecognizesRenamedChatGPTCodexAndIgnoresConsumerChatGPT(t *testing.T) {
	tmp := t.TempDir()

	// 1. New official OpenAI Codex macOS bundle (renamed ChatGPT.app, Bundle ID = com.openai.codex, CLI under codex-cli/bin/codex)
	newOfficialPlist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleURLTypes</key>
  <array>
    <dict>
      <key>CFBundleIdentifier</key>
      <string>nested.should.not.override</string>
    </dict>
  </array>
  <key>CFBundleIdentifier</key>
  <string>com.openai.codex</string>
  <key>CFBundleName</key>
  <string>ChatGPT</string>
  <key>CFBundleExecutable</key>
  <string>ChatGPT</string>
  <key>CFBundleShortVersionString</key>
  <string>26.1218.51550</string>
</dict>
</plist>`
	newApp := createFakeMacApp(t, tmp, "ChatGPT.app", newOfficialPlist, filepath.Join("Contents", "Resources", "codex-cli", "bin", "codex"))
	info, ok := inspectMacAppBundle(newApp, nil)
	if !ok || !info.IsOfficial || !info.IsCodexRelated {
		t.Fatalf("expected renamed official ChatGPT.app (com.openai.codex) to be detected as official, got ok=%v info=%+v", ok, info)
	}
	if info.Version != "26.1218.51550" || info.Executable != "ChatGPT" || info.BundleID != "com.openai.codex" {
		t.Fatalf("unexpected parsed metadata: %+v", info)
	}
	if info.CLIPath == "" {
		t.Fatalf("expected bundled codex CLI path to be detected inside ChatGPT.app")
	}
	if formatMacCodexDisplayName(info) != "ChatGPT (Codex 官方版)" {
		t.Fatalf("unexpected display name: %q", formatMacCodexDisplayName(info))
	}

	// 2. Legacy official Codex.app
	legacyPlist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>com.openai.codex</string>
  <key>CFBundleExecutable</key><string>Codex</string>
  <key>CFBundleShortVersionString</key><string>26.1215.100</string>
</dict></plist>`
	legacyApp := createFakeMacApp(t, tmp, "Codex.app", legacyPlist, filepath.Join("Contents", "Resources", "codex"))
	legacyInfo, ok := inspectMacAppBundle(legacyApp, nil)
	if !ok || !legacyInfo.IsOfficial || legacyInfo.CLIPath == "" || legacyInfo.Version != "26.1215.100" {
		t.Fatalf("expected legacy Codex.app to remain detected, got ok=%v info=%+v", ok, legacyInfo)
	}

	// 3. Consumer ChatGPT desktop app (com.openai.chat) MUST be completely ignored
	consumerChatPlist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>com.openai.chat</string>
  <key>CFBundleName</key><string>ChatGPT</string>
  <key>CFBundleShortVersionString</key><string>1.2026.100</string>
</dict></plist>`
	consumerDir := filepath.Join(tmp, "consumer")
	consumerApp := createFakeMacApp(t, consumerDir, "ChatGPT.app", consumerChatPlist, "")
	if got, ok := inspectMacAppBundle(consumerApp, nil); ok {
		t.Fatalf("consumer ChatGPT.app (com.openai.chat) must NOT be detected as Codex, got %+v", got)
	}

	// 4. Third-party mod Codex app must be flagged as non-official Codex
	modPlist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>CFBundleIdentifier</key><string>com.example.codex-mod</string>
  <key>CFBundleShortVersionString</key><string>1.0.0</string>
</dict></plist>`
	modApp := createFakeMacApp(t, tmp, "CodexMod.app", modPlist, "")
	modInfo, ok := inspectMacAppBundle(modApp, nil)
	if !ok || modInfo.IsOfficial || !modInfo.IsCodexRelated {
		t.Fatalf("expected third-party CodexMod.app to be detected as non-official, got ok=%v info=%+v", ok, modInfo)
	}

	// 5. Binary plist fallback reader works when raw Info.plist starts with bplist00
	binDir := filepath.Join(tmp, "binplist")
	binApp := createFakeMacApp(t, binDir, "ChatGPT.app", "bplist00binarydata", filepath.Join("Contents", "Resources", "codex-cli", "CodexCLI.app", "Contents", "MacOS", "codex"))
	binInfo, ok := inspectMacAppBundle(binApp, func(string) []byte { return []byte(newOfficialPlist) })
	if !ok || !binInfo.IsOfficial || binInfo.Version != "26.1218.51550" || binInfo.CLIPath == "" {
		t.Fatalf("expected binary plist fallback to detect official ChatGPT.app, got ok=%v info=%+v", ok, binInfo)
	}

	// 6. Our own apps must always be excluded
	selfApp := createFakeMacApp(t, tmp, "6606Codex.app", legacyPlist, "")
	if got, ok := inspectMacAppBundle(selfApp, nil); ok {
		t.Fatalf("6606Codex.app must be excluded, got %+v", got)
	}
}

func TestIsExcludedMacAppPath(t *testing.T) {
	if !isExcludedMacAppPath("/Volumes/ChatGPT Installer/ChatGPT.app") {
		t.Fatal("mounted /Volumes/ DMG installer must be excluded")
	}
	if !isExcludedMacAppPath("/Users/alice/.Trash/ChatGPT.app") {
		t.Fatal("Trash app must be excluded")
	}
	if !isExcludedMacAppPath("/private/var/folders/xx/AppTranslocation/abc/d/ChatGPT.app") {
		t.Fatal("AppTranslocation path must be excluded")
	}
	if isExcludedMacAppPath("/Applications/ChatGPT.app") {
		t.Fatal("/Applications/ChatGPT.app must NOT be excluded")
	}
}

func TestParseDarwinDMGMountPoint(t *testing.T) {
	sample := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>system-entities</key>
	<array>
		<dict>
			<key>content-hint</key>
			<string>GUID_partition_scheme</string>
			<key>dev-entry</key>
			<string>/dev/disk4</string>
		</dict>
		<dict>
			<key>content-hint</key>
			<string>Apple_HFS</string>
			<key>dev-entry</key>
			<string>/dev/disk4s1</string>
			<key>mount-point</key>
			<string>/Volumes/ChatGPT Installer</string>
		</dict>
	</array>
</dict>
</plist>`)
	if got := parseDarwinDMGMountPoint(sample); got != "/Volumes/ChatGPT Installer" {
		t.Fatalf("expected /Volumes/ChatGPT Installer, got %q", got)
	}
	if got := parseDarwinDMGMountPoint([]byte("<plist></plist>")); got != "" {
		t.Fatalf("expected empty mount point, got %q", got)
	}
}
