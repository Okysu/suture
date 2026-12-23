package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
)

// Role defines whether this device acts as the primary KVM host (shares its
// mouse/keyboard) or a client (receives input from the host).
type Role string

const (
	RoleHost   Role = "host"
	RoleClient Role = "client"
)

// ScreenPlacement stores a device's position on the 2D virtual topology canvas
// in normalized screen units (1 unit = 1920px reference width, or exact pixel
// coordinates scaled in the topology engine).
type ScreenPlacement struct {
	DeviceID   string  `json:"device_id"`
	DeviceName string  `json:"device_name"`
	OS         string  `json:"os"`
	Width      int     `json:"width"`
	Height     int     `json:"height"`
	X          float64 `json:"x"` // Virtual top-left X (pixels)
	Y          float64 `json:"y"` // Virtual top-left Y (pixels)
}

// KnownPeer stores a previously paired device so a laptop moving between
// environments (e.g. Office Desktop and Home Desktop) automatically reconnects
// by DeviceID even when LAN IPs change via DHCP.
type KnownPeer struct {
	DeviceID    string `json:"device_id"`
	DeviceName  string `json:"device_name"`
	OS          string `json:"os"`
	LastAddr    string `json:"last_addr"`
	AutoConnect bool   `json:"auto_connect"`
}

// Config holds persistent Suture settings.
type Config struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Role       Role   `json:"role"`

	// Network settings
	ListenPort    int    `json:"listen_port"`
	HostAddress   string `json:"host_address"` // Used when Role == RoleClient
	DiscoveryPort int    `json:"discovery_port"`
	AutoDiscover  bool   `json:"auto_discover"`
	RequireTLS    bool   `json:"require_tls"`
	PairingPIN    string `json:"pairing_pin"` // Optional PIN; when non-empty on Host, Clients must match

	// KVM & Screen Virtualization settings
	SwitchDelayMs   int    `json:"switch_delay_ms"`
	CornerDeadzone  int    `json:"corner_deadzone_px"`
	RelativeMouse   bool   `json:"relative_mouse"`
	UnifiedKeyboard bool   `json:"unified_keyboard"` // Route any peer's keyboard to the globally active screen
	LockCursorKey   string `json:"lock_cursor_key"`
	AutoStartEngine bool   `json:"auto_start_engine"`

	// Clipboard & SuperHub settings
	EnableClipboard  bool   `json:"enable_clipboard"`
	LazyTransfer     bool   `json:"lazy_transfer"`
	MaxInlineBytes   int64  `json:"max_inline_bytes"` // Below this size, small text can be eager-synced
	StagingDir       string `json:"staging_dir"`
	AutoCleanStaging bool   `json:"auto_clean_staging"`

	// Clipboard history
	HistoryDays int  `json:"history_days"` // Days kept on disk; 0 keeps all, -1 keeps it in memory only
	MaskSecrets bool `json:"mask_secrets"` // Hide likely passwords in the list

	// Shortcuts, written as "alt+shift+v"; "mod" is Command on macOS and Ctrl elsewhere
	OpenShortcut   string `json:"open_shortcut"`   // System-wide: opens the quick history window
	LocateShortcut string `json:"locate_shortcut"` // In the app: shows a result in the timeline

	// UI settings
	Theme            string `json:"theme"` // "system", "light" or "dark"; empty follows DarkTheme
	DarkTheme        bool   `json:"dark_theme"`
	DevicePanelOpen  bool   `json:"device_panel_open"`
	Language         string `json:"language"` // "", "zh-Hans", "en"
	MinimizeToTray   bool   `json:"minimize_to_tray"`
	AutoStartOnLogin bool   `json:"auto_start_on_login"`
	AutoUpdate       bool   `json:"auto_update"` // Download and install new versions in the background

	// Saved screen topology & paired peers (supports multi-environment Office/Home)
	Screens    []ScreenPlacement `json:"screens"`
	KnownPeers []KnownPeer       `json:"known_peers"`
}

// DefaultConfig creates a sensible default configuration for the current host.
func DefaultConfig() *Config {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "Suture-" + runtime.GOOS
	}

	return &Config{
		DeviceID:         generateDeviceID(),
		DeviceName:       hostname,
		Role:             RoleHost,
		ListenPort:       24800,
		HostAddress:      "",
		DiscoveryPort:    24801,
		AutoDiscover:     true,
		RequireTLS:       true,
		SwitchDelayMs:    0,
		CornerDeadzone:   24,
		RelativeMouse:    false,
		UnifiedKeyboard:  true,
		LockCursorKey:    "ScrollLock",
		AutoStartEngine:  true,
		EnableClipboard:  true,
		LazyTransfer:     true,
		MaxInlineBytes:   64 * 1024, // 64 KiB inline threshold for instant tiny text; images/files always lazy
		StagingDir:       defaultStagingDir(),
		AutoCleanStaging: true,
		DarkTheme:        false,
		Language:         "",
		MinimizeToTray:   true,
		HistoryDays:      30,
		MaskSecrets:      true,
		OpenShortcut:     "alt+shift+v",
		LocateShortcut:   "mod+l",
		DevicePanelOpen:  true,
		// macOS ties the input permissions to the exact build unless it is
		// signed with a certificate: there, updating is the user's call.
		AutoUpdate: runtime.GOOS != "darwin",
	}
}

func generateDeviceID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func defaultStagingDir() string {
	cacheDir, err := os.UserCacheDir()
	if err != nil || cacheDir == "" {
		cacheDir = os.TempDir()
	}
	return filepath.Join(cacheDir, "suture", "staging")
}

// ConfigDir returns the OS-appropriate config directory for Suture.
func ConfigDir() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "suture")
}

// ConfigPath returns the full path to Suture's JSON config file.
func ConfigPath() string {
	return filepath.Join(ConfigDir(), "config.json")
}

// Load reads config from disk, or returns DefaultConfig if it does not exist.
func Load(path string) (*Config, error) {
	if path == "" {
		path = ConfigPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			cfg := DefaultConfig()
			cfg.Theme = "system"
			_ = Save(path, cfg)
			return cfg, nil
		}
		return nil, err
	}
	cfg := DefaultConfig()
	if err := json.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	if cfg.DeviceID == "" {
		cfg.DeviceID = generateDeviceID()
	}
	if cfg.StagingDir == "" {
		cfg.StagingDir = defaultStagingDir()
	}
	if cfg.ListenPort <= 0 {
		cfg.ListenPort = 24800
	}
	if cfg.DiscoveryPort <= 0 {
		cfg.DiscoveryPort = 24801
	}
	return cfg, nil
}

// Save writes config atomically to disk.
func Save(path string, cfg *Config) error {
	if path == "" {
		path = ConfigPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
