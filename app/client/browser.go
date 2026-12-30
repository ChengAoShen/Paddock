package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
)

// The agents' browser of the Hub's machine (internal/browser's API), for
// an app that is somewhere else: the Browser page of a desktop or phone
// paired with a remote Hub shows this one, not the unused browser of the
// computer it runs on. Only pictures of the tabs come here and only the
// viewer's input goes there; the logins stay in the profile on the Hub.

// BrowserStatus is the Hub's browser as the Browser page shows it.
type BrowserStatus struct {
	Machine string `json:"machine"`
	Browser string `json:"browser,omitempty"` // "Google Chrome"; empty when none is installed
	Missing bool   `json:"missing,omitempty"`
	// NoDisplay: the Hub's machine has no screen; the browser runs
	// without a window and is used through the viewer.
	NoDisplay          bool   `json:"no_display,omitempty"`
	Running            bool   `json:"running"`
	Version            string `json:"version,omitempty"`
	Agents             bool   `json:"agents"`
	ControlOverlay     bool   `json:"control_overlay"`
	HumanLike          bool   `json:"human_like"`
	Stopped            bool   `json:"stopped"`
	Mode               string `json:"mode,omitempty"`
	ExtensionConnected bool   `json:"extension_connected,omitempty"`
	// ExtensionPaired: it connected before; not connected now, it sleeps
	// until Chrome is used or an agent needs it.
	ExtensionPaired bool `json:"extension_paired,omitempty"`
	// ExtensionSilent: paired, and not heard from for minutes: removed or
	// turned off, or Chrome is closed.
	ExtensionSilent bool `json:"extension_silent,omitempty"`
	// ExtensionOutdated: Chrome runs another version than the Hub has ready;
	// the extension's reload button in Chrome loads that.
	ExtensionOutdated bool         `json:"extension_outdated,omitempty"`
	ExtensionDir      string       `json:"extension_dir,omitempty"`
	ExtensionTabs     int          `json:"extension_tabs,omitempty"`
	Profile           string       `json:"profile"`
	Tabs              []BrowserTab `json:"tabs"`
}

// BrowserExtensionAPI controls switching between dedicated Chrome and the
// everyday Chrome MV3 tab-group extension and materializing/installing it.
type BrowserExtensionAPI interface {
	SetBrowserMode(ctx context.Context, mode string) error
	InstallBrowserExtension(ctx context.Context) (*BrowserStatus, error)
}

// BrowserControl is optional extra control over a Hub's browser (overlay,
// human-like pacing, and emergency stop/resume).
type BrowserControl interface {
	SetBrowserSettings(ctx context.Context, patch map[string]bool) error
	StopBrowser(ctx context.Context) error
	ResumeBrowser(ctx context.Context) error
}

// BrowserTab is an open page of the Hub's browser.
type BrowserTab struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// BrowserFrame is a picture of a tab for the viewer: a JPEG (nil when it
// is still the picture tagged have) and the tab's size in CSS pixels,
// which the positions of the input are in.
type BrowserFrame struct {
	JPEG          []byte
	Width, Height float64
	Tag           string
}

// BrowserInput is something done in the viewer (internal/browser's
// InputEvent): Type click, move, wheel, key or text.
type BrowserInput struct {
	Type   string  `json:"type"`
	X      float64 `json:"x,omitempty"`
	Y      float64 `json:"y,omitempty"`
	Button string  `json:"button,omitempty"` // left | right | middle
	Clicks int     `json:"clicks,omitempty"`
	DX     float64 `json:"dx,omitempty"`
	DY     float64 `json:"dy,omitempty"`
	Key    string  `json:"key,omitempty"` // Enter, Tab, Backspace, ArrowLeft…, or one character with a modifier
	Text   string  `json:"text,omitempty"`
	Shift  bool    `json:"shift,omitempty"`
	Ctrl   bool    `json:"ctrl,omitempty"`
	Alt    bool    `json:"alt,omitempty"`
	Meta   bool    `json:"meta,omitempty"`
}

func (l *Live) BrowserStatus(ctx context.Context) (*BrowserStatus, error) {
	var st BrowserStatus
	return &st, l.agentd.doNew(ctx, http.MethodGet, "/v1/browser", nil, &st)
}

func (l *Live) OpenBrowser(ctx context.Context) error {
	return l.agentd.doNew(ctx, http.MethodPost, "/v1/browser/open", struct{}{}, nil)
}

func (l *Live) SetBrowserAgents(ctx context.Context, on bool) error {
	return l.agentd.doNew(ctx, http.MethodPut, "/v1/browser/settings", map[string]bool{"agents": on}, nil)
}

func (l *Live) SetBrowserSettings(ctx context.Context, patch map[string]bool) error {
	return l.agentd.doNew(ctx, http.MethodPut, "/v1/browser/settings", patch, nil)
}

func (l *Live) StopBrowser(ctx context.Context) error {
	return l.agentd.doNew(ctx, http.MethodPost, "/v1/browser/stop", struct{}{}, nil)
}

func (l *Live) ResumeBrowser(ctx context.Context) error {
	return l.agentd.doNew(ctx, http.MethodPost, "/v1/browser/resume", struct{}{}, nil)
}

func (l *Live) SetBrowserMode(ctx context.Context, mode string) error {
	return l.agentd.doNew(ctx, http.MethodPut, "/v1/browser/settings", map[string]string{"mode": mode}, nil)
}

func (l *Live) InstallBrowserExtension(ctx context.Context) (*BrowserStatus, error) {
	var st BrowserStatus
	return &st, l.agentd.doNew(ctx, http.MethodPost, "/v1/browser/extension/install", struct{}{}, &st)
}

func (l *Live) BrowserShot(ctx context.Context, tab string) ([]byte, error) {
	_, _, b, err := l.agentd.picture(ctx, "/v1/browser/tabs/"+url.PathEscape(tab)+"/shot?width=480")
	return b, err
}

func (l *Live) BrowserFrame(ctx context.Context, tab, have string) (*BrowserFrame, error) {
	code, h, b, err := l.agentd.picture(ctx, "/v1/browser/tabs/"+url.PathEscape(tab)+"/frame?have="+url.QueryEscape(have))
	if err != nil {
		return nil, err
	}
	f := &BrowserFrame{Tag: h.Get("X-Paddock-Frame")}
	f.Width, _ = strconv.ParseFloat(h.Get("X-Paddock-Width"), 64)
	f.Height, _ = strconv.ParseFloat(h.Get("X-Paddock-Height"), 64)
	if code != http.StatusNotModified {
		f.JPEG = b
	}
	return f, nil
}

func (l *Live) BrowserInput(ctx context.Context, tab string, events []BrowserInput) error {
	return l.agentd.doNew(ctx, http.MethodPost, "/v1/browser/tabs/"+url.PathEscape(tab)+"/input", map[string]any{"events": events}, nil)
}

// picture gets an image: its status (200, or 304 for one the caller
// has), headers and bytes. Errors are do's, and ErrOldHub for a Hub
// without the route.
func (a *Agentd) picture(ctx context.Context, path string) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url(path), nil)
	if err != nil {
		return 0, nil, nil, err
	}
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		return 0, nil, nil, err
	}
	if res.StatusCode >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(b, &e) == nil && e.Error != "" {
			return 0, nil, nil, fmt.Errorf("agentd: %s", e.Error)
		}
		if missingRoute(res.StatusCode) {
			return 0, nil, nil, ErrOldHub
		}
		return 0, nil, nil, fmt.Errorf("agentd: GET %s: %s", path, res.Status)
	}
	return res.StatusCode, res.Header, b, nil
}
