package tray

// Callbacks 定义右下角系统托盘图标的交互回调。
type Callbacks struct {
	Tooltip        string
	OnShow         func()
	OnLaunchCodex  func()
	OnRestartCodex func()
	OnQuit         func()
}

// Controller 控制托盘图标生命周期与气泡提示。
type Controller interface {
	Supported() bool
	ShowBalloon(title, message string)
	Stop()
}
