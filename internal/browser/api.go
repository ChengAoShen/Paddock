package browser

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
)

// The browser over the Hub's API, for an app that is not on the Hub's
// machine (a desktop or phone paired with a remote Hub): what the Browser
// page shows and does, and the remote viewer of one tab.
//
//	GET  /v1/browser                       Status: the browser, whether it runs, its tabs
//	POST /v1/browser/open                  start it (and bring it to the front, where there is a screen) -> Status
//	PUT  /v1/browser/settings              {"agents": bool}: let agents use it -> Status
//	GET  /v1/browser/tabs/{id}/shot?width= a small JPEG of the tab
//	POST /v1/browser/tabs/{id}/activate    bring the tab to the front
//	GET  /v1/browser/tabs/{id}/frame?have= the viewer's picture: a JPEG at the tab's size, its size in CSS pixels
//	                                       in X-Paddock-Width/-Height and its tag in X-Paddock-Frame; 304 when the
//	                                       picture is the one tagged have
//	POST /v1/browser/tabs/{id}/input       {"events": [InputEvent]}: the viewer's clicks, wheel and keys
//
// Open, activate, the viewer's pictures and its input count as uses of
// the browser; the status and the small pictures, which the Browser page
// reads every few seconds while it shows, do not (lifetime.go).
//
// The remote layer lets devices with view permission read the status and
// the small pictures, and only devices with full permission do the rest,
// the viewer's pictures included (remote.AgentdPolicy). Only pictures and
// input events cross: logins stay in the profile on this machine.

// Status is the browser as the Browser page shows it.
type Status struct {
	Machine string `json:"machine"`           // the machine's name
	Browser string `json:"browser,omitempty"` // "Google Chrome"; empty when none is installed
	Missing bool   `json:"missing,omitempty"` // no browser installed
	// NoDisplay: the machine has no screen, so the browser runs without a
	// window and is used through the viewer.
	NoDisplay          bool   `json:"no_display,omitempty"`
	Running            bool   `json:"running"`
	Version            string `json:"version,omitempty"`
	Agents             bool   `json:"agents"` // agents get the browser tools
	ControlOverlay     bool   `json:"control_overlay"`
	HumanLike          bool   `json:"human_like"`
	Stopped            bool   `json:"stopped"`
	Mode               string `json:"mode"`
	ExtensionConnected bool   `json:"extension_connected,omitempty"`
	// ExtensionPaired: the extension has connected before; not connected
	// now, its worker sleeps until Chrome is used or an agent needs it.
	ExtensionPaired bool `json:"extension_paired,omitempty"`
	// ExtensionSilent: paired, and not heard from for minutes: removed or
	// turned off, or Chrome is closed.
	ExtensionSilent bool `json:"extension_silent,omitempty"`
	// ExtensionOutdated: Chrome runs another version than the one in
	// ExtensionDir; its reload button loads that (extversion.go).
	ExtensionOutdated bool      `json:"extension_outdated,omitempty"`
	ExtensionDir      string    `json:"extension_dir,omitempty"`
	ExtensionTabs     int       `json:"extension_tabs,omitempty"`
	Profile           string    `json:"profile"`
	Tabs              []TabInfo `json:"tabs"`
}

// TabInfo is an open page of the browser.
type TabInfo struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	// Target is the tab's CDP target id, which the extension reports next
	// to Chrome's tab id (ID): Playwright takes a page's target id for its
	// main frame's id, so the bridge names tabs to it by this one.
	Target string `json:"targetId,omitempty"`
	// Owner is the conversation whose tab group the tab is in; "" is the
	// shared Paddock group, where the person puts tabs for any agent.
	Owner string `json:"owner,omitempty"`
}

// API serves the browser of a Paddock home over HTTP.
type API struct {
	// Browser is the browser, its settings read again (default New(Home)).
	Browser func() *Browser
	// Machine names this machine (default the host name).
	Machine func() string
	// Idle is how long a tab's viewer stays attached after its last
	// picture or input (default 15s): a viewer that closes just stops
	// asking.
	Idle time.Duration
	// Every is the least time between two pictures of a tab (default
	// 250ms: four a second).
	Every time.Duration
	// Gateway is the gateway's base URL ("http://127.0.0.1:3535"): the
	// side panel's model list asks it (extpanel.go). Default: the address
	// in the home's gateway.json.
	Gateway string

	mu      sync.Mutex
	hub     http.Handler // the Hub's API that Routes was given: the side panel's, through the bridge
	viewers map[string]*viewing
	ext     *ExtBridge
}

