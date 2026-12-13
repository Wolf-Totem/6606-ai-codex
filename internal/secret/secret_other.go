//go:build !windows && !darwin

package secret

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/6606ai/6606codex/internal/config"
)

func secretFilePath(role config.KeyRole) (string, error) {
	if err := ValidateRole(role); err != nil {
		return "", err
	}
	dir, err := config.StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "secrets", fmt.Sprintf("%s.key", role)), nil
}

func Save(role config.KeyRole, plain string) error {
	p := strings.TrimSpace(plain)
	if p == "" {
		return errors.New("密钥不能为空")
	}
	dst, err := secretFilePath(role)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	return os.WriteFile(dst, []byte(p), 0o600)
}

func Load(role config.KeyRole) (string, error) {
	src, err := secretFilePath(role)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(src)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", err
	}
	val := strings.TrimSpace(string(b))
	if val == "" {
		return "", ErrNotFound
	}
	return val, nil
}

func Delete(role config.KeyRole) error {
	src, err := secretFilePath(role)
	if err != nil {
		return err
	}
	if err := os.Remove(src); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
