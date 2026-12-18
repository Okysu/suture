//go:build !linux && !windows && !darwin

package autostart

func SetEnabled(enabled bool) error { return nil }
func IsEnabled() bool               { return false }
