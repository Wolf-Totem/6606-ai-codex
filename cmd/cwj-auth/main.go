package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/6606ai/6606codex/internal/config"
	"github.com/6606ai/6606codex/internal/secret"
)

// cwj-auth 由 Codex 的 [model_providers.cwj6606.auth] 调用。
// 必须严格只将 Bearer 密钥输出到 stdout，错误信息输出到 stderr。
func main() {
	roleFlag := flag.String("role", "chat", "密钥角色: chat / image / video")
	flag.Parse()

	role := config.KeyRole(strings.TrimSpace(*roleFlag))
	key, err := secret.Load(role)
	if err != nil {
		fmt.Fprintf(os.Stderr, "未找到 6606 %s 密钥，请先打开「6606 Codex 专属管家」完成登录或填写密钥。\n", role)
		os.Exit(1)
	}
	// Codex 会读取 stdout 作为 Bearer Token，严禁附带其他字符。
	fmt.Fprint(os.Stdout, strings.TrimSpace(key))
}
