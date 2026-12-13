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
