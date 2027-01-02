package api6606

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/6606ai/6606codex/internal/config"
	"github.com/6606ai/6606codex/internal/secret"
)

type UserInfo struct {
	ID               int    `json:"id"`
	Username         string `json:"username"`
	DisplayName      string `json:"display_name"`
	Email            string `json:"email"`
	Role             int    `json:"role"`
	Status           int    `json:"status"`
	Group            string `json:"group"`
	Quota            int64  `json:"quota"`
	UsedQuota        int64  `json:"used_quota"`
	RequestCount     int    `json:"request_count"`
	AffCode          string `json:"aff_code"`
	RechargeDisabled bool   `json:"recharge_disabled"`
	IsAgent          bool   `json:"is_agent"`
	AgentSiteID      int    `json:"agent_site_id"`
}

type SiteStatusInfo struct {
	SystemName                 string                  `json:"system_name"`
	Logo                       string                  `json:"logo"`
	ServerAddress              string                  `json:"server_address"`
	DocsLink                   string                  `json:"docs_link"`
	IsAgentSite                bool                    `json:"is_agent_site"`
	TurnstileCheck             bool                    `json:"turnstile_check"`
	TurnstileSiteKey           string                  `json:"turnstile_site_key"`
	GeetestCheck               bool                    `json:"geetest_check"`
	GeetestCaptchaID           string                  `json:"geetest_captcha_id"`
	RegisterEnabled            bool                    `json:"register_enabled"`
	PasswordRegisterEnabled    bool                    `json:"password_register_enabled"`
	EmailVerification          bool                    `json:"email_verification"`
	InvitationCodeRequired     bool                    `json:"invitation_code_required"`
	QuotaPerUnit               float64                 `json:"quota_per_unit"`
	QuotaDisplayType           string                  `json:"quota_display_type"`
	CustomCurrencySymbol       string                  `json:"custom_currency_symbol"`
	CustomCurrencyExchangeRate float64                 `json:"custom_currency_exchange_rate"`
	USDExchangeRate            float64                 `json:"usd_exchange_rate"`
	UnitPrice                  float64                 `json:"price"`
	Routes                     []config.APIRouteOption `json:"routes"`
}

type LoginResult struct {
	Need2FA   bool     `json:"need_2fa"`
	TempToken string   `json:"temp_token,omitempty"`
	User      UserInfo `json:"user"`
}

type GroupItem struct {
	Name            string  `json:"name"`
	Desc            string  `json:"desc"`
	RatioText       string  `json:"ratio_text"`
	RatioNum        float64 `json:"ratio_num"`
	HasNumericRatio bool    `json:"has_numeric_ratio"`
	BillingCurrency string  `json:"billing_currency"`
	RecommendedChat bool    `json:"recommended_chat"`
}

type TokenRecord struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	Key            string `json:"key"`
	Status         int    `json:"status"`
	Group          string `json:"group"`
	UnlimitedQuota bool   `json:"unlimited_quota"`
	ExpiredTime    int64  `json:"expired_time"`
}

// ClientDefaults 对应站点 /api/codex-client/config 云端下发的默认分组、自动建密开关及默认生图/生视频偏好。
type ClientDefaults struct {
	ChatGroup            string `json:"chat_group"`
	ImageGroup           string `json:"image_group"`
	VideoGroup           string `json:"video_group"`
	AutoProvisionOnLogin bool   `json:"auto_provision_on_login"`
	DefaultChatModel     string `json:"default_chat_model"`
	DefaultReasoning     string `json:"default_reasoning"`
	ImageAskBeforeGen    bool   `json:"image_ask_before_gen"`
	VideoAskBeforeGen    bool   `json:"video_ask_before_gen"`
	DefaultImageModel    string `json:"default_image_model"`
	DefaultVideoModel    string `json:"default_video_model"`
	DefaultImageAspect   string `json:"default_image_aspect"`
	DefaultImageSize     string `json:"default_image_size"`
	DefaultVideoAspect   string `json:"default_video_aspect"`
	DefaultVideoRes      string `json:"default_video_resolution"`
	DefaultVideoDuration int    `json:"default_video_duration"`
}

// CloudClientConfig 是站点 /api/codex-client/config 的完整公开响应。
type CloudClientConfig struct {
	UpdatedAt string         `json:"updated_at"`
	Defaults  ClientDefaults `json:"defaults"`
	AuthReady bool           `json:"auth_ready"`
	AuthPath  string         `json:"auth_path"`
}

type Client struct {
	SiteURL     string
	HTTP        *http.Client
	User        *UserInfo
	AccessToken string
}

func NewClient() *Client {
	return NewClientForSite(config.GetActiveProfile().SiteURL)
}

func NewClientForSite(siteURL string) *Client {
	jar, _ := cookiejar.New(nil)
	s := strings.TrimRight(strings.TrimSpace(siteURL), "/")
	if s == "" {
		s = config.SiteURL
	}
	return &Client{
		SiteURL: s,
		HTTP: &http.Client{
			Jar:     jar,
			Timeout: 25 * time.Second,
		},
	}
}

