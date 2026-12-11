package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"

	"paddock/app/nui"
)

// The native UI's abilities for the lists' pages and the frame: web views
// in the window (HTML and PDF deliverables), saving files, the frame's
// memory between launches, pairing, and the app's own update.

// NewWebView makes a web view on the desktop window or active phone window for
// a file of the app's origin (/_files/…): untrusted for an agent's HTML, which
// then calls nothing of the app.
func (nuiBackend) NewWebView(url string, untrusted bool) (nui.WebPane, error) {
	var win *mygo.Window
	switch {
	case desktop != nil && desktop.win != nil:
		win = desktop.win
	case phone != nil:
		win = phone.activeWindow()
	}
	if win == nil {
		return nil, errors.New("web views need an active app window")
	}
	return win.NewWebView(mygo.WebViewOptions{URL: url, Page: mygo.PageOptions{Untrusted: untrusted},
		BackgroundColor: "light-dark(#ffffff, #1e1e21)"})
}

// SaveFile saves data to a file the person chooses (the save dialog, the
// phone's picker); "" when canceled.
func (nuiBackend) SaveFile(name string, data []byte) (string, error) {
	dir, err := os.MkdirTemp("", "paddock-save-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	name = filepath.Base(strings.ReplaceAll(name, string(filepath.Separator), "-"))
	if name == "." || name == "" {
		name = "file"
	}
	tmp := filepath.Join(dir, name)
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	return mygo.Dialog.SaveCopy(tmp, name)
}

// SaveFileCopy saves a copy of a file already on this device where the
// person chooses; "" when canceled.
func (nuiBackend) SaveFileCopy(path, name string) (string, error) {
	return mygo.Dialog.SaveCopy(path, name)
}

// OpenPath opens a file on this device with the system's app for it.
func (nuiBackend) OpenPath(path string) error { return mygo.Shell.OpenPath(path) }

// Reveal shows path selected in Finder, Explorer or the desktop's file
// manager (one that cannot select it opens its folder).
func (nuiBackend) Reveal(path string) { mygo.Shell.ShowItemInFolder(path) }

// uiStatePath is the native UI's own small file beside settings.json.
func uiStatePath() string {
	p := settings.path
	if p == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(p), "nui-state.json")
}

func (nuiBackend) LoadUIState() []byte {
	p := uiStatePath()
	if p == "" {
		return nil
	}
	b, _ := os.ReadFile(p)
	return b
}

func (nuiBackend) SaveUIState(b []byte) error {
	p := uiStatePath()
	if p == "" {
		return nil
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// ScanPairingCode opens the phone's camera; a code that pairs switches
// the source to the Hub, which the native UI hears as EventSource.
func (nuiBackend) ScanPairingCode() error { return shell.ScanPairingCode() }

// PairWith pairs with an offer pasted from `paddock pair`.
func (nuiBackend) PairWith(offer string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	h, err := link.pair(ctx, offer, true)
	if err != nil {
		return "", err
	}
	if phone != nil {
		phone.paired(h.Name)
	}
	return h.Name, nil
}

var _ nui.HubJoiner = nuiBackend{}

// JoinHub pairs with an offer of a Hub this computer just set up, and
// stays on the source it has (Devices › Set as Hub…).
func (nuiBackend) JoinHub(offer string) (string, string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	h, err := link.pair(ctx, offer, false)
	if err != nil {
		return "", "", err
	}
	return h.ID, h.Name, nil
}

// SwitchToHub makes a paired Hub the source; with runAgents this computer
// runs agents for it too (Settings.NodeOf, started once the source is it).
func (nuiBackend) SwitchToHub(id string, runAgents bool) error {
	if _, err := link.hubs().Get(id); err != nil {
		return err
	}
	settings.update(func(s *Settings) {
		s.Source, s.Hub = "hub", id
		if runAgents {
			s.NodeOf = id
		}
	})
	data.use("hub")
	return nil
}

var watchUpdates sync.Once

// AvailableShellVersion is the newer version of the app the updater
// found, "" when up to date (phones update from their stores).
func (nuiBackend) AvailableShellVersion() (v string) {
	if isPhone() {
		return ""
	}
	defer func() {
		if recover() != nil {
			v = "" // the updater plugin is not in use (tests, tools)
		}
	}()
	watchUpdates.Do(func() {
		updater.OnChange(func() { go nativeNotify(nui.Event{Kind: nui.EventSettings}) })
	})
	return updater.AvailableVersion()
}

// SetInboxBadge shows how many sessions need the person on the phone's
// Conversations tab.
func (nuiBackend) SetInboxBadge(n int) {
	if phone != nil {
		phone.setInboxBadge(n)
	}
}

var (
	_ nui.InboxBadger     = nuiBackend{}
	_ nui.WebViews        = nuiBackend{}
	_ nui.FileSaver       = nuiBackend{}
	_ nui.UIState         = nuiBackend{}
	_ nui.Pairing         = nuiBackend{}
	_ nui.ShellUpdateInfo = nuiBackend{}
)
