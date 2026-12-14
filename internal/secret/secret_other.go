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

func namedSecretFilePath(name string) (string, error) {
	clean := strings.TrimSpace(name)
	if clean == "" || strings.ContainsAny(clean, `/\:.`) {
		return "", fmt.Errorf("非法的密钥标识: %s", name)
	}
	dir, err := config.StateDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "secrets", fmt.Sprintf("%s.key", clean)), nil
}

func saveNamed(name, plain string) error {
	p := strings.TrimSpace(plain)
	if p == "" {
		return errors.New("密钥不能为空")
	}
	dst, err := namedSecretFilePath(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	return os.WriteFile(dst, []byte(p), 0o600)
}

func loadNamed(name string) (string, error) {
	src, err := namedSecretFilePath(name)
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

func deleteNamed(name string) error {
	src, err := namedSecretFilePath(name)
	if err != nil {
		return err
	}
	if err := os.Remove(src); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func Save(role config.KeyRole, plain string) error {
	if err := ValidateRole(role); err != nil {
		return err
	}
	return saveNamed(string(role), plain)
}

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