// FetchSiteStatus 从任意 6606 主站或代理商分站的 /api/status 自动发现品牌名、Logo、文档和 API 线路。
func FetchSiteStatus(ctx context.Context, siteURL string) (*SiteStatusInfo, error) {
	base := strings.TrimRight(strings.TrimSpace(siteURL), "/")
	if base == "" {
		return nil, errors.New("站点域名不能为空")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/status", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "CodexManager/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接站点 %s 获取配置: %w", base, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("站点 %s 返回异常（HTTP %d）", base, resp.StatusCode)
	}
	var parsed struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    struct {
			SystemName                 string  `json:"system_name"`
			Logo                       string  `json:"logo"`
			ServerAddress              string  `json:"server_address"`
			DocsLink                   string  `json:"docs_link"`
			IsAgentSite                bool    `json:"is_agent_site"`
			TurnstileCheck             bool    `json:"turnstile_check"`
			TurnstileSiteKey           string  `json:"turnstile_site_key"`
			GeetestCheck               bool    `json:"geetest_check"`
			GeetestCaptchaID           string  `json:"geetest_captcha_id"`
			RegisterEnabled            bool    `json:"register_enabled"`
			PasswordRegisterEnabled    bool    `json:"password_register_enabled"`
			EmailVerification          bool    `json:"email_verification"`
			InvitationCodeRequired     bool    `json:"invitation_code_required"`
			QuotaPerUnit               float64 `json:"quota_per_unit"`
			QuotaDisplayType           string  `json:"quota_display_type"`
			CustomCurrencySymbol       string  `json:"custom_currency_symbol"`
			CustomCurrencyExchangeRate float64 `json:"custom_currency_exchange_rate"`
			USDExchangeRate            float64 `json:"usd_exchange_rate"`
			UnitPrice                  float64 `json:"price"`
			APIInfo                    []struct {
				ID          int    `json:"id"`
				Route       string `json:"route"`
				URL         string `json:"url"`
				Description string `json:"description"`
			} `json:"api_info"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("解析站点 %s 配置失败", base)
	}
	if !parsed.Success {
		if parsed.Message != "" {
			return nil, errors.New(parsed.Message)
		}
		return nil, fmt.Errorf("站点 %s 暂不可用", base)
	}

	info := &SiteStatusInfo{
		SystemName:                 strings.TrimSpace(parsed.Data.SystemName),
		Logo:                       strings.TrimSpace(parsed.Data.Logo),
		ServerAddress:              strings.TrimRight(strings.TrimSpace(parsed.Data.ServerAddress), "/"),
		DocsLink:                   strings.TrimSpace(parsed.Data.DocsLink),
		IsAgentSite:                parsed.Data.IsAgentSite,
		TurnstileCheck:             parsed.Data.TurnstileCheck,
		TurnstileSiteKey:           strings.TrimSpace(parsed.Data.TurnstileSiteKey),
		GeetestCheck:               parsed.Data.GeetestCheck,
		GeetestCaptchaID:           strings.TrimSpace(parsed.Data.GeetestCaptchaID),
		RegisterEnabled:            parsed.Data.RegisterEnabled,
		PasswordRegisterEnabled:    parsed.Data.PasswordRegisterEnabled,
		EmailVerification:          parsed.Data.EmailVerification,
		InvitationCodeRequired:     parsed.Data.InvitationCodeRequired,
		QuotaPerUnit:               parsed.Data.QuotaPerUnit,
		QuotaDisplayType:           strings.TrimSpace(parsed.Data.QuotaDisplayType),
		CustomCurrencySymbol:       strings.TrimSpace(parsed.Data.CustomCurrencySymbol),
		CustomCurrencyExchangeRate: parsed.Data.CustomCurrencyExchangeRate,
		USDExchangeRate:            parsed.Data.USDExchangeRate,
		UnitPrice:                  parsed.Data.UnitPrice,
	}
	// Logo 若为相对路径，自动补齐站点域名
	if strings.HasPrefix(info.Logo, "/") {
		info.Logo = base + info.Logo
	}
	if strings.HasPrefix(info.DocsLink, "/") {
		info.DocsLink = base + info.DocsLink
	}

	seen := make(map[string]struct{})
	addRoute := func(id, name, rawURL, desc string) {
		u := strings.TrimRight(strings.TrimSpace(rawURL), "/")
		if u == "" || (!strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://")) {
			return
		}
		low := strings.ToLower(u)
		if _, ok := seen[low]; ok {
			return
		}
		seen[low] = struct{}{}
		if strings.TrimSpace(name) == "" {
			name = "专属 API 线路"
		}
		info.Routes = append(info.Routes, config.APIRouteOption{
			ID:          id,
			Name:        strings.TrimSpace(name),
			URL:         u,
			Description: strings.TrimSpace(desc),
		})
	}

	for idx, r := range parsed.Data.APIInfo {
		addRoute(fmt.Sprintf("route_%d", idx+1), r.Route, r.URL, r.Description)
	}
	if info.ServerAddress != "" {
		addRoute("server", "专属 API 主线", info.ServerAddress, info.ServerAddress)
	}
	// 代理商自身域名也作为备选直连接口（MMT 代理站原生放行 /v1/* 请求）
	addRoute("site_direct", "分站直连线路", base, base)

	return info, nil
}

func (c *Client) doJSON(ctx context.Context, method, fullURL string, reqBody any, extraHeaders map[string]string) ([]byte, int, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return nil, 0, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "6606Codex/1.0")
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.User != nil && c.User.ID > 0 {
		req.Header.Set("New-Api-User", strconv.Itoa(c.User.ID))
	}
	if strings.TrimSpace(c.AccessToken) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.AccessToken))
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return data, resp.StatusCode, nil
}

// CaptchaPayload 承载由用户在界面中亲手完成人机验证后获得的极验 4.0（GeeTest）或 Turnstile 一次性票据。
type CaptchaPayload struct {
	LotNumber     string `json:"lot_number,omitempty"`
	CaptchaOutput string `json:"captcha_output,omitempty"`
	PassToken     string `json:"pass_token,omitempty"`
	GenTime       string `json:"gen_time,omitempty"`
	Turnstile     string `json:"turnstile,omitempty"`
}

func (p *CaptchaPayload) HasGeetest() bool {
	if p == nil {
		return false
	}
	return strings.TrimSpace(p.LotNumber) != "" &&
		strings.TrimSpace(p.CaptchaOutput) != "" &&
		strings.TrimSpace(p.PassToken) != "" &&
		strings.TrimSpace(p.GenTime) != ""
}

func (p *CaptchaPayload) AppendToQuery(q url.Values) {
	if p == nil || q == nil {
		return
	}
	if p.HasGeetest() {
		q.Set("lot_number", strings.TrimSpace(p.LotNumber))
		q.Set("captcha_output", strings.TrimSpace(p.CaptchaOutput))
		q.Set("pass_token", strings.TrimSpace(p.PassToken))
		q.Set("gen_time", strings.TrimSpace(p.GenTime))
	}
	if ts := strings.TrimSpace(p.Turnstile); ts != "" {
		q.Set("turnstile", ts)
	}
}

func appendCaptchaQueryToURL(rawURL string, captcha *CaptchaPayload) string {
	if captcha == nil {
		return rawURL
	}
	q := url.Values{}
	captcha.AppendToQuery(q)
	if len(q) == 0 {
		return rawURL
	}
	sep := "?"
	if strings.Contains(rawURL, "?") {
		sep = "&"
	}
	return rawURL + sep + q.Encode()
}

// Login 使用账号密码登录（无验证码模式）。
func (c *Client) Login(ctx context.Context, username, password string) (*LoginResult, error) {
	return c.LoginWithCaptcha(ctx, username, password, nil)
}

// LoginWithCaptcha 使用账号密码并携带用户亲手完成的极验/Turnstile 人机验证票据完成登录。
func (c *Client) LoginWithCaptcha(ctx context.Context, username, password string, captcha *CaptchaPayload) (*LoginResult, error) {
	u := strings.TrimSpace(username)
	if u == "" || password == "" {
		return nil, errors.New("请输入账号和密码")
	}
	payload := map[string]string{
		"username": u,
		"password": password,
	}
	endpoint := appendCaptchaQueryToURL(c.SiteURL+"/api/user/login", captcha)
	data, status, err := c.doJSON(ctx, http.MethodPost, endpoint, payload, nil)
	if err != nil {
		return nil, fmt.Errorf("连接登录接口失败: %w", err)
	}
	if status >= 500 {
		return nil, fmt.Errorf("6606 服务器暂时繁忙（HTTP %d）", status)
	}
	var resp struct {
		Success bool            `json:"success"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("解析登录响应失败（HTTP %d）", status)
	}
	if !resp.Success {
		msg := strings.TrimSpace(resp.Message)
		if msg == "" {
			msg = fmt.Sprintf("登录失败（HTTP %d）", status)
		}
		return nil, errors.New(msg)
	}

	var check2FA struct {
		Require2FA bool   `json:"require_2fa"`
		TempToken  string `json:"temp_token"`
	}
	_ = json.Unmarshal(resp.Data, &check2FA)
	if check2FA.Require2FA {
		return &LoginResult{
			Need2FA:   true,
			TempToken: check2FA.TempToken,
		}, nil
	}

	var user UserInfo
	if err := json.Unmarshal(resp.Data, &user); err != nil || user.ID <= 0 {
		return nil, errors.New("登录成功但未能读取用户信息，请重试")
	}
	c.User = &user
	return &LoginResult{User: user}, nil
}

