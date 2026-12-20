package api6606

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchCloudClientConfig(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/codex-client/config":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"updated_at": "2026-12-20 23:45:00",
				"auth_ready": true,
				"auth_path": "/codex-auth",
				"defaults": {
					"chat_group": "Codex编程0.4X",
					"image_group": "图片",
					"video_group": "视频",
					"auto_provision_on_login": true,
					"default_chat_model": "gpt-5.3-codex",
					"default_reasoning": "high",
					"image_ask_before_gen": true,
					"video_ask_before_gen": false,
					"default_image_aspect": "16:9",
					"default_image_size": "2K",
					"default_video_aspect": "9:16",
					"default_video_resolution": "1080p",
					"default_video_duration": 8
				}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cc, err := FetchCloudClientConfig(context.Background(), srv.URL)
	if err != nil {
		t.Fatalf("FetchCloudClientConfig failed: %v", err)
	}
	if !cc.AuthReady || cc.Defaults.ChatGroup != "Codex编程0.4X" || cc.Defaults.ImageGroup != "图片" || cc.Defaults.VideoGroup != "视频" {
		t.Fatalf("unexpected cloud config: %+v", cc)
	}
	if cc.Defaults.DefaultVideoDuration != 8 || cc.Defaults.DefaultImageSize != "2K" {
		t.Fatalf("unexpected media defaults: %+v", cc.Defaults)
	}

	// SPA fallback HTML must be rejected cleanly
	htmlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<!doctype html><html><body>SPA</body></html>`))
	}))
	defer htmlSrv.Close()
	if _, err := FetchCloudClientConfig(context.Background(), htmlSrv.URL); err == nil {
		t.Fatalf("expected error for non-JSON HTML response")
	}
}

func TestPickBestGroupForRoleAvoidsSpecialtyAndPrefersCloud(t *testing.T) {
	groups := []GroupItem{
		{Name: "自研文本模型", Desc: "单模型自研", RatioText: "0.4X", RatioNum: 0.4, HasNumericRatio: true, RecommendedChat: false},
		{Name: "翻译专用", Desc: "文本翻译", RatioText: "0.4X", RatioNum: 0.4, HasNumericRatio: true, RecommendedChat: false},
		{Name: "特惠编程0.4X", Desc: "Codex/GPT 全系列", RatioText: "0.4X", RatioNum: 0.4, HasNumericRatio: true, RecommendedChat: true},
		{Name: "图片", Desc: "画图生图", BillingCurrency: "media"},
		{Name: "视频", Desc: "视频生成", BillingCurrency: "media"},
	}

	// 1. Without cloud defaults: must NOT pick 自研文本模型, should pick 特惠编程0.4X
	chatGrp, fromCloud := PickBestGroupForRole(groups, "chat", nil)
	if fromCloud || chatGrp != "特惠编程0.4X" {
		t.Fatalf("expected fallback chat group 特惠编程0.4X, got %q (fromCloud=%v)", chatGrp, fromCloud)
	}
	imgGrp, _ := PickBestGroupForRole(groups, "image", nil)
	if imgGrp != "图片" {
		t.Fatalf("expected fallback image group 图片, got %q", imgGrp)
	}
	vidGrp, _ := PickBestGroupForRole(groups, "video", nil)
	if vidGrp != "视频" {
		t.Fatalf("expected fallback video group 视频, got %q", vidGrp)
	}

	// 2. With cloud defaults: cloud choice always wins even if different
	defaults := &ClientDefaults{
		ChatGroup:  "翻译专用",
		ImageGroup: "图片",
		VideoGroup: "视频",
	}
	chatGrp2, fromCloud2 := PickBestGroupForRole(groups, "chat", defaults)
	if !fromCloud2 || chatGrp2 != "翻译专用" {
		t.Fatalf("expected cloud default chat group 翻译专用, got %q (fromCloud=%v)", chatGrp2, fromCloud2)
	}

	// 3. When no image/video group exists, return empty string instead of binding a random chat group
	chatOnly := []GroupItem{
		{Name: "default", Desc: "默认分组", RatioText: "1X", RatioNum: 1, HasNumericRatio: true},
	}
	if g, _ := PickBestGroupForRole(chatOnly, "image", nil); g != "" {
		t.Fatalf("expected empty image group when none exists, got %q", g)
	}
	if g, _ := PickBestGroupForRole(chatOnly, "video", nil); g != "" {
		t.Fatalf("expected empty video group when none exists, got %q", g)
	}
}

func TestIsSpecialtyTextGroup(t *testing.T) {
	if !IsSpecialtyTextGroup("自研文本模型", "") {
		t.Fatal("expected 自研文本模型 to be classified as specialty group")
	}
	if !IsSpecialtyTextGroup("embedding", "向量检索") {
		t.Fatal("expected embedding to be classified as specialty group")
	}
	if IsSpecialtyTextGroup("0.4X编程分组", "GPT与Codex代码对话") {
		t.Fatal("did not expect 0.4X编程分组 to be classified as specialty group")
	}
}
