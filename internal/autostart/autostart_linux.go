//go:build linux

package autostart

import (
	"fmt"
	"os"
	"path/filepath"
)

func desktopFilePath() (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfgDir, "autostart", "suture.desktop"), nil
}

// SetEnabled enables or disables launching Suture at Linux desktop login via XDG Autostart.
func SetEnabled(enabled bool) error {
	path, err := desktopFilePath()
	if err != nil {
		return err
	}
	if !enabled {
		err := os.Remove(path)
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=Suture
Comment=Cross-OS KVM, Lazy Clipboard & SuperHub
Exec="%s"
Terminal=false
X-GNOME-Autostart-enabled=true
`, exe)
	return os.WriteFile(path, []byte(content), 0o644)
}

// IsEnabled reports whether Suture's XDG autostart desktop entry exists.
func IsEnabled() bool {
	path, err := desktopFilePath()
	if err != nil {
		return false
	}
	_, err = os.Stat(path)
	return err == nil
}
