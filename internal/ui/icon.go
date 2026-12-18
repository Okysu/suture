package ui

import _ "embed"

//go:embed assets/icon_256.png
var embeddedAppIcon []byte

//go:embed assets/icon_32.png
var embeddedTrayIcon []byte

// AppIconPNG returns the embedded 256x256 rounded Suture App icon PNG.
func AppIconPNG() []byte {
	return embeddedAppIcon
}

// TrayIconPNG returns the embedded 32x32 rounded Suture system tray icon PNG.
func TrayIconPNG() []byte {
	return embeddedTrayIcon
}