func (a *API) ensureExtBridge(b *Browser) *ExtBridge {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ext != nil {
		return a.ext
	}
	eb, err := StartExtBridge(b, b.ExtPort())
	if err != nil {
		return nil
	}
	eb.SetHub(a.hubAPI, a.gatewayOf(b))
	a.ext = eb
	return eb
}

// Start starts, with the Hub, what the browser needs before anyone opens
// the Browser page: the extension's bridge when the mode is the extension,
// so it can check in and connect at once after a restart. In the other
// mode it starts nothing. Idle, the bridge is a listener: no timers.
func (a *API) Start() {
	if b := a.Browser(); b.Settings.EffectiveMode() == ModeExtension {
		// The copy Chrome loads from this home's folder follows the release.
		if _, err := os.Stat(filepath.Join(b.ExtensionDir(), "manifest.json")); err == nil {
			_, _ = b.EnsureExtension()
		}
		a.ensureExtBridge(b)
	}
}

// stopExtBridge closes the bridge (the mode is no longer the extension).
func (a *API) stopExtBridge() {
	a.mu.Lock()
	ext := a.ext
	a.ext = nil
	a.mu.Unlock()
	if ext != nil {
		ext.Close()
	}
}

// NewAPI is the API of the browser under home.
func NewAPI(home string) *API {
	return &API{Browser: func() *Browser { return New(home) }}
}

// viewing is a tab's viewer while someone looks at it.
type viewing struct {
	mu    sync.Mutex // one picture at a time
	b     *Browser   // whose tab: its use is recorded (MarkUsed)
	v     *Viewer
	timer *time.Timer
	at    time.Time // when frame was taken
	frame Frame
	tag   string
}

func (a *API) idle() time.Duration {
	if a.Idle > 0 {
		return a.Idle
	}
	return 15 * time.Second
}

func (a *API) every() time.Duration {
	if a.Every > 0 {
		return a.Every
	}
	return 250 * time.Millisecond
}

// Status reads the browser's state.
func (a *API) Status(ctx context.Context) Status {
	b := a.Browser()
	st := Status{
		Agents:            b.Settings.AgentsOn(),
		ControlOverlay:    b.Settings.OverlayOn(),
		HumanLike:         b.Settings.HumanLikeOn(),
		Stopped:           b.Stopped(),
		Mode:              b.Settings.EffectiveMode(),
		ExtensionDir:      b.ExtensionDir(),
		ExtensionPaired:   b.ExtPaired(),
		ExtensionOutdated: b.ExtOutdated(),
		Profile:           b.Profile(),
		NoDisplay:         NoDisplay(),
		Tabs:              []TabInfo{},
	}
	if st.Mode == ModeExtension {
		if eb := a.ensureExtBridge(b); eb != nil {
			eb.tellOverlay(false)
			st.ExtensionConnected = eb.Connected()
			st.ExtensionTabs = eb.TabCount()
		}
		st.ExtensionSilent = !st.ExtensionConnected && b.ExtSilent(ctx)
	} else {
		a.mu.Lock()
		if a.ext != nil {
			st.ExtensionConnected = a.ext.Connected()
			st.ExtensionTabs = a.ext.TabCount()
		}
		a.mu.Unlock()
	}
	if a.Machine != nil {
		st.Machine = a.Machine()
	} else {
		st.Machine, _ = os.Hostname()
	}
	if inst, err := b.Installed(); err != nil {
		st.Missing = true
	} else {
		st.Browser = inst.Name
	}
	if v := b.Running(ctx); v != nil {
		st.Running, st.Version = true, v.Browser
		tabs, _ := b.Tabs(ctx)
		for _, t := range tabs {
			st.Tabs = append(st.Tabs, TabInfo{ID: t.ID, Title: t.Title, URL: t.URL})
		}
	}
	return st
}

