package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/6606ai/6606codex/internal/api6606"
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

func TestApplyCloudDefaultsToConfigRespectsUserCustomization(t *testing.T) {
	cfg := config.Default()
	cc := &api6606.CloudClientConfig{
		UpdatedAt: "2026-12-20 23:55:00",
		AuthReady: true,
		Defaults: api6606.ClientDefaults{
			ChatGroup:            "0.4X编码",
			ImageGroup:           "图片",
			VideoGroup:           "视频",
			AutoProvisionOnLogin: true,
			DefaultChatModel:     "gpt-5.3-codex",
			DefaultReasoning:     "high",
			ImageAskBeforeGen:    false,
			VideoAskBeforeGen:    true,
			DefaultImageModel:    "gpt-image-2",
			DefaultVideoModel:    "sora-2",
			DefaultImageAspect:   "16:9",
			DefaultImageSize:     "2K",
			DefaultVideoAspect:   "9:16",
			DefaultVideoRes:      "1080p",
			DefaultVideoDuration: 10,
		},
	}

	if !applyCloudDefaultsToConfig(cfg, cc) {
		t.Fatalf("expected cloud defaults to apply to fresh config")
	}
	if cfg.DefaultChatModel != "gpt-5.3-codex" || cfg.DefaultReasoning != "high" {
		t.Fatalf("unexpected basic defaults: model=%q reasoning=%q", cfg.DefaultChatModel, cfg.DefaultReasoning)
	}
	if cfg.Media.ImageMode != config.MediaModeDefault || cfg.Media.VideoMode != config.MediaModeAsk {
		t.Fatalf("unexpected media modes: img=%q vid=%q", cfg.Media.ImageMode, cfg.Media.VideoMode)
	}
	if cfg.Media.DefaultImageSize != "16:9" || cfg.Media.DefaultImageQuality != "2K" || cfg.Media.DefaultVideoSeconds != 10 {
		t.Fatalf("unexpected media params: %+v", cfg.Media)
	}

	// Once user customizes basic/media settings, new cloud updates must NOT overwrite them
	cfg.UserCustomizedBasic = true
	cfg.UserCustomizedMedia = true
	cfg.DefaultReasoning = "low"
	cfg.Media.DefaultVideoSeconds = 6

	cc2 := *cc
	cc2.UpdatedAt = "2026-12-21 00:05:00"
	cc2.Defaults.DefaultReasoning = "xhigh"
	cc2.Defaults.DefaultVideoDuration = 15
	applyCloudDefaultsToConfig(cfg, &cc2)

	if cfg.DefaultReasoning != "low" {
		t.Fatalf("cloud update must not overwrite user customized reasoning, got %q", cfg.DefaultReasoning)
	}
	if cfg.Media.DefaultVideoSeconds != 6 {
		t.Fatalf("cloud update must not overwrite user customized video seconds, got %d", cfg.Media.DefaultVideoSeconds)
	}
}
