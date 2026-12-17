package kvhost

// Settings, paths and logging shared by both executables. One JSON file,
// sectioned by binary: fields this binary does not touch are preserved.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unicode/utf16"
)

// Settings is the on-disk shape of settings.json.
type Settings struct {
	PackageRoot          string `json:"package_root"`
	Port                 int    `json:"port"`
	Language             string `json:"language"`
	CloseAction          string `json:"close_action"`
	HardwareAcceleration bool   `json:"hardware_acceleration"`

	// kvmemdesktop (WebView2 shell) window state
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Maximized bool `json:"maximized"`

	// kvmempanel (native window) state
	PanelWidth     int  `json:"panel_width"`
	PanelHeight    int  `json:"panel_height"`
	PanelX         int  `json:"panel_x"`
	PanelY         int  `json:"panel_y"`
	PanelMaximized bool `json:"panel_maximized"`
	CloseToTray    bool `json:"close_to_tray"`
	StartHidden    bool `json:"start_hidden"`
	CustomChrome   bool `json:"custom_chrome"`
	TrayHintShown  bool `json:"tray_hint_shown"`
}

func DefaultSettings() Settings {
	return Settings{
		Port:                 18199,
		Language:             "zh-CN",
		CloseAction:          "ask",
		HardwareAcceleration: false,
		Width:                1440,
		Height:               900,
		PanelWidth:           1280,
		PanelHeight:          820,
		CloseToTray:          true,
		StartHidden:          false,
		CustomChrome:         true,
	}
}

func AppDataDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = ExecutableDir()
	}
	if base == "" {
		base = "."
	}
	return filepath.Join(base, "KVMemDesktop")
}

func SettingsPath() string   { return filepath.Join(AppDataDir(), "settings.json") }
func WebviewDataDir() string { return filepath.Join(AppDataDir(), "WebView2") }
func ConsoleLogPath() string { return filepath.Join(AppDataDir(), "console.log") }
func DesktopLogPath() string { return filepath.Join(AppDataDir(), "desktop.log") }
func PanelLogPath() string   { return filepath.Join(AppDataDir(), "panel.log") }

// ReadTextFile tolerates the byte order marks editors add: Notepad saves
// UTF-8 with a BOM and Windows PowerShell can write UTF-16.
func ReadTextFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		units := make([]uint16, 0, len(data)/2)
		for i := 2; i+1 < len(data); i += 2 {
			units = append(units, uint16(data[i])|uint16(data[i+1])<<8)
		}
		return []byte(string(utf16.Decode(units))), nil
	}
	if len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF {
		return data[3:], nil
	}
	return data, nil
}

func LoadSettings() Settings {
	s := DefaultSettings()
	data, err := ReadTextFile(SettingsPath())
	if err != nil {
		return s
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return DefaultSettings()
	}
	if s.Port < 1 || s.Port > 65535 {
		s.Port = 18199
	}
	if s.Language != "en" {
		s.Language = "zh-CN"
	}
	switch s.CloseAction {
	case "ask", "keep", "stop":
	default:
		s.CloseAction = "ask"
	}
	if s.Width < 640 || s.Height < 480 {
		s.Width, s.Height = 1440, 900
	}
	if s.PanelWidth < 640 || s.PanelHeight < 480 {
		s.PanelWidth, s.PanelHeight = 1280, 820
	}
	return s
}

func SaveSettings(s Settings) error {
	if err := os.MkdirAll(AppDataDir(), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(SettingsPath(), data, 0o644)
}

// LogTo appends one line to a log file. Failures are silent: logging must
// never be the reason the UI fails.
func LogTo(path, format string, args ...any) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer file.Close()
	fmt.Fprintf(file, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

func FileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func DirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
