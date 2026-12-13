package api6606

import (
	"bytes"
	"context"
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
	"time"

	"github.com/6606ai/6606codex/internal/config"
)

type UserInfo struct {
	ID          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        int    `json:"role"`
	Status      int    `json:"status"`
	Group       string `json:"group"`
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

type Client struct {
	SiteURL string
	HTTP    *http.Client
	User    *UserInfo
}

func NewClient() *Client {
	jar, _ := cookiejar.New(nil)
	return &Client{
		SiteURL: config.SiteURL,
		HTTP: &http.Client{
			Jar:     jar,
			Timeout: 25 * time.Second,
		},
	}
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

// Login 使用 6606 账号密码登录。
func (c *Client) Login(ctx context.Context, username, password string) (*LoginResult, error) {
	u := strings.TrimSpace(username)
	if u == "" || password == "" {
		return nil, errors.New("请输入 6606 账号和密码")
	}
	payload := map[string]string{
		"username": u,
		"password": password,
	}
	data, status, err := c.doJSON(ctx, http.MethodPost, c.SiteURL+"/api/user/login", payload, nil)
	if err != nil {
		return nil, fmt.Errorf("连接 6606 登录接口失败: %w", err)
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

// GetUserGroups 获取当前登录账号的所有可用分组，并自动标注推荐的 0.4X 对话分组。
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
			((item.HasNumericRatio && item.RatioNum >= 0.39 && item.RatioNum <= 0.41) ||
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

// ListModels 使用某把分组密钥免费调用 /v1/models，既可核验是否是 6606 有效 Key，又能实时拿到该分组的全部可用模型。
func ListModels(ctx context.Context, apiBaseURL, apiKey string) ([]string, error) {
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return nil, errors.New("密钥不能为空")
	}
	base := strings.TrimRight(strings.TrimSpace(apiBaseURL), "/")
	if base != config.MainAPIBaseURL && base != config.CFAPIBaseURL {
		return nil, errors.New("安全拦截：仅允许连接 6606.ai 官方接口地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("User-Agent", "6606Codex/1.0")
	req.Header.Set("Accept", "application/json")

	hc := &http.Client{Timeout: 20 * time.Second}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 6606 接口失败，请检查网络或切换 CF 备选线路: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, errors.New("密钥验证未通过：该密钥不是有效的 6606 密钥或已被禁用")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("6606 接口返回异常（HTTP %d）", resp.StatusCode)
	}
	var parsed struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, errors.New("解析 6606 模型列表失败")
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
	return out, nil
}
