package browser

import (
	"context"
	"errors"
	"reflect"
	"runtime"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// factory makes this computer's browser, one an App (the tests give their
// own: export_test.go).
type factory struct{ newBrowser func() *client.LocalBrowser }

func factoryOf(a *nui.App) *factory {
	return nui.StateOf(a, "browser.factory", func() *factory { return &factory{newBrowser: client.NewLocalBrowser} })
}

const statusKey = "browser:status"

// tab is an open page of the browser shown.
type tab struct {
	id, title, url string
	local          client.LocalTab // this computer's browser: how to reach the tab
}

type status struct {
	hub            bool   // the browser of a remote Hub's machine
	old            bool   // the remote Hub is older than this: this computer's browser shows instead
	machine        string // the Hub machine's name
	name           string // "Google Chrome"
	missing        bool   // no browser installed
	noDisplay      bool   // the Hub's machine has no screen: the browser has no window
	running        bool
	tabs           []tab
	agents         bool
	controlOverlay bool
	humanLike      bool
	stopped        bool
	mode           string
	extConnected   bool
	extPaired      bool // connected before: asleep now, not lost
	extSilent      bool // paired, and gone for minutes: removed, or Chrome closed
	extOutdated    bool // Chrome runs an older copy until its reload button is pressed
	extDir         string
	extTabs        int
	profile        string
}

// hubBrowser is the source's browser when the source is a remote Hub:
// that machine's, where the agents run.
func hubBrowser(s client.Source) (client.HubBrowser, bool) {
	if s == nil || s.Kind() != "hub" {
		return nil, false
	}
	hb, ok := s.(client.HubBrowser)
	return hb, ok
}

func readStatus(ctx context.Context, src client.Source, local func() *client.LocalBrowser) (status, error) {
	if hb, ok := hubBrowser(src); ok {
		bs, err := hb.BrowserStatus(ctx)
		switch {
		case errors.Is(err, client.ErrOldHub):
			// A Hub from before it shared its browser: today's page.
			st := localStatus(ctx, local)
			st.old = true
			return st, nil
		case err != nil:
			return status{}, err
		}
		mode := bs.Mode
		if mode == "" {
			mode = "dedicated"
		}
		st := status{hub: true, machine: bs.Machine, name: bs.Browser, missing: bs.Missing, noDisplay: bs.NoDisplay,
			running: bs.Running, agents: bs.Agents, controlOverlay: bs.ControlOverlay, humanLike: bs.HumanLike, stopped: bs.Stopped,
			mode: mode, extConnected: bs.ExtensionConnected, extPaired: bs.ExtensionPaired, extSilent: bs.ExtensionSilent, extOutdated: bs.ExtensionOutdated, extDir: bs.ExtensionDir, extTabs: bs.ExtensionTabs, profile: bs.Profile}
		for _, t := range bs.Tabs {
			st.tabs = append(st.tabs, tab{id: t.ID, title: t.Title, url: t.URL})
		}
		return st, nil
	}
	return localStatus(ctx, local), nil
}

func localStatus(ctx context.Context, local func() *client.LocalBrowser) status {
	b := local()
	st := status{
		agents:         b.Settings.AgentsOn(),
		controlOverlay: b.Settings.OverlayOn(),
		humanLike:      b.Settings.HumanLikeOn(),
		stopped:        b.Stopped(),
		mode:           b.Settings.EffectiveMode(),
		extDir:         b.ExtensionDir(),
		extPaired:      b.ExtPaired(),
		profile:        b.Profile(),
	}
	inst, err := b.Installed()
	st.name, st.missing = inst.Name, err != nil
	if v := b.Running(ctx); v != nil {
		st.running = true
		tabs, _ := b.Tabs(ctx)
		for _, t := range tabs {
			st.tabs = append(st.tabs, tab{id: t.ID, title: t.Title, url: t.URL, local: t})
		}
		if st.mode == "extension" {
			st.extConnected = true
			st.extTabs = len(st.tabs)
		}
	}
	st.extSilent = !st.extConnected && b.ExtSilent(ctx)
	st.extOutdated = b.ExtOutdated()
	return st
}

// load is the browser's status, read as p shows.
func load(p *nui.Page) *nui.Loaded[status] {
	local := factoryOf(p.App).newBrowser
	return nui.Load(p, statusKey, func(ctx context.Context, src client.Source) (status, error) { return readStatus(ctx, src, local) })
}

// followed is d's status, told only as it changes.
func followed(d *nui.Loaded[status]) *ui.Memo[status] {
	return ui.NewMemoFunc(d.Value, func(a, b status) bool { return reflect.DeepEqual(a, b) })
}

// stateOf is the browser's state in words and its tone (the one status
// colour table): not installed, connected to Chrome, running, stopped; none while it
// is only not running.
func stateOf(st status) (string, nui.Tone) {
	switch {
	case st.missing:
		return nui.T("Not installed"), nui.ToneGray
	case st.stopped:
		return nui.T("Agent control stopped"), nui.ToneWarn
	case st.mode == "extension" && st.extConnected:
		return nui.T("Connected to Chrome"), nui.ToneOK
	case st.mode == "extension" && st.extSilent:
		return nui.T("Not connected"), nui.ToneWarn
	case st.mode == "extension" && st.extPaired:
		return nui.T("Paired with Chrome"), nui.ToneOK
	case st.running:
		return nui.T("Running"), nui.ToneOK
	}
	return "", nui.ToneGray // not running: agents open it when they need it
}

// Glance is the browser and the Chrome extension as the Extensions page's
// card says them, each in words and tone. Ready is false while they are
// read. Install says the extension is what agents are set to use and is not
// there (never paired, or gone since): Install then leads to the end.
type Glance struct {
	Ready         bool
	Text, ExtText string
	Tone, ExtTone nui.Tone
	Install       bool
}

// Glimpse follows it. It reads the page's own status, which starts nothing.
func Glimpse(p *nui.Page) *ui.Memo[Glance] {
	if noDesktop(p) {
		only := nui.T("Only on a desktop")
		return ui.NewMemo(func() Glance { return Glance{Ready: true, Text: only, ExtText: only} })
	}
	d := load(p)
	return ui.NewMemo(func() Glance {
		v := d.Get()
		if !v.Ready || v.Err != nil {
			return Glance{}
		}
		g := Glance{Ready: true}
		g.Text, g.Tone = stateOf(v.Value)
		g.ExtText, g.ExtTone, g.Install = extStateOf(v.Value)
		return g
	})
}

// canUpdate: Chrome is there and runs an older copy of the extension.
func (st status) canUpdate() bool { return st.mode == "extension" && st.extOutdated && !st.extSilent }

func extStateOf(st status) (text string, tone nui.Tone, install bool) {
	inUse := st.mode == "extension"
	switch {
	case st.missing:
		return nui.T("No browser found"), nui.ToneGray, false
	case st.canUpdate():
		return nui.T("Update available"), nui.ToneWarn, false
	case inUse && st.extConnected:
		return nui.T("Connected"), nui.ToneOK, false
	case inUse && st.extSilent:
		return nui.T("Not connected"), nui.ToneWarn, true
	case inUse && st.extPaired:
		return nui.T("Paired · connects when needed"), nui.ToneOK, false
	case st.extPaired:
		return nui.T("Paired · not in use"), nui.ToneGray, false
	}
	return nui.T("Not paired"), nui.ToneGray, inUse
}

// noDesktop: a phone with no Hub's browser to show.
func noDesktop(p *nui.Page) bool {
	_, remote := hubBrowser(p.App.Backend().Source())
	return (runtime.GOOS == "ios" || runtime.GOOS == "android") && !remote
}

// OpenInstall opens the Chrome extension's install guide.
func OpenInstall(p *nui.Page) {
	hb, remote := hubBrowser(p.App.Backend().Source())
	openInstall(p, remote, hb)
}
