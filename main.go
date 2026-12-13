package main

import (
	"embed"
	"fmt"
	"os"

	"github.com/6606ai/6606codex/internal/lockpolicy"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var frontendAssets embed.FS

func main() {
	// 提权子命令模式：由普通权限 GUI 在需要写入系统锁定目录时拉起，执行完立即退出。
	if len(os.Args) >= 3 && os.Args[1] == "--apply-system" {
		if err := lockpolicy.ExecuteSystemApplyPlan(os.Args[2]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) >= 2 && os.Args[1] == "--unlock-system" {
		if err := lockpolicy.ExecuteSystemUnlock(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	app := NewApp()
	err := wails.Run(&options.App{
		Title:     "6606 Codex 专属管家",
		Width:     1080,
		Height:    760,
		MinWidth:  920,
		MinHeight: 660,
		AssetServer: &assetserver.Options{
			Assets: frontendAssets,
		},
		BackgroundColour: &options.RGBA{R: 246, G: 248, B: 252, A: 1},
		OnStartup:        app.startup,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
			DisableWindowIcon:    false,
		},
		Mac: &mac.Options{
			TitleBar: mac.TitleBarDefault(),
			About: &mac.AboutInfo{
				Title:   "6606 Codex 专属管家",
				Message: "6606.ai 官方原版 Codex 安装、系统级防切走锁定与内置生图生视频助手",
			},
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "启动 6606 Codex 专属管家失败: %v\n", err)
		os.Exit(1)
	}
}
