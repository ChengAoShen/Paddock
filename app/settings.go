package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"
)

// Settings are the user's choices, kept in settings.json in the app's
// data directory.
type Settings struct {
	// Source is the data source: "mock", "live" (this machine) or "hub"
	// (a paired Hub, through internal/remote).
	Source string `json:"source"`
	// Hub is the paired Hub's id when Source is "hub".
	Hub string `json:"hub,omitempty"`
	// Theme is "system", "light" or "dark".
	Theme string `json:"theme"`
	// Onboarded is set once the user finished the welcome flow.
	Onboarded bool `json:"onboarded"`
	// PagesChannel is the hot-update channel, "stable" or "beta".
	PagesChannel string `json:"pages_channel"`
	// AutoUpdatePages downloads new page bundles in the background.
	AutoUpdatePages bool `json:"auto_update_pages"`
	// Notifications for approvals, finished tasks, errors and quotas.
	Notify NotifySettings `json:"notify"`
	// Mask is privacy masking of what is sent to vendors.
	Mask bool `json:"mask"`
	// GatewayLAN shares the gateway on the local network.
	GatewayLAN bool `json:"gateway_lan"`
}

// NotifySettings choose which events notify.
type NotifySettings struct {
	Approvals bool `json:"approvals"`
	Done      bool `json:"done"`
	Errors    bool `json:"errors"`
	Quota     bool `json:"quota"`
	Mentions  bool `json:"mentions"`
}

type settingsStore struct {
	mu   sync.Mutex
	s    Settings
	path string
}

var settings = &settingsStore{s: Settings{Source: "mock", Theme: "system", PagesChannel: "stable", AutoUpdatePages: true,
	Notify: NotifySettings{Approvals: true, Done: true, Errors: true, Quota: true, Mentions: true}}}

func (st *settingsStore) load(dir string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.path = filepath.Join(dir, "settings.json")
	if b, err := os.ReadFile(st.path); err == nil {
		_ = json.Unmarshal(b, &st.s)
	}
	if v := os.Getenv("PADDOCK_SOURCE"); v == "mock" || v == "live" {
		st.s.Source = v
	}
	if v := os.Getenv("PADDOCK_THEME"); v == "light" || v == "dark" || v == "system" {
		st.s.Theme = v
	}
	if os.Getenv("PADDOCK_ONBOARDING") == "1" {
		st.s.Onboarded = false
	}
}

func (st *settingsStore) get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s
}

func (st *settingsStore) update(fn func(*Settings)) Settings {
	st.mu.Lock()
	fn(&st.s)
	s := st.s
	path := st.path
	st.mu.Unlock()
	if path != "" {
		if b, err := json.MarshalIndent(s, "", "  "); err == nil {
			_ = os.MkdirAll(filepath.Dir(path), 0o755)
			_ = os.WriteFile(path, b, 0o644)
		}
		SettingsChanged.Broadcast(s)
	}
	return s
}

// applyTheme makes the native UI and the pages follow the setting.
func applyTheme(theme string) {
	switch theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}
