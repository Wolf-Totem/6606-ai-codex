package main

import (
	"context"
	"fmt"
	"os"

	"github.com/6606ai/6606codex/internal/mcpserver"
)

func main() {
	srv := mcpserver.New(os.Stdin, os.Stdout)
	if err := srv.Serve(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "cwj-media-mcp 运行结束: %v\n", err)
		os.Exit(1)
	}
}