// Verify2FA 完成两步验证登录。
func (c *Client) Verify2FA(ctx context.Context, code string) (*LoginResult, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, errors.New("请输入 6 位两步验证码")
	}
	payload := map[string]string{"code": code}
	data, status, err := c.doJSON(ctx, http.MethodPost, c.SiteURL+"/api/user/login/2fa", payload, nil)
	if err != nil {
		return nil, fmt.Errorf("两步验证请求失败: %w", err)
	}
	var resp struct {
		Success bool     `json:"success"`
		Message string   `json:"message"`
		Data    UserInfo `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("解析两步验证响应失败（HTTP %d）", status)
	}
	if !resp.Success {
		if resp.Message != "" {
			return nil, errors.New(resp.Message)
		}
		return nil, errors.New("两步验证失败")
	}
	if resp.Data.ID <= 0 {
		return nil, errors.New("两步验证成功但未返回用户编号")
	}
	c.User = &resp.Data
	return &LoginResult{User: resp.Data}, nil
}

// ExportCookies 导出当前站点登录会话 Cookie 供加密落盘。
func (c *Client) ExportCookies() []secret.SavedCookie {
	if c == nil || c.HTTP == nil || c.HTTP.Jar == nil {
		return nil
	}
	u, err := url.Parse(c.SiteURL)
	if err != nil {
		return nil
	}
	cookies := c.HTTP.Jar.Cookies(u)
	out := make([]secret.SavedCookie, 0, len(cookies))
	for _, ck := range cookies {
		if strings.TrimSpace(ck.Name) == "" {
			continue
		}
		out = append(out, secret.SavedCookie{
			Name:   ck.Name,
			Value:  ck.Value,
			Path:   ck.Path,
			Domain: ck.Domain,
		})
	}
	return out
}

// ImportCookies 将加密保存的会话 Cookie 恢复到当前客户端。
func (c *Client) ImportCookies(saved []secret.SavedCookie, userID int) {
	if c == nil || c.HTTP == nil || c.HTTP.Jar == nil || len(saved) == 0 {
		return
	}
	u, err := url.Parse(c.SiteURL)
	if err != nil {
		return
	}
	httpCookies := make([]*http.Cookie, 0, len(saved))
	for _, s := range saved {
		if strings.TrimSpace(s.Name) == "" {
			continue
		}
		p := s.Path
		if p == "" {
			p = "/"
		}
		httpCookies = append(httpCookies, &http.Cookie{
			Name:   s.Name,
			Value:  s.Value,
			Path:   p,
			Domain: s.Domain,
		})
	}
	c.HTTP.Jar.SetCookies(u, httpCookies)
	if userID > 0 {
		c.User = &UserInfo{ID: userID}
	}
}

// GetSelf 使用已恢复的会话 Cookie 请求 /api/user/self，验证登录态是否仍然有效并刷新用户与管理员权限信息。
func (c *Client) GetSelf(ctx context.Context) (*UserInfo, error) {
	data, status, err := c.doJSON(ctx, http.MethodGet, c.SiteURL+"/api/user/self", nil, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		c.User = nil
		return nil, errors.New("登录会话已过期")
	}
	var resp struct {
		Success bool     `json:"success"`
		Message string   `json:"message"`
		Data    UserInfo `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		c.User = nil
		return nil, fmt.Errorf("解析用户信息失败（HTTP %d）", status)
	}
	if !resp.Success || resp.Data.ID <= 0 {
		c.User = nil
		return nil, errors.New("登录会话已失效")
	}
	c.User = &resp.Data
	return &resp.Data, nil
}

