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

func saveNamed(name, plain string) error {
	p := strings.TrimSpace(plain)
	if p == "" {
		return errors.New("密钥不能为空")
	}
	cmd := exec.Command("/usr/bin/security", "add-generic-password",
		"-a", "item-"+name,
		"-s", keychainServiceName(),
		"-w", p,
		"-U",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("写入 macOS 钥匙串失败: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

func loadNamed(name string) (string, error) {
	// 优先查新账号名，兼容历史 role-<name> 钥匙串项
	candidates := []string{"item-" + name, "role-" + name}
	for _, acct := range candidates {
		cmd := exec.Command("/usr/bin/security", "find-generic-password",
			"-a", acct,
			"-s", keychainServiceName(),
			"-w",
		)
		out, err := cmd.Output()
		if err == nil {
			val := strings.TrimSpace(string(out))
			if val != "" {
				return val, nil
			}
		}
	}
	return "", ErrNotFound
}

func deleteNamed(name string) error {
	for _, acct := range []string{"item-" + name, "role-" + name} {
		_ = exec.Command("/usr/bin/security", "delete-generic-password",
			"-a", acct,
			"-s", keychainServiceName(),
		).Run()
	}
	return nil
}

// Save 使用 macOS 系统钥匙串（Keychain）加密保存密钥。
func Save(role config.KeyRole, plain string) error {
	if err := ValidateRole(role); err != nil {
		return err
	}
	return saveNamed(string(role), plain)
}

// Load 从 macOS 钥匙串读取密钥。
func Load(role config.KeyRole) (string, error) {
	if err := ValidateRole(role); err != nil {
		return "", err
	}
	return loadNamed(string(role))
}

func Delete(role config.KeyRole) error {
	if err := ValidateRole(role); err != nil {
		return err
	}
	return deleteNamed(string(role))
}
