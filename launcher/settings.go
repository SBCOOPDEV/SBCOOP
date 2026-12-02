package main

// Launcher settings, kept in %LOCALAPPDATA%\SB COOP\settings.json.

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type relaySettings struct {
	Mode     string `json:"mode"` // host, join or solo
	IP       string `json:"ip"`
	Port     int    `json:"port"`
	Password string `json:"password"`
	Name     string `json:"name"`
	Copy     string `json:"copy"` // A or B
	Ghosts   int    `json:"ghosts"`
}

type appSettings struct {
	GameDir   string        `json:"gameDir"`
	Channel   string        `json:"channel"` // stable or beta
	AutoCheck bool          `json:"autoCheck"`
	Relay     relaySettings `json:"relay"`
}

func defaultAppSettings() appSettings {
	return appSettings{
		Channel: "stable", AutoCheck: true,
		Relay: relaySettings{Mode: "host", Port: 7777, Name: defaultName(), Copy: "A", Ghosts: 3},
	}
}

// Keeps every value in its allowed range.
func (s *appSettings) clean() {
	d := defaultAppSettings()
	if s.Channel != "beta" {
		s.Channel = "stable"
	}
	switch s.Relay.Mode {
	case "host", "join", "solo":
	default:
		s.Relay.Mode = d.Relay.Mode
	}
	if s.Relay.Port < 1024 || s.Relay.Port > 65535 {
		s.Relay.Port = d.Relay.Port
	}
	if s.Relay.Copy != "B" {
		s.Relay.Copy = "A"
	}
	if s.Relay.Ghosts < 1 || s.Relay.Ghosts > maxGhosts {
		s.Relay.Ghosts = d.Relay.Ghosts
	}
	if len(s.Relay.Name) > 32 || (s.Relay.Name != "" && !validLine(s.Relay.Name)) {
		s.Relay.Name = d.Relay.Name
	}
	if len(s.Relay.IP) > 255 {
		s.Relay.IP = ""
	}
	if len(s.Relay.Password) > 256 {
		s.Relay.Password = ""
	}
}

func settingsPath(dataDir string) string { return filepath.Join(dataDir, "settings.json") }

func loadAppSettings(dataDir string) appSettings {
	s := defaultAppSettings()
	if data, err := os.ReadFile(settingsPath(dataDir)); err == nil {
		json.Unmarshal(data, &s)
	}
	s.clean()
	return s
}

func saveAppSettings(dataDir string, s appSettings) error {
	s.clean()
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(s, "", "  ")
	tmp := settingsPath(dataDir) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, settingsPath(dataDir))
}