// LoginWithAccessToken 使用中转站个人中心「系统访问令牌 (Access Token)」与用户 ID 完成正规认证（天然兼容已开 Turnstile 人机验证与两步验证的站点）。
func (c *Client) LoginWithAccessToken(ctx context.Context, userID int, accessToken string) (*UserInfo, error) {
	if userID <= 0 {
		return nil, errors.New("请填写正确的用户 ID（数字，可在站点「钱包/个人中心」页面查看）")
	}
	tok := strings.TrimSpace(accessToken)
	tok = strings.TrimSpace(strings.TrimPrefix(tok, "Bearer "))
	tok = strings.TrimSpace(strings.TrimPrefix(tok, "bearer "))
	if len(tok) < 8 || strings.ContainsAny(tok, " \t\r\n") {
		return nil, errors.New("系统访问令牌格式不正确，请在站点「个人中心 → 安全设置 / 系统访问令牌」复制完整令牌")
	}
	prevUser := c.User
	prevToken := c.AccessToken
	c.User = &UserInfo{ID: userID}
	c.AccessToken = tok
	u, err := c.GetSelf(ctx)
	if err != nil {
		c.User = prevUser
		c.AccessToken = prevToken
		return nil, errors.New("访问令牌或用户 ID 校验未通过，请确认两者均来自当前站点且令牌未被重置")
	}
	return u, nil
}

