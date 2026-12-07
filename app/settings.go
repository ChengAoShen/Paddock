package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/egoist/mygo"

	"paddock/app/nui"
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
	// Accent is the accent color (#rrggbb): the design's blue by default.
	Accent string `json:"accent,omitempty"`
	// Language is "zh" or "en"; empty follows the system.
	Language string `json:"language,omitempty"`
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
	// saved is what settings.json holds, so an update that changes
	// nothing writes nothing (CONCEPTS.md §13.5).
	saved []byte
}

var settings = &settingsStore{s: Settings{Source: "mock", Theme: "system", PagesChannel: "stable", AutoUpdatePages: true,
	Notify: NotifySettings{Approvals: true, Done: true, Errors: true, Quota: true, Mentions: true}}}

func (st *settingsStore) load(dir string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.path = filepath.Join(dir, "settings.json")
	if b, err := os.ReadFile(st.path); err == nil {
		_ = json.Unmarshal(b, &st.s)
		st.saved = b
	}
	// A first launch on a desktop opens this machine's real workspace; the
	// sample one is chosen in onboarding ("Look around first") or by
	// PADDOCK_SOURCE=mock. A phone shows the sample until it pairs.
	if st.saved == nil && !isPhone() {
		st.s.Source = "live"
	}
	if v := os.Getenv("PADDOCK_SOURCE"); (v == "mock" && sampleAllowed()) || v == "live" {
		st.s.Source = v
	}
	// A release build has no sample workspace: whatever chose it before
	// opens this machine (a desktop) or the paired Hub (a phone).
	if st.s.Source == "mock" && !sampleAllowed() {
		st.s.Source = defaultSource()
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
	old := st.s
	fn(&st.s)
	s := st.s
	path := st.path
	var write []byte
	if b, err := json.MarshalIndent(s, "", "  "); err == nil && path != "" && !bytes.Equal(b, st.saved) {
		write, st.saved = b, b
	}
	st.mu.Unlock()
	if write != nil {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, write, 0o644)
	}
	if path != "" && s != old {
		SettingsChanged.Broadcast(s)
		nativeNotify(nui.Event{Kind: nui.EventSettings})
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

// sampleAllowed tells whether this build offers the sample workspace:
// development builds do, release builds (mygo build) do not.
func sampleAllowed() bool { return mygo.IsDev() }

// defaultSource is where a workspace comes from when nothing else is
// chosen: the sample in development, else this machine on a desktop and
// the paired Hub on a phone.
func defaultSource() string {
	switch {
	case sampleAllowed():
		return "mock"
	case isPhone():
		return "hub"
	}
	return "live"
}
