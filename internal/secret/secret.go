package secret

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/6606ai/6606codex/internal/config"
)

const accountSecretName = "account"

// SavedCookie 保存中转站登录会话 Cookie（加密落盘，仅用于自动恢复登录状态）。
type SavedCookie struct {
	Name   string `json:"name"`
	Value  string `json:"value"`
	Path   string `json:"path,omitempty"`
	Domain string `json:"domain,omitempty"`
}

// AccountCredential 保存中转站登录凭据、系统访问令牌与会话（通过 Windows DPAPI / macOS 钥匙串加密存储）。
type AccountCredential struct {
	SiteURL     string        `json:"site_url"`
	Username    string        `json:"username"`
	Password    string        `json:"password,omitempty"`
	AccessToken string        `json:"access_token,omitempty"`
	UserID      int           `json:"user_id,omitempty"`
	Cookies     []SavedCookie `json:"cookies,omitempty"`
}

var ErrNotFound = errors.New("未找到已保存的密钥")

func SaveAccount(cred AccountCredential) error {
	cred.SiteURL = strings.TrimRight(strings.TrimSpace(cred.SiteURL), "/")
	cred.Username = strings.TrimSpace(cred.Username)
	cred.AccessToken = strings.TrimSpace(cred.AccessToken)
	if cred.SiteURL == "" || (cred.Username == "" && (cred.UserID <= 0 || cred.AccessToken == "")) {
		return errors.New("站点地址和账号凭据不能为空")
	}
	raw, err := json.Marshal(cred)
	if err != nil {
		return err
	}
	return saveNamed(accountSecretName, string(raw))
}

func LoadAccount() (*AccountCredential, error) {
	raw, err := loadNamed(accountSecretName)
	if err != nil {
		return nil, err
	}
	var cred AccountCredential
	if err := json.Unmarshal([]byte(raw), &cred); err != nil {
		return nil, ErrNotFound
	}
	if strings.TrimSpace(cred.SiteURL) == "" || (strings.TrimSpace(cred.Username) == "" && strings.TrimSpace(cred.AccessToken) == "") {
		return nil, ErrNotFound
	}
	return &cred, nil
}

func DeleteAccount() error {
	return deleteNamed(accountSecretName)
}

func HasSavedAccount() bool {
	_, err := LoadAccount()
	return err == nil
}

func ValidateRole(role config.KeyRole) error {
	switch role {
	case config.RoleChat, config.RoleImage, config.RoleVideo:
		return nil
	default:
		return fmt.Errorf("不支持的密钥角色: %s", role)
	}
}

// MaskKey 将密钥脱敏展示，日志与界面严禁暴露完整明文密钥。
func MaskKey(key string) string {
	k := strings.TrimSpace(key)
	if len(k) == 0 {
		return ""
	}
	if len(k) <= 10 {
		return k[:2] + "****"
	}
	return k[:6] + "****" + k[len(k)-4:]
}

func SanitizeError(err error, secretKey string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	k := strings.TrimSpace(secretKey)
	if k != "" {
		msg = strings.ReplaceAll(msg, k, MaskKey(k))
	}
	return msg
}
