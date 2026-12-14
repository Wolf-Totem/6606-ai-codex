package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/6606ai/6606codex/internal/config"
)

func TestNewAppAgentLoadsSiteJSONSynchronouslyBeforeNetworkDiscovery(t *testing.T) {
	tmp := t.TempDir()
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
		config.SetActiveProfile(config.MainProfile())
	})
	if err := os.Chdir(tmp); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "site.json"), []byte(`{"domain":"https://token.newapi.stream"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	app := NewApp(config.EditionAgent, "1.0.9", false)
	prof := config.GetActiveProfile()
	if !prof.AgentConfigured {
		t.Fatalf("expected AgentConfigured=true synchronously in NewApp, got false (err=%q)", app.agentInitError)
	}
	if prof.SiteURL != "https://token.newapi.stream" {
		t.Fatalf("unexpected SiteURL: %q", prof.SiteURL)
	}
	if app.client == nil || app.client.SiteURL != "https://token.newapi.stream" {
		t.Fatalf("expected app.client bound to https://token.newapi.stream immediately, got %+v", app.client)
	}
}