// CheckBrowserAuthReady 检测目标站点是否已上线桌面端网页一键授权页（/api/codex-client/auth-ready）。
func CheckBrowserAuthReady(ctx context.Context, siteURL string) bool {
	base := strings.TrimRight(strings.TrimSpace(siteURL), "/")
	if base == "" {
		return false
	}
	tctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(tctx, http.MethodGet, base+"/api/codex-client/auth-ready", nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", "CodexManager/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 4 * time.Second}).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var parsed struct {
		Supported bool `json:"supported"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&parsed); err != nil {
		return false
	}
	return parsed.Supported
}

// FetchCloudClientConfig 从站点拉取云端下发的默认配置（/api/codex-client/config），
// 包括默认对话/生图/视频分组、登录后是否自动创建密钥、以及默认模型与多媒体偏好。
func FetchCloudClientConfig(ctx context.Context, siteURL string) (*CloudClientConfig, error) {
	base := strings.TrimRight(strings.TrimSpace(siteURL), "/")
	if base == "" {
		return nil, errors.New("站点域名不能为空")
	}
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(tctx, http.MethodGet, base+"/api/codex-client/config", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "CodexManager/1.0")
	req.Header.Set("Accept", "application/json")
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("云端配置接口返回 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return nil, err
	}
	var parsed CloudClientConfig
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, err
	}
	// 简单识别有效响应（避免旧站返回 SPA index.html 或错误 JSON 时误当成有效配置）
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || trimmed[0] != '{' || (!bytes.Contains(trimmed, []byte(`"defaults"`)) && !bytes.Contains(trimmed, []byte(`"auth_ready"`))) {
		return nil, errors.New("站点暂未提供云端默认配置接口")
	}
	parsed.Defaults.ChatGroup = strings.TrimSpace(parsed.Defaults.ChatGroup)
	parsed.Defaults.ImageGroup = strings.TrimSpace(parsed.Defaults.ImageGroup)
	parsed.Defaults.VideoGroup = strings.TrimSpace(parsed.Defaults.VideoGroup)
	parsed.Defaults.DefaultChatModel = strings.TrimSpace(parsed.Defaults.DefaultChatModel)
	parsed.Defaults.DefaultReasoning = strings.TrimSpace(parsed.Defaults.DefaultReasoning)
	parsed.Defaults.DefaultImageModel = strings.TrimSpace(parsed.Defaults.DefaultImageModel)
	parsed.Defaults.DefaultVideoModel = strings.TrimSpace(parsed.Defaults.DefaultVideoModel)
	parsed.Defaults.DefaultImageAspect = strings.TrimSpace(parsed.Defaults.DefaultImageAspect)
	parsed.Defaults.DefaultImageSize = strings.TrimSpace(parsed.Defaults.DefaultImageSize)
	parsed.Defaults.DefaultVideoAspect = strings.TrimSpace(parsed.Defaults.DefaultVideoAspect)
	parsed.Defaults.DefaultVideoRes = strings.TrimSpace(parsed.Defaults.DefaultVideoRes)
	return &parsed, nil
}

// IsSpecialtyTextGroup 识别单用途/小众专用分组（如自研、翻译、嵌入、语音、OCR、重排、图片、视频等），
// 防止客户端在兜底推荐主对话/写代码分组时误选只有一个小模型的分组。
func IsSpecialtyTextGroup(name, desc string) bool {
	combined := strings.ToLower(strings.TrimSpace(name) + " " + strings.TrimSpace(desc))
	if combined == "" {
		return false
	}
	specialtyKeywords := []string{
		"自研", "翻译", "translate", "嵌入", "embedding", "embed", "向量", "vector",
		"语音", "tts", "asr", "audio", "whisper", "ocr", "rerank", "重排",
		"审核", "moderation", "图片", "生图", "绘图", "画图", "图像", "image",
		"视频", "video", "音乐", "music", "suno",
	}
	for _, kw := range specialtyKeywords {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	return false
}

// PickBestGroupForRole 按「云端下发优先 -> 本地智能打分兜底」为 chat/image/video 挑选最合适的分组。
// 当 image/video 既未配置云端默认也找不到对应媒体分组时返回空字符串，避免错误绑定普通对话分组。
func PickBestGroupForRole(groups []GroupItem, role string, defaults *ClientDefaults) (groupName string, fromCloud bool) {
	if len(groups) == 0 {
		return "", false
	}
	matchGroup := func(want string) (string, bool) {
		w := strings.TrimSpace(want)
		if w == "" {
			return "", false
		}
		for _, g := range groups {
			if g.Name == w {
				return g.Name, true
			}
		}
		for _, g := range groups {
			if strings.EqualFold(strings.TrimSpace(g.Name), w) {
				return g.Name, true
			}
		}
		return "", false
	}

	if defaults != nil {
		var want string
		switch role {
		case "chat":
			want = defaults.ChatGroup
		case "image":
			want = defaults.ImageGroup
		case "video":
			want = defaults.VideoGroup
		}
		if name, ok := matchGroup(want); ok {
			return name, true
		}
	}

	switch role {
	case "image":
		imageKws := []string{"图片", "生图", "绘图", "画图", "图像", "image", "flux", "banana", "midjourney"}
		for _, g := range groups {
			low := strings.ToLower(g.Name + " " + g.Desc)
			if strings.Contains(low, "视频") || strings.Contains(low, "video") {
				continue
			}
			for _, kw := range imageKws {
				if strings.Contains(low, kw) {
					return g.Name, false
				}
			}
		}
		return "", false

	case "video":
		videoKws := []string{"视频", "video", "sora", "veo", "kling", "可灵", "seedance", "即梦", "jimeng", "runway"}
		for _, g := range groups {
			low := strings.ToLower(g.Name + " " + g.Desc)
			for _, kw := range videoKws {
				if strings.Contains(low, kw) {
					return g.Name, false
				}
			}
		}
		return "", false

	default: // chat
		codingKws := []string{"codex", "编程", "代码", "code", "openai", "gpt", "综合", "通用", "特惠", "官", "default", "默认"}
		bestIdx := -1
		bestScore := -10000
		for i, g := range groups {
			score := 0
			low := strings.ToLower(g.Name + " " + g.Desc)
			if g.BillingCurrency == "media" {
				score -= 200
			}
			if IsSpecialtyTextGroup(g.Name, g.Desc) {
				score -= 120
			}
			if g.RecommendedChat {
				score += 60
			}
			if g.HasNumericRatio && g.RatioNum > 0 && g.RatioNum <= 0.60 {
				score += 20
			}
			for _, kw := range codingKws {
				if strings.Contains(low, kw) {
					score += 35
					break
				}
			}
			if score > bestScore {
				bestScore = score
				bestIdx = i
			}
		}
		if bestIdx >= 0 {
			return groups[bestIdx].Name, false
		}
		return groups[0].Name, false
	}
}

// FindLatestActiveToken 查找账号内此前已创建的同名启用令牌，用于新设备或重新登录后自动找回分组密钥。
func (c *Client) FindLatestActiveToken(ctx context.Context, tokenName string) (*TokenRecord, string, error) {
	if c.User == nil || c.User.ID <= 0 {
		return nil, "", errors.New("请先登录账号")
	}
	tokenName = strings.TrimSpace(tokenName)
	if tokenName == "" {
		return nil, "", errors.New("令牌名称不能为空")
	}
	items, err := c.searchTokens(ctx, tokenName)
	if err != nil {
		return nil, "", err
	}
	var best *TokenRecord
	for i := range items {
		t := &items[i]
		if t.Status == 1 && t.Name == tokenName {
			if best == nil || t.ID > best.ID {
				best = t
			}
		}
	}
	if best == nil {
		return nil, "", errors.New("未找到已有同名启用令牌")
	}
	fullKey, err := c.fetchFullTokenKey(ctx, best.ID)
	if err != nil {
		return nil, "", err
	}
	return best, fullKey, nil
}

// GetUserGroups 获取当前登录账号的所有可用分组，并自动标注推荐的 GPT/Codex 对话分组。
func (c *Client) GetUserGroups(ctx context.Context) ([]GroupItem, error) {
	if c.User == nil || c.User.ID <= 0 {
		return nil, errors.New("请先登录 6606 账号")
	}
	data, status, err := c.doJSON(ctx, http.MethodGet, c.SiteURL+"/api/user/self/groups", nil, nil)
	if err != nil {
		return nil, fmt.Errorf("获取分组列表失败: %w", err)
	}
	var resp struct {
		Success    bool                       `json:"success"`
		Message    string                     `json:"message"`
		Data       map[string]json.RawMessage `json:"data"`
		GroupOrder []string                   `json:"group_order"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("解析分组列表失败（HTTP %d）", status)
	}
	if !resp.Success {
		if resp.Message != "" {
			return nil, errors.New(resp.Message)
		}
		return nil, errors.New("获取分组列表失败")
	}

	orderIndex := make(map[string]int, len(resp.GroupOrder))
	for i, name := range resp.GroupOrder {
		orderIndex[name] = i
	}

	items := make([]GroupItem, 0, len(resp.Data))
	for name, raw := range resp.Data {
		var detail struct {
			Ratio           any    `json:"ratio"`
			MemberRatio     any    `json:"member_ratio"`
			Desc            string `json:"desc"`
			BillingCurrency string `json:"billing_currency"`
		}
		_ = json.Unmarshal(raw, &detail)
		ratioVal := detail.Ratio
		if detail.MemberRatio != nil {
			ratioVal = detail.MemberRatio
		}
		item := GroupItem{
			Name:            name,
			Desc:            strings.TrimSpace(detail.Desc),
			BillingCurrency: detail.BillingCurrency,
		}
		switch v := ratioVal.(type) {
		case float64:
			item.HasNumericRatio = true
			item.RatioNum = v
			item.RatioText = fmt.Sprintf("%gX", v)
		case string:
			item.RatioText = v
			if f, err := strconv.ParseFloat(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(v)), "x"), 64); err == nil {
				item.HasNumericRatio = true
				item.RatioNum = f
			}
		}
		lowerName := strings.ToLower(name)
		lowerDesc := strings.ToLower(item.Desc)
		if item.BillingCurrency != "media" &&
			!IsSpecialtyTextGroup(name, item.Desc) &&
			(strings.Contains(lowerName, "gpt") ||
				strings.Contains(lowerName, "codex") ||
				(item.HasNumericRatio && item.RatioNum >= 0.39 && item.RatioNum <= 0.41) ||
				strings.Contains(lowerName, "0.4") ||
				strings.Contains(lowerDesc, "0.4x")) {
			item.RecommendedChat = true
		}
		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		oi, oki := orderIndex[items[i].Name]
		oj, okj := orderIndex[items[j].Name]
		if oki && okj && oi != oj {
			return oi < oj
		}
		if oki != okj {
			return oki
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

func (c *Client) searchTokens(ctx context.Context, keyword string) ([]TokenRecord, error) {
	q := url.Values{}
	q.Set("keyword", keyword)
	q.Set("p", "0")
	q.Set("size", "50")
	data, status, err := c.doJSON(ctx, http.MethodGet, c.SiteURL+"/api/token/search?"+q.Encode(), nil, nil)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    struct {
			Items []TokenRecord `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("解析令牌列表失败（HTTP %d）", status)
	}
	if !resp.Success {
		if resp.Message != "" {
			return nil, errors.New(resp.Message)
		}
		return nil, errors.New("查询令牌失败")
	}
	return resp.Data.Items, nil
}

func (c *Client) fetchFullTokenKey(ctx context.Context, tokenID int) (string, error) {
	data, status, err := c.doJSON(ctx, http.MethodPost, fmt.Sprintf("%s/api/token/%d/key", c.SiteURL, tokenID), map[string]any{}, nil)
	if err != nil {
		return "", err
	}
	var resp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    struct {
			Key string `json:"key"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", fmt.Errorf("获取完整密钥失败（HTTP %d）", status)
	}
	if !resp.Success {
		if resp.Message != "" {
			return "", errors.New(resp.Message)
		}
		return "", errors.New("获取完整密钥失败")
	}
	full := strings.TrimSpace(resp.Data.Key)
	if full == "" {
		return "", errors.New("接口未返回完整密钥")
	}
	if !strings.HasPrefix(full, "sk-") {
		full = "sk-" + full
	}
	return full, nil
}

// EnsureGroupToken 在指定分组下查找已有的启用令牌；没有则自动创建一个永不过期无限额令牌，并返回完整 sk-... 密钥。
func (c *Client) EnsureGroupToken(ctx context.Context, groupName, tokenName string) (fullKey string, reused bool, err error) {
	if c.User == nil || c.User.ID <= 0 {
		return "", false, errors.New("请先登录 6606 账号")
	}
	groupName = strings.TrimSpace(groupName)
	tokenName = strings.TrimSpace(tokenName)
	if groupName == "" {
		return "", false, errors.New("请先选择要绑定或创建的分组")
	}
	if tokenName == "" {
		tokenName = "6606-Codex"
	}

	// 1. 先查重，优先复用同一分组下已启用的同名令牌，防止重复刷出垃圾 Key。
	existing, err := c.searchTokens(ctx, tokenName)
	if err == nil {
		for _, t := range existing {
			if t.Status == 1 && t.Name == tokenName && t.Group == groupName {
				key, kerr := c.fetchFullTokenKey(ctx, t.ID)
				if kerr == nil {
					return key, true, nil
				}
			}
		}
	}

	// 2. 自动创建新令牌（无限额 + 永不过期，直接走用户余额）
	createPayload := map[string]any{
		"name":                 tokenName,
		"group":                groupName,
		"remain_quota":         0,
		"expired_time":         -1,
		"unlimited_quota":      true,
		"model_limits_enabled": false,
		"model_limits":         "",
		"allow_ips":            "",
	}
	data, status, err := c.doJSON(ctx, http.MethodPost, c.SiteURL+"/api/token/", createPayload, nil)
	if err != nil {
		return "", false, fmt.Errorf("创建分组密钥失败: %w", err)
	}
	var createResp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &createResp); err != nil {
		return "", false, fmt.Errorf("解析创建密钥响应失败（HTTP %d）", status)
	}
	if !createResp.Success {
		if createResp.Message != "" {
			return "", false, errors.New(createResp.Message)
		}
		return "", false, errors.New("创建分组密钥失败")
	}

	// 3. 重新查询拿到新令牌 ID，再取完整明文 Key
	after, err := c.searchTokens(ctx, tokenName)
	if err != nil {
		return "", false, fmt.Errorf("密钥已创建，但读取列表失败: %w", err)
	}
	var matchedID int
	for _, t := range after {
		if t.Status == 1 && t.Name == tokenName && t.Group == groupName {
			if t.ID > matchedID {
				matchedID = t.ID
			}
		}
	}
	if matchedID == 0 {
		return "", false, errors.New("密钥已创建，但未能定位到新令牌 ID，请稍后重试")
	}
	full, err := c.fetchFullTokenKey(ctx, matchedID)
	if err != nil {
		return "", false, err
	}
	return full, false, nil
}

