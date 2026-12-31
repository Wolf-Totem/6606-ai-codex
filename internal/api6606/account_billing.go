package api6606

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"

	"github.com/6606ai/6606codex/internal/config"
	qrcode "github.com/skip2/go-qrcode"
)

// AccountBalance 表示桌面端展示的实时账户余额与用量摘要。
type AccountBalance struct {
	LoggedIn         bool   `json:"logged_in"`
	UserID           int    `json:"user_id"`
	Username         string `json:"username"`
	DisplayName      string `json:"display_name"`
	Email            string `json:"email"`
	Group            string `json:"group"`
	Quota            int64  `json:"quota"`
	UsedQuota        int64  `json:"used_quota"`
	RequestCount     int    `json:"request_count"`
	BalanceText      string `json:"balance_text"`
	UsedText         string `json:"used_text"`
	CurrencySymbol   string `json:"currency_symbol"`
	QuotaDisplayType string `json:"quota_display_type"`
	RechargeDisabled bool   `json:"recharge_disabled"`
	UpdatedAt        string `json:"updated_at"`
}

// RegisterRequest 对应中转站 /api/user/register 的标准注册表单。
type RegisterRequest struct {
	Username         string `json:"username"`
	Password         string `json:"password"`
	Email            string `json:"email,omitempty"`
	VerificationCode string `json:"verification_code,omitempty"`
	AffCode          string `json:"aff_code,omitempty"`
}

type TopUpLinkItem struct {
	Name        string `json:"name"`
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
}

type TopUpInfo struct {
	EnableHuifuTopup   bool                `json:"enable_huifu_topup"`
	HuifuMinTopup      int64               `json:"huifu_min_topup"`
	EnableRedemption   bool                `json:"enable_redemption"`
	EnableOnlineTopup  bool                `json:"enable_online_topup"`
	MinTopup           int64               `json:"min_topup"`
	AmountOptions      []int64             `json:"amount_options"`
	Discount           map[string]float64  `json:"discount"`
	TopUpLink          string              `json:"topup_link"`
	TopUpLinks         []TopUpLinkItem     `json:"topup_links"`
	TopUpNoticeEnabled bool                `json:"topup_notice_enabled"`
	TopUpNoticeText    string              `json:"topup_notice_text"`
	PayMethods         []map[string]string `json:"pay_methods"`
}

type HuifuOrder struct {
	TradeNo   string `json:"trade_no"`
	ReqDate   string `json:"req_date"`
	PayAmount string `json:"pay_amount"`
	QRCode    string `json:"qr_code"`
	QRDataURL string `json:"qr_data_url"`
}

type HuifuOrderStatus struct {
	TradeNo string `json:"trade_no"`
	Status  string `json:"status"` // pending | success | failed | closed
}

// FormatQuota 按照站点 /api/status 返回的币种、汇率与单位比例把原始 quota 格式化为与官网完全一致的金额文本。
func FormatQuota(quota int64, st *SiteStatusInfo) (formatted string, symbol string) {
	quotaPerUnit := 500000.0
	displayType := "CNY"
	usdRate := 1.0
	customRate := 1.0
	customSymbol := "¥"

	if st != nil {
		if st.QuotaPerUnit > 0 {
			quotaPerUnit = st.QuotaPerUnit
		}
		if dt := strings.ToUpper(strings.TrimSpace(st.QuotaDisplayType)); dt != "" {
			displayType = dt
		}
		if st.USDExchangeRate > 0 {
			usdRate = st.USDExchangeRate
		}
		if st.CustomCurrencyExchangeRate > 0 {
			customRate = st.CustomCurrencyExchangeRate
		}
		if strings.TrimSpace(st.CustomCurrencySymbol) != "" {
			customSymbol = strings.TrimSpace(st.CustomCurrencySymbol)
		}
	}

	if displayType == "TOKENS" {
		return fmt.Sprintf("%d Tokens", quota), "Tokens"
	}

	amountUSD := float64(quota) / quotaPerUnit
	var amount float64
	switch displayType {
	case "USD":
		symbol = "$"
		amount = amountUSD
	case "CUSTOM":
		symbol = customSymbol
		amount = amountUSD * customRate
	default: // CNY
		symbol = "¥"
		amount = amountUSD * usdRate
	}

	absVal := math.Abs(amount)
	if absVal > 0 && absVal < 0.01 {
		return fmt.Sprintf("%s%.4f", symbol, amount), symbol
	}
	return fmt.Sprintf("%s%.2f", symbol, amount), symbol
}

