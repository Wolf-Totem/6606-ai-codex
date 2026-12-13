package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/6606ai/6606codex/internal/config"
	"github.com/6606ai/6606codex/internal/mcpserver"
)

func main() {
	stateDirFlag := flag.String("state-dir", "", "可选：指定版本独立的状态目录（Codex 启动器隔离使用）")
	flag.Parse()

	if strings.TrimSpace(*stateDirFlag) != "" {
		config.SetStateDirOverride(*stateDirFlag)
	}

	srv := mcpserver.New(os.Stdin, os.Stdout)
	if err := srv.Serve(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "media-mcp 运行结束: %v\n", err)
		os.Exit(1)
	}
}
