//go:build darwin

package secret

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/6606ai/6606codex/internal/config"
)

func keychainServiceName() string {
	dir, err := config.StateDir()
	if err != nil || strings.HasSuffix(dir, "6606codex") {
		return "ai.6606.codex"
	}
	sum := sha1.Sum([]byte(dir))
	return "codex.agent." + hex.EncodeToString(sum[:6])
}

func keychainAccount(role config.KeyRole) string {
	return "role-" + string(role)
}

// Save 使用 macOS 系统钥匙串（Keychain）加密保存密钥。
func Save(role config.KeyRole, plain string) error {
	if err := ValidateRole(role); err != nil {
		return err
	}
	p := strings.TrimSpace(plain)
	if p == "" {
		return errors.New("密钥不能为空")
	}
	cmd := exec.Command("/usr/bin/security", "add-generic-password",
		"-a", keychainAccount(role),
		"-s", keychainServiceName(),
		"-w", p,
		"-U",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("写入 macOS 钥匙串失败: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// Load 从 macOS 钥匙串读取密钥。
func Load(role config.KeyRole) (string, error) {
	if err := ValidateRole(role); err != nil {
		return "", err
	}
	cmd := exec.Command("/usr/bin/security", "find-generic-password",
		"-a", keychainAccount(role),
		"-s", keychainServiceName(),
		"-w",
	)
	out, err := cmd.Output()
	if err != nil {
		return "", ErrNotFound
	}
	val := strings.TrimSpace(string(out))
	if val == "" {
		return "", ErrNotFound
	}
	return val, nil
}

func Delete(role config.KeyRole) error {
	if err := ValidateRole(role); err != nil {
		return err
	}
	_ = exec.Command("/usr/bin/security", "delete-generic-password",
		"-a", keychainAccount(role),
		"-s", keychainServiceName(),
	).Run()
	return nil
}