// BuildAccountBalance 将当前登录用户与站点币种规则组装成前端可直接展示的余额视图。
func BuildAccountBalance(user *UserInfo, st *SiteStatusInfo) *AccountBalance {
	if user == nil || user.ID <= 0 {
		return nil
	}
	balText, sym := FormatQuota(user.Quota, st)
	usedText, _ := FormatQuota(user.UsedQuota, st)
	displayType := "CNY"
	if st != nil && strings.TrimSpace(st.QuotaDisplayType) != "" {
		displayType = strings.ToUpper(strings.TrimSpace(st.QuotaDisplayType))
	}
	return &AccountBalance{
		LoggedIn:         true,
		UserID:           user.ID,
		Username:         user.Username,
		DisplayName:      user.DisplayName,
		Email:            user.Email,
		Group:            user.Group,
		Quota:            user.Quota,
		UsedQuota:        user.UsedQuota,
		RequestCount:     user.RequestCount,
		BalanceText:      balText,
		UsedText:         usedText,
		CurrencySymbol:   sym,
		QuotaDisplayType: displayType,
		RechargeDisabled: user.RechargeDisabled,
		UpdatedAt:        config.NowString(),
	}
}

// SendRegisterEmailCode 向目标邮箱发送注册验证码（无验证码模式）。
func (c *Client) SendRegisterEmailCode(ctx context.Context, email string) error {
	return c.SendRegisterEmailCodeWithCaptcha(ctx, email, nil)
}

// SendRegisterEmailCodeWithCaptcha 向目标邮箱发送注册验证码（支持携带极验/Turnstile 人机校验票据）。
func (c *Client) SendRegisterEmailCodeWithCaptcha(ctx context.Context, email string, captcha *CaptchaPayload) error {
	email = strings.TrimSpace(email)
	if email == "" || !strings.Contains(email, "@") {
		return errors.New("请填写正确的邮箱地址")
	}
	q := url.Values{}
	q.Set("email", email)
	q.Set("purpose", "register")
	captcha.AppendToQuery(q)
	data, status, err := c.doJSON(ctx, http.MethodGet, c.SiteURL+"/api/verification?"+q.Encode(), nil, nil)
	if err != nil {
		return fmt.Errorf("发送邮箱验证码请求失败: %w", err)
	}
	if status == http.StatusTooManyRequests {
		return errors.New("验证码发送过于频繁，请稍等 1 分钟后再试")
	}
	var resp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return fmt.Errorf("解析验证码响应失败（HTTP %d）", status)
	}
	if !resp.Success {
		if strings.TrimSpace(resp.Message) != "" {
			return errors.New(strings.TrimSpace(resp.Message))
		}
		return fmt.Errorf("发送邮箱验证码失败（HTTP %d）", status)
	}
	return nil
}

// Register 注册新账号（无验证码模式）。
func (c *Client) Register(ctx context.Context, req RegisterRequest) error {
	return c.RegisterWithCaptcha(ctx, req, nil)
}

