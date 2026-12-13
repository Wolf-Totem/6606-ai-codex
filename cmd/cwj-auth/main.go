package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/6606ai/6606codex/internal/config"
	"github.com/6606ai/6606codex/internal/secret"
)

// cwj-auth 由 Codex 的 [model_providers.<id>.auth] 调用。
// 必须严格只将 Bearer 密钥输出到 stdout，错误信息输出到 stderr。
func main() {
	roleFlag := flag.String("role", "chat", "密钥角色: chat / image / video")
	stateDirFlag := flag.String("state-dir", "", "可选：指定版本独立的状态目录（Codex 启动器隔离使用）")
	flag.Parse()

	if strings.TrimSpace(*stateDirFlag) != "" {
		config.SetStateDirOverride(*stateDirFlag)
	}

	role := config.KeyRole(strings.TrimSpace(*roleFlag))
	key, err := secret.Load(role)
	if err != nil {
		fmt.Fprintf(os.Stderr, "未找到 %s 密钥，请先打开管家软件完成登录或填写密钥。\n", role)
		os.Exit(1)
	}
	fmt.Fprint(os.Stdout, strings.TrimSpace(key))
}
