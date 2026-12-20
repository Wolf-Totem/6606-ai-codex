package installer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/6606ai/6606codex/internal/config"
)

// InstalledCodexItem 描述本机检测到的每一个 Codex 安装实例（含官方版、第三方魔改版、历史运行库与 CLI 版）。
type InstalledCodexItem struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	Kind       string `json:"kind"` // 微软商店官方版 / 其他版本或运行库 / 传统桌面安装版 / 命令行 CLI 版 / macOS 应用
	Identifier string `json:"identifier"`
	Location   string `json:"location"`
	IsOfficial bool   `json:"is_official"`
}

// UninstallReport 汇总卸载结果与剩余项检测，确保结果完全透明真实。
type UninstallReport struct {
	RemovedItems []string             `json:"removed_items"`
	Warnings     []string             `json:"warnings"`
	Remaining    []InstalledCodexItem `json:"remaining"`
}

// removeAllWithRetry 在 Windows 下为刚退出的进程留出句柄释放时间（如 sqlite\codex.db），避免瞬间删除报占用错误。
func removeAllWithRetry(path string, attempts int, delay time.Duration) error {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 0; i < attempts; i++ {
		lastErr = os.RemoveAll(path)
		if lastErr == nil {
			return nil
		}
		if _, serr := os.Stat(path); os.IsNotExist(serr) {
			return nil
		}
		if i+1 < attempts && delay > 0 {
			time.Sleep(delay)
		}
	}
	return lastErr
}

// CleanUserCodexData 在深度清理模式下清空 ~/.codex 内的旧配置与缓存，
// 但严格保留本软件的加密密钥目录（6606codex 与 agent-*），避免用户重新登录配置密钥。
func CleanUserCodexData(deepClean bool) (removed []string, warnings []string) {
	if !deepClean {
		return nil, nil
	}
	codexHome, err := config.CodexHomeDir()
	if err != nil || codexHome == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(codexHome)
	if err != nil {
		return nil, nil
	}

	// 先将原 config.toml 备份到系统临时目录，防止误操作后悔
	cfgPath := filepath.Join(codexHome, "config.toml")
	if b, rerr := os.ReadFile(cfgPath); rerr == nil && len(b) > 0 {
		bak := filepath.Join(os.TempDir(), "codex-config-backup-"+time.Now().Format("20060102-150405")+".toml")
		if os.WriteFile(bak, b, 0o600) == nil {
			removed = append(removed, "已备份旧配置到: "+bak)
		}
	}

	cleanedCount := 0
	type pendingEntry struct {
		name string
		path string
	}
	var retryLater []pendingEntry
	for _, e := range entries {
		name := e.Name()
		low := strings.ToLower(name)
		// 严格保留本管家/启动器的加密配置与密钥目录
		if low == "6606codex" || strings.HasPrefix(low, "agent-") {
			continue
		}
		p := filepath.Join(codexHome, name)
		if err := removeAllWithRetry(p, 5, 350*time.Millisecond); err != nil {
			retryLater = append(retryLater, pendingEntry{name: name, path: p})
		} else {
			cleanedCount++
		}
	}
	// 对首次因数据库/文件句柄尚未释放而失败的目录，短暂等待后再补清一次
	if len(retryLater) > 0 {
		time.Sleep(900 * time.Millisecond)
		for _, item := range retryLater {
			if err := removeAllWithRetry(item.path, 4, 450*time.Millisecond); err != nil {
				warnings = append(warnings, fmt.Sprintf("未能清理 %s（可能仍被系统或终端占用，可稍后关闭相关终端再重试）: %v", item.name, err))
			} else {
				cleanedCount++
			}
		}
	}
	if cleanedCount > 0 {
		removed = append(removed, fmt.Sprintf("已深度清理 %s 中的 %d 项旧配置与缓存（已保留本软件加密密钥）", codexHome, cleanedCount))
	}
	return removed, warnings
}