// RegisterWithCaptcha 注册新账号（支持携带极验/Turnstile 人机校验票据）。
func (c *Client) RegisterWithCaptcha(ctx context.Context, req RegisterRequest, captcha *CaptchaPayload) error {
	req.Username = strings.TrimSpace(req.Username)
	req.Email = strings.TrimSpace(req.Email)
	req.VerificationCode = strings.TrimSpace(req.VerificationCode)
	req.AffCode = strings.TrimSpace(req.AffCode)
	if len(req.Username) < 3 || len(req.Username) > 20 {
		return errors.New("用户名长度需在 3～20 位之间（建议使用字母和数字）")
	}
	if len(req.Password) < 8 || len(req.Password) > 20 {
		return errors.New("密码长度需在 8～20 位之间")
	}
	endpoint := appendCaptchaQueryToURL(c.SiteURL+"/api/user/register", captcha)
	data, status, err := c.doJSON(ctx, http.MethodPost, endpoint, req, nil)
	if err != nil {
		return fmt.Errorf("连接注册接口失败: %w", err)
	}
	if status == http.StatusTooManyRequests {
		return errors.New("操作过于频繁，请稍后再试")
	}
	if status >= 500 {
		return fmt.Errorf("服务器暂时繁忙（HTTP %d）", status)
	}
	var resp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return fmt.Errorf("解析注册结果失败（HTTP %d）", status)
	}
	if !resp.Success {
		msg := strings.TrimSpace(resp.Message)
		if msg == "" {
			msg = fmt.Sprintf("注册失败（HTTP %d）", status)
		}
		return errors.New(msg)
	}
	return nil
}

// GetTopUpInfo 查询当前站点支持的充值方式（支付宝扫码、兑换码、外部发卡链接、档位与折扣）。
func (c *Client) GetTopUpInfo(ctx context.Context) (*TopUpInfo, error) {
	if c.User == nil || c.User.ID <= 0 {
		return nil, errors.New("请先登录账号后再查询充值通道")
	}
	data, status, err := c.doJSON(ctx, http.MethodGet, c.SiteURL+"/api/user/topup/info", nil, nil)
	if err != nil {
		return nil, fmt.Errorf("获取站点充值配置失败: %w", err)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return nil, errors.New("登录态已失效，请重新登录")
	}
	var resp struct {
		Success bool      `json:"success"`
		Message string    `json:"message"`
		Data    TopUpInfo `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("解析充值配置失败（HTTP %d）", status)
	}
	if !resp.Success {
		if strings.TrimSpace(resp.Message) != "" {
			return nil, errors.New(strings.TrimSpace(resp.Message))
		}
		return nil, errors.New("获取充值配置失败")
	}
	if len(resp.Data.AmountOptions) == 0 {
		resp.Data.AmountOptions = []int64{10, 20, 50, 100, 200, 500}
	}
	if resp.Data.HuifuMinTopup <= 0 {
		resp.Data.HuifuMinTopup = 1
	}
	if resp.Data.MinTopup <= 0 {
		resp.Data.MinTopup = 1
	}
	return &resp.Data, nil
}

// PreviewHuifuAmount 计算支付宝（汇付）实付人民币金额（含站点折扣和用户分组系数）。
func (c *Client) PreviewHuifuAmount(ctx context.Context, amount int64) (string, error) {
	if c.User == nil || c.User.ID <= 0 {
		return "", errors.New("请先登录账号")
	}
	if amount <= 0 {
		return "", errors.New("请输入有效的充值金额")
	}
	data, status, err := c.doJSON(ctx, http.MethodPost, c.SiteURL+"/api/user/huifu/amount", map[string]any{
		"amount": amount,
	}, nil)
	if err != nil {
		return "", fmt.Errorf("计算实付金额失败: %w", err)
	}
	var resp struct {
		Message string `json:"message"`
		Data    string `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return "", fmt.Errorf("解析实付金额失败（HTTP %d）", status)
	}
	if resp.Message != "success" {
		if strings.TrimSpace(resp.Data) != "" {
			return "", errors.New(strings.TrimSpace(resp.Data))
		}
		return "", errors.New("计算实付金额失败")
	}
	return strings.TrimSpace(resp.Data), nil
}

