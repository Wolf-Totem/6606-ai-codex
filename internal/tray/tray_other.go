//go:build !windows

package tray

type noopTray struct{}

func Start(cb Callbacks) Controller {
	return &noopTray{}
}

func (n *noopTray) Supported() bool               { return false }
func (n *noopTray) ShowBalloon(title, msg string) {}
func (n *noopTray) Stop()                         {}