// RateLimitError 表示命中了站点 /v1/models 防刷冷却（HTTP 429）。
type RateLimitError struct {
	Endpoint      string
	RetryAfterSec int
	ServerMessage string
}

func (e *RateLimitError) Error() string {
	wait := e.RetryAfterSec
	if wait <= 0 {
		wait = 60
	}
	if wait >= 60 {
		mins := (wait + 59) / 60
		return fmt.Sprintf("查询模型列表（/v1/models）触发站点防刷冷却：同一密钥每 5 分钟限拉取 1 次，请在约 %d 分钟（%d 秒）后再试；你已同步的模型与正常聊天写代码完全不受影响。", mins, wait)
	}
	return fmt.Sprintf("查询模型列表（/v1/models）触发站点防刷冷却：请在 %d 秒后再试；你已同步的模型与正常聊天写代码完全不受影响。", wait)
}

type modelsCacheEntry struct {
	models        []string
	fetchedAt     time.Time
	cooldownUntil time.Time
}

const modelsCacheTTL = 310 * time.Second

var (
	modelsCacheMu sync.Mutex
	modelsCache   = make(map[string]*modelsCacheEntry)
)

// ResetModelsCacheForTest 清空内存模型列表缓存，仅用于单元测试。
func ResetModelsCacheForTest() {
	modelsCacheMu.Lock()
	modelsCache = make(map[string]*modelsCacheEntry)
	modelsCacheMu.Unlock()
}

