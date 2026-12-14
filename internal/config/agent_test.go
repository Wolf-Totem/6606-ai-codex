package config

import (
	"strings"
	"testing"
)

func TestNormalizeAgentDomainAndBuildProfile(t *testing.T) {
	if _, _, err := NormalizeAgentDomain("https://your-agent-domain.com"); err == nil {
		t.Fatalf("expected legacy placeholder domain to be rejected")
	}
	if _, _, err := NormalizeAgentDomain("https://your-site-domain.com"); err == nil {
		t.Fatalf("expected placeholder domain to be rejected")
	}

	siteURL, host, err := NormalizeAgentDomain("ai.partner-demo.com/")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if siteURL != "https://ai.partner-demo.com" || host != "ai.partner-demo.com" {
		t.Fatalf("got siteURL=%q host=%q", siteURL, host)
	}

	prof, err := BuildAgentProfile("ai.partner-demo.com", "site.json", "")
	if err != nil {
		t.Fatalf("BuildAgentProfile failed: %v", err)
	}
	if prof.Edition != EditionAgent || !prof.AgentConfigured {
		t.Fatalf("unexpected profile edition/configured: %+v", prof)
	}
	if strings.Contains(strings.ToLower(prof.ProviderID), "6606") || strings.Contains(strings.ToLower(prof.StateSubDir), "6606") {
		t.Fatalf("agent profile must stay white-label without 6606: %+v", prof)
	}
	if prof.ProviderID != "agent_ai_partner_demo_com" {
		t.Fatalf("unexpected provider id: %s", prof.ProviderID)
	}
}

func TestMacOSAgentConfigSearchDirsPriority(t *testing.T) {
	dirs := agentConfigSearchDirs(
		"darwin",
		"/Applications/CodexLauncher.app/Contents/MacOS/CodexLauncher",
		"/Users/alice",
		"/tmp",
	)
	if len(dirs) < 4 {
		t.Fatalf("expected at least 4 macOS search dirs, got: %v", dirs)
	}
	// 1) 同级目录（优先外部修改与写入）
	if !strings.HasSuffix(strings.ReplaceAll(dirs[0], "\\", "/"), "/Applications") {
		t.Fatalf("expected app parent first, got: %v", dirs)
	}
	// 2) .app 包内 Contents/Resources（拖进应用程序或 App Translocation 也不丢配置）
	if !strings.HasSuffix(strings.ReplaceAll(dirs[1], "\\", "/"), "/Applications/CodexLauncher.app/Contents/Resources") {
		t.Fatalf("expected Contents/Resources second, got: %v", dirs)
	}
	// 3) Contents/MacOS 兼容旧版
	if !strings.HasSuffix(strings.ReplaceAll(dirs[2], "\\", "/"), "/Applications/CodexLauncher.app/Contents/MacOS") {
		t.Fatalf("expected Contents/MacOS third, got: %v", dirs)
	}
	// 4) 用户 Application Support 只读降级目录
	if !strings.Contains(strings.ReplaceAll(dirs[3], "\\", "/"), "Library/Application Support/CodexLauncher") {
		t.Fatalf("expected Application Support fourth, got: %v", dirs)
	}
}