// CreateHuifuAlipayOrder 创建支付宝扫码充值订单，并在本地直接生成付款二维码 PNG（绝不向第三方外传支付链接）。
func (c *Client) CreateHuifuAlipayOrder(ctx context.Context, amount int64) (*HuifuOrder, error) {
	if c.User == nil || c.User.ID <= 0 {
		return nil, errors.New("请先登录账号后再发起充值")
	}
	if amount <= 0 {
		return nil, errors.New("请输入有效的充值金额")
	}
	data, status, err := c.doJSON(ctx, http.MethodPost, c.SiteURL+"/api/user/huifu/pay", map[string]any{
		"amount": amount,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("创建支付宝订单失败: %w", err)
	}
	if status == http.StatusTooManyRequests {
		return nil, errors.New("下单过于频繁，请稍等片刻再试")
	}
	var resp struct {
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("解析充值订单响应失败（HTTP %d）", status)
	}
	if resp.Message != "success" {
		var errText string
		if json.Unmarshal(resp.Data, &errText) == nil && strings.TrimSpace(errText) != "" {
			return nil, errors.New(strings.TrimSpace(errText))
		}
		if strings.TrimSpace(resp.Message) != "" && resp.Message != "error" {
			return nil, errors.New(strings.TrimSpace(resp.Message))
		}
		return nil, errors.New("创建支付宝订单失败，请稍后重试或前往网页充值")
	}

	var order HuifuOrder
	if err := json.Unmarshal(resp.Data, &order); err != nil || strings.TrimSpace(order.QRCode) == "" {
		return nil, errors.New("未收到有效的支付宝付款二维码")
	}
	pngBytes, err := qrcode.Encode(order.QRCode, qrcode.Medium, 256)
	if err != nil {
		return nil, fmt.Errorf("本地生成收款二维码失败: %w", err)
	}
	order.QRDataURL = "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBytes)
	return &order, nil
}

// QueryHuifuOrder 查询支付宝扫码订单是否已支付入账。
func (c *Client) QueryHuifuOrder(ctx context.Context, tradeNo string) (*HuifuOrderStatus, error) {
	if c.User == nil || c.User.ID <= 0 {
		return nil, errors.New("请先登录账号")
	}
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" {
		return nil, errors.New("订单号不能为空")
	}
	data, status, err := c.doJSON(ctx, http.MethodPost, c.SiteURL+"/api/user/huifu/query", map[string]any{
		"trade_no": tradeNo,
	}, nil)
	if err != nil {
		return nil, fmt.Errorf("查询订单状态失败: %w", err)
	}
	var resp struct {
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("解析订单状态失败（HTTP %d）", status)
	}
	if resp.Message != "success" {
		var errText string
		if json.Unmarshal(resp.Data, &errText) == nil && strings.TrimSpace(errText) != "" {
			return nil, errors.New(strings.TrimSpace(errText))
		}
		return nil, errors.New("查询订单状态失败")
	}
	var st HuifuOrderStatus
	if err := json.Unmarshal(resp.Data, &st); err != nil {
		return nil, errors.New("解析订单支付状态失败")
	}
	return &st, nil
}

// CloseHuifuOrder 取消未支付的支付宝扫码订单。
func (c *Client) CloseHuifuOrder(ctx context.Context, tradeNo string) error {
	if c.User == nil || c.User.ID <= 0 {
		return errors.New("请先登录账号")
	}
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" {
		return nil
	}
	_, _, err := c.doJSON(ctx, http.MethodPost, c.SiteURL+"/api/user/huifu/close", map[string]any{
		"trade_no": tradeNo,
	}, nil)
	return err
}

// RedeemTopUpCode 使用兑换码充值账户余额（对应 POST /api/user/topup）。
func (c *Client) RedeemTopUpCode(ctx context.Context, code string) (int64, error) {
	if c.User == nil || c.User.ID <= 0 {
		return 0, errors.New("请先登录账号后再使用兑换码")
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return 0, errors.New("请粘贴或输入兑换码")
	}
	data, status, err := c.doJSON(ctx, http.MethodPost, c.SiteURL+"/api/user/topup", map[string]any{
		"key": code,
	}, nil)
	if err != nil {
		return 0, fmt.Errorf("连接兑换码接口失败: %w", err)
	}
	if status == http.StatusTooManyRequests {
		return 0, errors.New("兑换操作过于频繁，请稍后再试")
	}
	var resp struct {
		Success bool   `json:"success"`
		Message string `json:"message"`
		Data    int64  `json:"data"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return 0, fmt.Errorf("解析兑换结果失败（HTTP %d）", status)
	}
	if !resp.Success {
		msg := strings.TrimSpace(resp.Message)
		if msg == "" {
			msg = "兑换失败，请检查兑换码是否正确或已被使用"
		}
		return 0, errors.New(msg)
	}
	return resp.Data, nil
}
