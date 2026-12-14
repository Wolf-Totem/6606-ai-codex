//go:build windows

package secret

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/6606ai/6606codex/internal/config"
	"golang.org/x/sys/windows"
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
	return filepath.Join(dir, "secrets", fmt.Sprintf("%s.dpapi", clean)), nil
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
	raw := []byte(p)
	defer func() {
		for i := range raw {
			raw[i] = 0
		}
	}()

	inBlob := windows.DataBlob{
		Size: uint32(len(raw)),
		Data: &raw[0],
	}
	var outBlob windows.DataBlob
	desc, _ := windows.UTF16PtrFromString("6606Codex-" + name)
	if err := windows.CryptProtectData(&inBlob, desc, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return fmt.Errorf("Windows 系统加密保存凭据失败: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))

	enc := unsafe.Slice(outBlob.Data, outBlob.Size)
	encCopy := make([]byte, len(enc))
	copy(encCopy, enc)

	tmp := dst + ".tmp"
	if err := os.WriteFile(tmp, encCopy, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}

func loadNamed(name string) (string, error) {
	src, err := namedSecretFilePath(name)
	if err != nil {
		return "", err
	}
	enc, err := os.ReadFile(src)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", ErrNotFound
		}
		return "", err
	}
	if len(enc) == 0 {
		return "", ErrNotFound
	}
	inBlob := windows.DataBlob{
		Size: uint32(len(enc)),
		Data: &enc[0],
	}
	var outBlob windows.DataBlob
	if err := windows.CryptUnprotectData(&inBlob, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &outBlob); err != nil {
		return "", fmt.Errorf("Windows 系统解密凭据失败（请确认使用同一 Windows 账户运行）: %w", err)
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(outBlob.Data)))

	plain := unsafe.Slice(outBlob.Data, outBlob.Size)
	res := strings.TrimSpace(string(plain))
	for i := range plain {
		plain[i] = 0
	}
	if res == "" {
		return "", ErrNotFound
	}
	return res, nil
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

// Save 使用 Windows 当前用户 DPAPI 加密落盘，其他账户无法解密。
func Save(role config.KeyRole, plain string) error {
	if err := ValidateRole(role); err != nil {
		return err
	}
	return saveNamed(string(role), plain)
}

// Load 使用 Windows 当前用户 DPAPI 解密密钥。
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
