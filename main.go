package main

import (
	"embed"
	"fmt"
	"os"

	"github.com/6606ai/6606codex/internal/config"
	"github.com/6606ai/6606codex/internal/lockpolicy"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

// buildEdition 通过编译参数 -ldflags "-X main.buildEdition=agent" 切换为主站版（main）或 Codex 启动器版（agent）。
var buildEdition = "main"

// appVersion 通过编译参数 -ldflags "-X main.appVersion=1.0.12" 在发版时自动注入。
var appVersion = "1.0.12"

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
	if len(os.Args) >= 2 && os.Args[1] == "--force-clean-system" {
		if err := lockpolicy.ExecuteForceCleanSystemPolicy(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}

	autoStarted := false
	for _, arg := range os.Args[1:] {
		if arg == "--autostart" {
			autoStarted = true
			break
		}
	}

	edition := config.EditionMain
	windowTitle := "6606.ai Codex 管家"
	uniqueID := "ai.6606.codex.manager"
	aboutMsg := "6606.ai 官方原版 Codex 安装、模型自动同步与内置生图生视频助手"
	if buildEdition == string(config.EditionAgent) {
		edition = config.EditionAgent
		windowTitle = "Codex 启动器"
		uniqueID = "ai.6606.codex.launcher"
		aboutMsg = "Codex 启动器：官方原版安装、模型自动同步与内置生图生视频助手"
	}

	app := NewApp(edition, appVersion, autoStarted)
	err := wails.Run(&options.App{
		Title:     windowTitle,
		Width:     1100,
		Height:    770,
		MinWidth:  940,
		MinHeight: 660,
		AssetServer: &assetserver.Options{
			Assets: frontendAssets,
		},
		BackgroundColour: &options.RGBA{R: 246, G: 248, B: 252, A: 1},
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: uniqueID,
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) {
				app.ShowWindow()
			},
		},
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
				Title:   windowTitle,
				Message: aboutMsg,
			},
		},
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "启动桌面程序失败: %v\n", err)
		os.Exit(1)
	}
}
