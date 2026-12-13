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
	// Notifications for approvals, finished tasks, errors and quotas.
	Notify NotifySettings `json:"notify"`
	// Accent is the accent color (#rrggbb): the design's blue by default.
	Accent string `json:"accent,omitempty"`
	// Language is "zh" or "en"; empty follows the system.
	Language string `json:"language,omitempty"`
	// WorkingEnter is what Enter does with a message while the agent
	// works: "steer", or empty to queue it.
	WorkingEnter string `json:"working_enter,omitempty"`
	// HomeAsStart opens /home (Overview) as the start page instead of /board.
	HomeAsStart bool `json:"home_as_start,omitempty"`
	// HomeWidgets stores the customized Overview widget list ("running:medium,...").
	HomeWidgets string `json:"home_widgets,omitempty"`
	// HomeGrid is the Overview's arranged grid (nui.GridLayout as JSON).
	HomeGrid string `json:"home_grid,omitempty"`
	// Overview is the Overview's widget grid (nui.OverviewLayout).
	Overview *nui.OverviewLayout `json:"overview,omitempty"`
	// NavLayout is the sidebar's arrangement (nui.NavLayout as JSON).
	NavLayout string `json:"nav_layout,omitempty"`
	// PairButtonOff hides the top bar's Pair your phone button once paired.
	PairButtonOff bool `json:"pair_button_off,omitempty"`
	// TurnsOpen shows all work in finished turns instead of folding them.
	TurnsOpen bool `json:"turns_open,omitempty"`
	// NodeOf is the paired Hub (its id) this computer also runs agents
	// for, as one of its nodes (thisnode.go): the node starts at launch
	// while the source is that Hub.
	NodeOf string `json:"node_of,omitempty"`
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
	// nothing writes nothing (docs/archive/CONCEPTS-愿景-2026-11.md §13.5).
	saved []byte
	// layoutSaved is what layout.json holds (savedLayout).
	layoutSaved []byte
}

// savedLayout is layout.json beside settings.json: the sidebar's and the
// Overview's arrangements as this build writes them. An older build (one
// before the version 2 sidebar and the Overview grid) does not know
// these keys and drops them when it saves settings.json, or writes a
// version 1 sidebar there; it never touches layout.json, so a later
// launch of this build takes them back from it (restoreLayout).
type savedLayout struct {
	NavLayout string              `json:"nav_layout,omitempty"`
	Overview  *nui.OverviewLayout `json:"overview,omitempty"`
}

// navV2 says whether a stored sidebar arrangement is this build's
// (version 2 or later).
func navV2(stored string) bool {
	var v struct {
		V int `json:"v"`
	}
	return stored != "" && json.Unmarshal([]byte(stored), &v) == nil && v.V >= 2
}

// restoreLayout puts back what an older build dropped or overwrote: a
// version 2 sidebar where settings.json has none or a version 1 one, an
// Overview grid where it has none. What this build changed itself is in
// both files alike, so it is left alone.
func restoreLayout(s *Settings, l savedLayout) {
	if navV2(l.NavLayout) && !navV2(s.NavLayout) {
		s.NavLayout = l.NavLayout
	}
	if s.Overview == nil && l.Overview != nil {
		s.Overview = l.Overview
	}
}

var settings = &settingsStore{s: Settings{Source: "mock", Theme: "system",
	Notify: NotifySettings{Approvals: true, Done: true, Errors: true, Quota: true, Mentions: true}}}

func (st *settingsStore) load(dir string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.path = filepath.Join(dir, "settings.json")
	if b, err := os.ReadFile(st.path); err == nil {
		_ = json.Unmarshal(b, &st.s)
		st.saved = b
	}
	if b, err := os.ReadFile(filepath.Join(dir, "layout.json")); err == nil {
		var l savedLayout
		if json.Unmarshal(b, &l) == nil {
			restoreLayout(&st.s, l)
		}
		st.layoutSaved = b
	}
	// A first launch on a desktop opens this machine's real workspace; the
	// sample one is chosen in onboarding ("Look around first") or by
	// PADDOCK_SOURCE=mock. A phone shows the sample until it pairs.
	if st.saved == nil {
		st.s.Source = "live"
		if isPhone() {
			st.s.Source = defaultSource()
		}
	}
	if v := os.Getenv("PADDOCK_SOURCE"); (v == "mock" && sampleAllowed()) || v == "live" {
		st.s.Source = v
	}
	// A release build has the sample workspace only on a phone that has
	// not paired with a Hub (for a look around, App Review's included):
	// elsewhere whatever chose it before opens this machine (a desktop)
	// or the paired Hub (a phone).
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
	var write, writeLayout []byte
	if b, err := json.MarshalIndent(s, "", "  "); err == nil && path != "" && !bytes.Equal(b, st.saved) {
		write, st.saved = b, b
	}
	if b, err := json.MarshalIndent(savedLayout{s.NavLayout, s.Overview}, "", "  "); err == nil && path != "" && !bytes.Equal(b, st.layoutSaved) {
		writeLayout, st.layoutSaved = b, b
	}
	st.mu.Unlock()
	if write != nil || writeLayout != nil {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
	}
	if write != nil {
		_ = os.WriteFile(path, write, 0o644)
	}
	if writeLayout != nil {
		_ = os.WriteFile(filepath.Join(filepath.Dir(path), "layout.json"), writeLayout, 0o644)
	}
	if path != "" && s != old {
		nativeNotify(nui.Event{Kind: nui.EventSettings})
	}
	return s
}

// applyTheme makes the windows follow the setting.
func applyTheme(theme string) {
	switch theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
	if phone != nil {
		for _, w := range phone.wins {
			w.Invalidate()
		}
	}
}

// sampleAllowed tells whether the sample workspace is offered:
// development builds always; release builds (mygo build) only on a phone
// that has not paired with a Hub ("Look around first", so that one can
// try the app, App Review included, without a Hub). Pairing takes the
// offer away; forgetting the last Hub brings it back. A desktop release
// build has no sample.
func sampleAllowed() bool { return mygo.IsDev() || isPhone() && !hubPaired() }

// hubPaired tells whether this device has paired with a Hub.
func hubPaired() bool {
	if link.dir == "" {
		return false
	}
	recs, err := link.hubs().List()
	return err == nil && len(recs) > 0
}

// defaultSource is where a workspace comes from when nothing else is
// chosen: the sample in development, else this machine on a desktop and
// the paired Hub on a phone (the empty workspace until it pairs; the
// sample is chosen, never a default, in a release build).
func defaultSource() string {
	switch {
	case mygo.IsDev():
		return "mock"
	case isPhone():
		return "hub"
	}
	return "live"
}