func modelsCacheKey(baseURL, apiKey string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(apiKey)))
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/")) + "|" + hex.EncodeToString(sum[:8])
}

func parseRateLimitResponse(body []byte, retryAfterHeader string) (retrySec int, serverMsg string) {
	if h := strings.TrimSpace(retryAfterHeader); h != "" {
		if v, err := strconv.Atoi(h); err == nil && v > 0 {
			retrySec = v
		}
	}
	var parsed struct {
		Message           string `json:"message"`
		RetryAfterSeconds int    `json:"retry_after_seconds"`
		Error             struct {
			Message           string `json:"message"`
			RetryAfterSeconds int    `json:"retry_after_seconds"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		if parsed.RetryAfterSeconds > 0 {
			retrySec = parsed.RetryAfterSeconds
		} else if parsed.Error.RetryAfterSeconds > 0 {
			retrySec = parsed.Error.RetryAfterSeconds
		}
		if strings.TrimSpace(parsed.Message) != "" {
			serverMsg = strings.TrimSpace(parsed.Message)
		} else if strings.TrimSpace(parsed.Error.Message) != "" {
			serverMsg = strings.TrimSpace(parsed.Error.Message)
		}
	}
	if retrySec <= 0 {
		retrySec = 300
	}
	return retrySec, serverMsg
}

// ListModels 使用某把分组密钥免费调用 /v1/models，既可核验是否是当前站点有效 Key，又能实时拿到该分组的全部可用模型。
// 内置 5 分钟同密钥防重缓存，防止连续点击配置/启动/重启时触发服务端 429 防刷冷却。
func ListModels(ctx context.Context, apiBaseURL, apiKey string) ([]string, error) {
	models, _, _, err := ListModelsWithCacheInfo(ctx, apiBaseURL, apiKey)
	return models, err
}

// ListModelsWithCacheInfo 返回模型列表、是否命中本地新鲜缓存以及距离下次可重新联网拉取的冷却秒数。
func ListModelsWithCacheInfo(ctx context.Context, apiBaseURL, apiKey string) (models []string, fromCache bool, waitSec int, err error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, false, 0, errors.New("密钥不能为空")
	}
	base := strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	cfg, _ := config.Load()
	if !cfg.IsAllowedAPIURL(base) {
		return nil, false, 0, errors.New("安全拦截：仅允许连接当前站点官方允许的接口地址")
	}

	cacheKey := modelsCacheKey(base, apiKey)
	now := time.Now()
	modelsCacheMu.Lock()
	if entry, ok := modelsCache[cacheKey]; ok {
		if len(entry.models) > 0 && now.Before(entry.fetchedAt.Add(modelsCacheTTL)) {
			rem := int(time.Until(entry.fetchedAt.Add(modelsCacheTTL)).Seconds())
			if rem < 1 {
				rem = 1
			}
			cp := append([]string(nil), entry.models...)
			modelsCacheMu.Unlock()
			return cp, true, rem, nil
		}
		if now.Before(entry.cooldownUntil) {
			rem := int(time.Until(entry.cooldownUntil).Seconds())
			if rem < 1 {
				rem = 1
			}
			if len(entry.models) > 0 {
				cp := append([]string(nil), entry.models...)
				modelsCacheMu.Unlock()
				return cp, true, rem, nil
			}
			modelsCacheMu.Unlock()
			return nil, false, rem, &RateLimitError{
				Endpoint:      base + "/v1/models",
				RetryAfterSec: rem,
			}
		}
	}
	modelsCacheMu.Unlock()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/models", nil)
	if err != nil {
		return nil, false, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("User-Agent", "CodexManager/1.0")
	req.Header.Set("Accept", "application/json")

	hc := &http.Client{Timeout: 20 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, false, 0, fmt.Errorf("连接接口失败，请检查网络或切换备选线路: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, false, 0, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, false, 0, errors.New("密钥验证未通过：该密钥不是当前站点的有效密钥或已被禁用")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		retrySec, serverMsg := parseRateLimitResponse(body, resp.Header.Get("Retry-After"))
		cooldownUntil := time.Now().Add(time.Duration(retrySec) * time.Second)
		modelsCacheMu.Lock()
		entry, ok := modelsCache[cacheKey]
		if !ok {
			entry = &modelsCacheEntry{}
			modelsCache[cacheKey] = entry
		}
		entry.cooldownUntil = cooldownUntil
		if len(entry.models) > 0 {
			cp := append([]string(nil), entry.models...)
			modelsCacheMu.Unlock()
			return cp, true, retrySec, nil
		}
		modelsCacheMu.Unlock()
		return nil, false, retrySec, &RateLimitError{
			Endpoint:      base + "/v1/models",
			RetryAfterSec: retrySec,
			ServerMessage: serverMsg,
		}
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, 0, fmt.Errorf("接口返回异常（HTTP %d）", resp.StatusCode)
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, false, 0, errors.New("解析模型列表失败")
	}
	seen := make(map[string]struct{}, len(parsed.Data))
	out := make([]string, 0, len(parsed.Data))
	for _, m := range parsed.Data {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)

	modelsCacheMu.Lock()
	modelsCache[cacheKey] = &modelsCacheEntry{
		models:        append([]string(nil), out...),
		fetchedAt:     time.Now(),
		cooldownUntil: time.Time{},
	}
	modelsCacheMu.Unlock()
	return out, false, 0, nil
}
