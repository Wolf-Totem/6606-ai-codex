//go:build !windows && !darwin

package autostart

func IsEnabled() bool         { return false }
func SetEnabled(_ bool) error { return nil }
