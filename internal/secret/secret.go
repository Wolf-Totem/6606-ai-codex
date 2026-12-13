package secret

import (
	"errors"
	"fmt"
	"strings"

	"github.com/6606ai/6606codex/internal/config"
)

var ErrNotFound = errors.New("未找到已保存的密钥")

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
