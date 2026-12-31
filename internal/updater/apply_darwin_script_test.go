package updater

import (
	"strings"
	"testing"
)

func TestParseHdiutilMountPoint(t *testing.T) {
	xmlData := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
  <key>system-entities</key>
  <array>
    <dict>
      <key>dev-entry</key><string>/dev/disk5s1</string>
      <key>mount-point</key>
      <string>/Volumes/6606.ai Codex 管家</string>
    </dict>
  </array>
</dict></plist>`)
	if got := parseHdiutilMountPoint(xmlData); got != "/Volumes/6606.ai Codex 管家" {
		t.Fatalf("unexpected mount-point: %q", got)
	}
}

func TestBuildDarwinUpdateScriptChecksErrorsAndFallsBackToFinder(t *testing.T) {
	dmgScript := buildDarwinUpdateScript(
		12345,
		"/Applications/6606Codex.app",
		"/tmp/6606Codex-macos-arm64.dmg",
		"/Users/alice/Downloads/6606Codex-macos-arm64.dmg",
	)
	for _, mustContain := range []string{
		"hdiutil attach \"$PKG\" -nobrowse -noverify -quiet -mountpoint \"$MNT\"",
		"if mv \"$TARGET\" \"$TARGET.old\" && ditto \"$NEWAPP\" \"$TARGET\" && [ -d \"$TARGET/Contents/MacOS\" ]; then",
		"fallback_open_pkg()",
		"hdiutil detach \"$MNT\" -force -quiet",
		"tell application \"Finder\" to activate",
		"open -n \"$TARGET\"",
	} {
		if !strings.Contains(dmgScript, mustContain) {
			t.Fatalf("DMG update script missing %q:\n%s", mustContain, dmgScript)
		}
	}

	zipScript := buildDarwinUpdateScript(
		67890,
		"/Applications/CodexLauncher.app",
		"/tmp/CodexLauncher-macos-arm64.zip",
		"/Users/alice/Downloads/CodexLauncher-macos-arm64.zip",
	)
	for _, mustContain := range []string{
		"unzip -oq \"$PKG\" -d \"$TMPDIR\"",
		"Contents/Resources/site.json",
		"fallback_open_pkg",
		"tell application \"Finder\" to activate",
	} {
		if !strings.Contains(zipScript, mustContain) {
			t.Fatalf("ZIP update script missing %q:\n%s", mustContain, zipScript)
		}
	}
}