// viewer is the viewer of tab id, attached now if it was not. A viewer
// on screen asks for pictures all the time: each counts as a use of the
// browser, so the Hub does not stop it while someone looks (lifetime.go).
func (a *API) viewer(ctx context.Context, id string) (*viewing, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if vw := a.viewers[id]; vw != nil {
		vw.timer.Reset(a.idle())
		vw.b.MarkUsed()
		return vw, nil
	}
	b := a.Browser()
	v, err := b.View(ctx, id)
	if err != nil {
		return nil, err
	}
	b.MarkUsed()
	vw := &viewing{b: b, v: v}
	vw.timer = time.AfterFunc(a.idle(), func() { a.drop(id, vw) })
	if a.viewers == nil {
		a.viewers = map[string]*viewing{}
	}
	a.viewers[id] = vw
	return vw, nil
}

func (a *API) drop(id string, vw *viewing) {
	a.mu.Lock()
	if a.viewers[id] == vw {
		delete(a.viewers, id)
	}
	a.mu.Unlock()
	vw.timer.Stop()
	vw.v.Close()
}

// Viewing is how many tabs have a viewer attached now.
func (a *API) Viewing() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.viewers)
}

// Close detaches every viewer.
func (a *API) Close() {
	a.mu.Lock()
	vs := a.viewers
	a.viewers = nil
	ext := a.ext
	a.ext = nil
	a.mu.Unlock()
	for _, vw := range vs {
		vw.timer.Stop()
		vw.v.Close()
	}
	if ext != nil {
		ext.Close()
	}
}

// frame is the tab's picture, taken now unless one was a moment ago.
func (a *API) frame(ctx context.Context, id string) (Frame, string, error) {
	vw, err := a.viewer(ctx, id)
	if err != nil {
		return Frame{}, "", err
	}
	vw.mu.Lock()
	defer vw.mu.Unlock()
	if vw.tag != "" && time.Since(vw.at) < a.every() {
		return vw.frame, vw.tag, nil
	}
	f, err := vw.v.Frame(ctx)
	if err != nil {
		a.drop(id, vw) // the tab was closed, or the browser quit
		return Frame{}, "", err
	}
	sum := sha1.Sum(f.JPEG)
	vw.frame, vw.at, vw.tag = f, time.Now(), hex.EncodeToString(sum[:8])
	return f, vw.tag, nil
}

// gatewayOf is the gateway's base URL for the side panel.
func (a *API) gatewayOf(b *Browser) string {
	if a.Gateway != "" {
		return a.Gateway
	}
	c, err := config.Load(filepath.Join(b.Home, "gateway.json"))
	if err != nil {
		return ""
	}
	return "http://" + c.Listen
}

// hubAPI is the Hub's API Routes was last given (nil before).
func (a *API) hubAPI() http.Handler {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hub
}

