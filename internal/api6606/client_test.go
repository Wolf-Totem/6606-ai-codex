package api6606

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/6606ai/6606codex/internal/config"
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

	// 4. Unified gpt分组 (e.g. 0.15X / 0.4X) beats default and specialty groups even without cloud defaults
	unifiedGroups := []GroupItem{
		{Name: "default", Desc: "默认分组", RatioText: "1X", RatioNum: 1, HasNumericRatio: true},
		{Name: "自研文本模型", Desc: "自研", RatioText: "0.4X", RatioNum: 0.4, HasNumericRatio: true},
		{Name: "gpt分组", Desc: "93-97%高缓原生不降智", RatioText: "0.15X", RatioNum: 0.15, HasNumericRatio: true, RecommendedChat: true},
	}
	if g, fromCloud := PickBestGroupForRole(unifiedGroups, "chat", nil); fromCloud || g != "gpt分组" {
		t.Fatalf("expected unified gpt分组 to win chat fallback, got %q (fromCloud=%v)", g, fromCloud)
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

func TestListModelsCachesAndHandles429(t *testing.T) {
	origProf := config.GetActiveProfile()
	t.Cleanup(func() {
		config.SetActiveProfile(origProf)
		ResetModelsCacheForTest()
	})
	ResetModelsCacheForTest()

	var hits int32
	var force429 atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		atomic.AddInt32(&hits, 1)
		if force429.Load() {
			w.Header().Set("Retry-After", "245")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"message":"查询过于频繁，请 245 秒后重试","retry_after_seconds":245}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"gpt-6.3-astra"},{"id":"gpt-5.4"}]}`))
	}))
	defer srv.Close()

	prof := origProf
	prof.Edition = config.EditionAgent
	prof.SiteURL = srv.URL
	prof.Routes = []config.APIRouteOption{{ID: "test", Name: "test", URL: srv.URL}}
	config.SetActiveProfile(prof)

	// 1. 首次拉取命中真实接口；第二次连续拉取必须命中 5 分钟缓存，避免触发服务端 429
	m1, fromCache1, _, err := ListModelsWithCacheInfo(context.Background(), srv.URL, "sk-test-cache-key-001")
	if err != nil {
		t.Fatalf("first ListModels failed: %v", err)
	}
	if fromCache1 || len(m1) != 2 {
		t.Fatalf("unexpected first result: models=%v fromCache=%v", m1, fromCache1)
	}
	m2, fromCache2, waitSec2, err := ListModelsWithCacheInfo(context.Background(), srv.URL, "sk-test-cache-key-001")
	if err != nil {
		t.Fatalf("second ListModels failed: %v", err)
	}
	if !fromCache2 || len(m2) != 2 || waitSec2 <= 0 {
		t.Fatalf("expected cached hit on 2nd call, got models=%v fromCache=%v waitSec=%d", m2, fromCache2, waitSec2)
	}
	if gotHits := atomic.LoadInt32(&hits); gotHits != 1 {
		t.Fatalf("expected exactly 1 upstream hit due to cache, got %d", gotHits)
	}

	// 2. 新密钥若首次直接命中 429，应返回带精准冷却秒数与大白话说明的 *RateLimitError
	force429.Store(true)
	_, _, _, err = ListModelsWithCacheInfo(context.Background(), srv.URL, "sk-test-ratelimit-key-002")
	var rlErr *RateLimitError
	if !errors.As(err, &rlErr) {
		t.Fatalf("expected *RateLimitError, got %T: %v", err, err)
	}
	if rlErr.RetryAfterSec != 245 {
		t.Fatalf("expected RetryAfterSec=245, got %d", rlErr.RetryAfterSec)
	}
	if !strings.Contains(rlErr.Error(), "245 秒") || strings.Contains(rlErr.Error(), "HTTP 429") {
		t.Fatalf("expected friendly Chinese cooldown message, got: %s", rlErr.Error())
	}

	// 3. 冷却期内再次请求不得继续骚扰服务端
	hitsBefore := atomic.LoadInt32(&hits)
	_, _, _, err2 := ListModelsWithCacheInfo(context.Background(), srv.URL, "sk-test-ratelimit-key-002")
	if !errors.As(err2, &rlErr) {
		t.Fatalf("expected cached *RateLimitError during cooldown, got %v", err2)
	}
	if atomic.LoadInt32(&hits) != hitsBefore {
		t.Fatalf("expected 0 extra server hits during cooldown")
	}
}

func TestFormatQuotaAndBuildAccountBalance(t *testing.T) {
	cny := &SiteStatusInfo{
		QuotaPerUnit:     500000,
		QuotaDisplayType: "CNY",
		USDExchangeRate:  1,
	}
	if txt, sym := FormatQuota(5000000, cny); txt != "¥10.00" || sym != "¥" {
		t.Fatalf("CNY format mismatch: got (%q, %q)", txt, sym)
	}
	if txt, _ := FormatQuota(2000, cny); txt != "¥0.0040" {
		t.Fatalf("small CNY format mismatch: got %q", txt)
	}

	usd := &SiteStatusInfo{
		QuotaPerUnit:     500000,
		QuotaDisplayType: "USD",
	}
	if txt, sym := FormatQuota(2500000, usd); txt != "$5.00" || sym != "$" {
		t.Fatalf("USD format mismatch: got (%q, %q)", txt, sym)
	}

	bal := BuildAccountBalance(&UserInfo{
		ID:           42,
		Username:     "tester",
		Quota:        12500000,
		UsedQuota:    500000,
		RequestCount: 18,
		Group:        "default",
	}, cny)
	if bal == nil || bal.BalanceText != "¥25.00" || bal.UsedText != "¥1.00" || bal.RequestCount != 18 {
		t.Fatalf("unexpected AccountBalance: %+v", bal)
	}
}

func TestRegisterEmailCodeAndTopUpFlows(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/verification":
			if r.URL.Query().Get("email") != "newuser@example.com" {
				_, _ = w.Write([]byte(`{"success":false,"message":"邮箱无效"}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":true,"message":""}`))
		case "/api/user/register":
			var req RegisterRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Username != "demo2026" || req.VerificationCode != "123456" {
				_, _ = w.Write([]byte(`{"success":false,"message":"验证码错误"}`))
				return
			}
			_, _ = w.Write([]byte(`{"success":true,"message":""}`))
		case "/api/user/topup/info":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"enable_huifu_topup":true,"huifu_min_topup":1,"enable_redemption":true,"amount_options":[10,50,100],"discount":{"100":0.95},"topup_links":[{"name":"官方发卡","url":"https://card.example.com"}]}}`))
		case "/api/user/huifu/amount":
			_, _ = w.Write([]byte(`{"message":"success","data":"95.00"}`))
		case "/api/user/huifu/pay":
			_, _ = w.Write([]byte(`{"message":"success","data":{"qr_code":"https://qr.alipay.com/bax1234567890","pay_amount":"95.00","trade_no":"HF202612310001","req_date":"20261231"}}`))
		case "/api/user/huifu/query":
			_, _ = w.Write([]byte(`{"message":"success","data":{"trade_no":"HF202612310001","status":"success"}}`))
		case "/api/user/huifu/close":
			_, _ = w.Write([]byte(`{"message":"success","data":{"trade_no":"HF202612310001","status":"closed"}}`))
		case "/api/user/topup":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":5000000}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewClientForSite(srv.URL)
	if err := c.SendRegisterEmailCode(context.Background(), "newuser@example.com"); err != nil {
		t.Fatalf("SendRegisterEmailCode failed: %v", err)
	}
	if err := c.Register(context.Background(), RegisterRequest{
		Username:         "demo2026",
		Password:         "Passw0rd123",
		Email:            "newuser@example.com",
		VerificationCode: "123456",
	}); err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	c.User = &UserInfo{ID: 7, Username: "demo2026"}
	info, err := c.GetTopUpInfo(context.Background())
	if err != nil || !info.EnableHuifuTopup || !info.EnableRedemption || len(info.TopUpLinks) != 1 {
		t.Fatalf("GetTopUpInfo failed: info=%+v err=%v", info, err)
	}
	pay, err := c.PreviewHuifuAmount(context.Background(), 100)
	if err != nil || pay != "95.00" {
		t.Fatalf("PreviewHuifuAmount mismatch: pay=%q err=%v", pay, err)
	}
	order, err := c.CreateHuifuAlipayOrder(context.Background(), 100)
	if err != nil {
		t.Fatalf("CreateHuifuAlipayOrder failed: %v", err)
	}
	if order.TradeNo != "HF202612310001" || !strings.HasPrefix(order.QRDataURL, "data:image/png;base64,") {
		t.Fatalf("expected locally generated PNG QR code, got: %+v", order)
	}
	st, err := c.QueryHuifuOrder(context.Background(), order.TradeNo)
	if err != nil || st.Status != "success" {
		t.Fatalf("QueryHuifuOrder mismatch: st=%+v err=%v", st, err)
	}
	if err := c.CloseHuifuOrder(context.Background(), order.TradeNo); err != nil {
		t.Fatalf("CloseHuifuOrder failed: %v", err)
	}
	added, err := c.RedeemTopUpCode(context.Background(), "REDEEM-KEY-123")
	if err != nil || added != 5000000 {
		t.Fatalf("RedeemTopUpCode mismatch: added=%d err=%v", added, err)
	}
}

func TestGeetestStatusParsingAndQueryForwarding(t *testing.T) {
	seenPaths := map[string]map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		seenPaths[r.URL.Path] = map[string]string{
			"lot_number":     r.URL.Query().Get("lot_number"),
			"captcha_output": r.URL.Query().Get("captcha_output"),
			"pass_token":     r.URL.Query().Get("pass_token"),
			"gen_time":       r.URL.Query().Get("gen_time"),
		}
		switch r.URL.Path {
		case "/api/status":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"system_name":"6606.ai","geetest_check":true,"geetest_captcha_id":"bed1fc7fde07c20fb23f88dbbc7ee6ab","turnstile_check":false}}`))
		case "/api/user/login":
			_, _ = w.Write([]byte(`{"success":true,"message":"","data":{"id":9,"username":"hyc","role":1}}`))
		case "/api/verification":
			_, _ = w.Write([]byte(`{"success":true,"message":""}`))
		case "/api/user/register":
			_, _ = w.Write([]byte(`{"success":true,"message":""}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	st, err := FetchSiteStatus(context.Background(), srv.URL)
	if err != nil || !st.GeetestCheck || st.GeetestCaptchaID != "bed1fc7fde07c20fb23f88dbbc7ee6ab" || st.TurnstileCheck {
		t.Fatalf("FetchSiteStatus geetest fields mismatch: st=%+v err=%v", st, err)
	}

	captcha := &CaptchaPayload{
		LotNumber:     "lot123",
		CaptchaOutput: "out456",
		PassToken:     "tok789",
		GenTime:       "1798706800",
	}
	c := NewClientForSite(srv.URL)
	if _, err := c.LoginWithCaptcha(context.Background(), "hyc", "Passw0rd123", captcha); err != nil {
		t.Fatalf("LoginWithCaptcha failed: %v", err)
	}
	if err := c.SendRegisterEmailCodeWithCaptcha(context.Background(), "hyc@example.com", captcha); err != nil {
		t.Fatalf("SendRegisterEmailCodeWithCaptcha failed: %v", err)
	}
	if err := c.RegisterWithCaptcha(context.Background(), RegisterRequest{
		Username:         "hyc2026",
		Password:         "Passw0rd123",
		Email:            "hyc@example.com",
		VerificationCode: "654321",
	}, captcha); err != nil {
		t.Fatalf("RegisterWithCaptcha failed: %v", err)
	}

	for _, p := range []string{"/api/user/login", "/api/verification", "/api/user/register"} {
		q := seenPaths[p]
		if q["lot_number"] != "lot123" || q["captcha_output"] != "out456" || q["pass_token"] != "tok789" || q["gen_time"] != "1798706800" {
			t.Fatalf("endpoint %s missing forwarded geetest query params: %+v", p, q)
		}
	}
}