// Routes registers the browser's endpoints. mux is the Hub's API, which
// the extension's side panel then reaches through the bridge (a few
// routes of it, extpanel.go).
func (a *API) Routes(mux *http.ServeMux) {
	a.mu.Lock()
	a.hub = mux
	a.mu.Unlock()
	reply := func(w http.ResponseWriter, v any, err error) {
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			code := http.StatusBadRequest
			if strings.HasPrefix(err.Error(), "no tab ") {
				code = http.StatusNotFound
			}
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(v)
	}
	tab := func(ctx context.Context, id string) (*Browser, Tab, error) {
		b := a.Browser()
		tabs, err := b.Tabs(ctx)
		if err != nil {
			return b, Tab{}, errors.New("the browser is not running")
		}
		for _, t := range tabs {
			if t.ID == id {
				return b, t, nil
			}
		}
		return b, Tab{}, errors.New("no tab " + id + ": it was closed")
	}
	mux.HandleFunc("GET /v1/browser", func(w http.ResponseWriter, r *http.Request) {
		reply(w, a.Status(r.Context()), nil)
	})
	mux.HandleFunc("POST /v1/browser/open", func(w http.ResponseWriter, r *http.Request) {
		if err := a.Browser().Open(r.Context()); err != nil {
			reply(w, nil, err)
			return
		}
		reply(w, a.Status(r.Context()), nil)
	})
	mux.HandleFunc("PUT /v1/browser/settings", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Agents         *bool   `json:"agents"`
			ControlOverlay *bool   `json:"control_overlay"`
			HumanLike      *bool   `json:"human_like"`
			Mode           *string `json:"mode"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
			reply(w, nil, err)
			return
		}
		b := a.Browser()
		s := b.Settings
		if req.Agents != nil {
			s.Agents = req.Agents
		}
		if req.ControlOverlay != nil {
			s.ControlOverlay = req.ControlOverlay
		}
		if req.HumanLike != nil {
			s.HumanLike = req.HumanLike
		}
		if req.Mode != nil {
			if *req.Mode == ModeExtension {
				s.Mode = ModeExtension
			} else {
				s.Mode = ModeDedicated
			}
		}
		if err := b.SaveSettings(s); err != nil {
			reply(w, nil, err)
			return
		}
		if s.EffectiveMode() == ModeExtension {
			_, _ = b.EnsureExtension()
			if eb := a.ensureExtBridge(b); eb != nil {
				eb.tellOverlay(false)
			}
		} else {
			a.stopExtBridge()
		}
		reply(w, a.Status(r.Context()), nil)
	})
	mux.HandleFunc("POST /v1/browser/extension/install", func(w http.ResponseWriter, r *http.Request) {
		b := a.Browser()
		a.ensureExtBridge(b)
		if _, err := b.LaunchForExtensionInstall(r.Context()); err != nil && !errors.Is(err, ErrNotInstalled) {
			reply(w, nil, err)
			return
		}
		reply(w, a.Status(r.Context()), nil)
	})
	mux.HandleFunc("POST /v1/browser/stop", func(w http.ResponseWriter, r *http.Request) {
		b := a.Browser()
		if err := b.Stop(r.Context()); err != nil {
			reply(w, nil, err)
			return
		}
		a.mu.Lock()
		ext := a.ext
		a.mu.Unlock()
		if ext != nil {
			ext.NotifyStop()
		} else {
			b.setResumePending(false)
		}
		reply(w, a.Status(r.Context()), nil)
	})
	mux.HandleFunc("POST /v1/browser/resume", func(w http.ResponseWriter, r *http.Request) {
		b := a.Browser()
		if err := b.Resume(r.Context()); err != nil {
			reply(w, nil, err)
			return
		}
		a.mu.Lock()
		ext := a.ext
		a.mu.Unlock()
		if ext != nil {
			ext.NotifyResume() // kept for its next connection when it sleeps
		} else if b.Settings.EffectiveMode() == ModeExtension {
			b.setResumePending(true)
		}
		reply(w, a.Status(r.Context()), nil)
	})
	mux.HandleFunc("GET /v1/browser/tabs/{id}/shot", func(w http.ResponseWriter, r *http.Request) {
		b, t, err := tab(r.Context(), r.PathValue("id"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		width, _ := strconv.ParseFloat(r.URL.Query().Get("width"), 64)
		if width <= 0 || width > 1024 {
			width = 480
		}
		data, err := b.Thumbnail(r.Context(), t, width)
		if err != nil {
			reply(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	})
	mux.HandleFunc("POST /v1/browser/tabs/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
		b, t, err := tab(r.Context(), r.PathValue("id"))
		if err == nil {
			err = b.Activate(r.Context(), t.ID)
		}
		reply(w, map[string]bool{"ok": true}, err)
	})
	mux.HandleFunc("GET /v1/browser/tabs/{id}/frame", func(w http.ResponseWriter, r *http.Request) {
		f, tag, err := a.frame(r.Context(), r.PathValue("id"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		w.Header().Set("X-Paddock-Frame", tag)
		w.Header().Set("X-Paddock-Width", strconv.FormatFloat(f.Width, 'f', -1, 64))
		w.Header().Set("X-Paddock-Height", strconv.FormatFloat(f.Height, 'f', -1, 64))
		w.Header().Set("Cache-Control", "no-store")
		if have := r.URL.Query().Get("have"); have != "" && have == tag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(f.JPEG)
	})
	mux.HandleFunc("POST /v1/browser/tabs/{id}/input", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Events []InputEvent `json:"events"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
			reply(w, nil, err)
			return
		}
		vw, err := a.viewer(r.Context(), r.PathValue("id"))
		if err != nil {
			reply(w, nil, err)
			return
		}
		if err := vw.v.Input(r.Context(), req.Events); err != nil {
			if !strings.HasPrefix(err.Error(), "input: ") {
				a.drop(r.PathValue("id"), vw) // the tab was closed, or the browser quit
			}
			reply(w, nil, err)
			return
		}
		// What the input changed shows in the next picture at once.
		vw.mu.Lock()
		vw.at = time.Time{}
		vw.mu.Unlock()
		reply(w, map[string]bool{"ok": true}, nil)
	})
}
