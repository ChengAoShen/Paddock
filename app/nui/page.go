package nui

import (
	"sort"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// PageDef is a page of the app, registered by its package's init:
//
//	func init() {
//		nui.Register(nui.PageDef{Head: "settings", Title: "Settings", MaxWidth: 760, View: view})
//	}
//
// The frame routes "/<Head>" and "/<Head>/<anything>" to it, shows its
// Title (through T) in the top bar's breadcrumb and the window's title,
// and, unless OwnStage, builds it inside one glass panel of the stage that
// scrolls, as the web frame does for every page but the board, a session
// and onboarding.
type PageDef struct {
	Head  string // the route's first segment, e.g. "settings"
	Title string // English, e.g. "Settings"
	// OwnStage pages fill the stage themselves (several glass panels side
	// by side, nui.Panel each, Gap between them); others get one panel.
	OwnStage bool
	// PhoneScreen pages fill a phone tab's screen themselves, with their
	// own back bar and scrolling (a conversation and its composer);
	// others are put in a scroll under the tab's back bar.
	PhoneScreen bool
	// MaxWidth bounds the page's column in its panel (.page's max-width:
	// 1240 when 0).
	MaxWidth float32
	// View builds the page, every frame it shows.
	View func(c *ui.Context, p *Page)
}

var (
	pagesMu sync.RWMutex
	pages   = map[string]PageDef{}
)

// Register adds a page. A second page with the same Head replaces the
// first (a native page replacing the placeholder).
func Register(d PageDef) {
	pagesMu.Lock()
	defer pagesMu.Unlock()
	pages[d.Head] = d
}

// Lookup returns the page registered for a head.
func Lookup(head string) (PageDef, bool) {
	pagesMu.RLock()
	defer pagesMu.RUnlock()
	d, ok := pages[head]
	return d, ok
}

// Registered lists the heads of the pages registered, sorted.
func Registered() []string {
	pagesMu.RLock()
	defer pagesMu.RUnlock()
	var hs []string
	for h := range pages {
		hs = append(hs, h)
	}
	sort.Strings(hs)
	return hs
}

// Page is what a page builds with, besides its *ui.Context: the App, the
// route it shows and the router of its window (the desktop's, or a phone
// tab's own).
type Page struct {
	App    *App
	Route  *ui.Route
	Router *ui.Router
	// Head is the route's first segment; Rest what follows it, "" for
	// none ("a-lead" for /session/a-lead, "d-notes" for
	// /deliverables/d-notes).
	Head, Rest string
	// Phone is true in a phone's tab, false on the desktop.
	Phone bool
}

// Query reads the page's query, e.g. Query("view") of /board?view=graph.
func (p *Page) Query(name string) string { return p.Route.Query(name) }

// Go goes to a page, after this one in the history: "/session/a-lead",
// "?view=timeline" (this page with another query).
func (p *Page) Go(path string) { p.Router.Push(path) }

// Replace shows a page in this one's place in the history.
func (p *Page) Replace(path string) { p.Router.Replace(path) }

// Back goes back in the history.
func (p *Page) Back() { p.Router.Back() }

// Workspace is the App's workspace (nil while it first loads).
func (p *Page) Workspace() *client.Workspace { return p.App.Workspace() }

// SetTitle names the page for the window and the router's history menu
// (the breadcrumb comes from the frame).
func (p *Page) SetTitle(title string) { p.Route.Title(title) }

// splitPath turns "/session/a-lead/x" into "session", "a-lead/x".
func splitPath(path string) (head, rest string) {
	path = strings.TrimPrefix(path, "/")
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	head, rest, _ = strings.Cut(path, "/")
	if head == "" {
		head = "board"
	}
	return head, rest
}

// pageTitles are the top bar's names of the pages (frame.tsx pageTitles),
// for heads with no page registered yet too.
var pageTitles = map[string]string{
	"board": "Team board", "sessions": "Conversations", "quotas": "Subscriptions & quotas", "routing": "Routing & groups",
	"deliverables": "Deliverables", "agents": "Agent programs", "library": "Library", "devices": "Devices", "settings": "Settings",
	"new": "Start agents in a project", "terminal": "Terminal", "onboarding": "Welcome", "session": "Session", "me": "Me",
}

// TitleOf is a head's page title, translated.
func TitleOf(head string) string {
	if d, ok := Lookup(head); ok && d.Title != "" {
		return T(d.Title)
	}
	if t, ok := pageTitles[head]; ok {
		return T(t)
	}
	return "Paddock"
}

// ownStage are the heads that lay out their own panels even before their
// page is native.
var ownStage = map[string]bool{"board": true, "session": true, "onboarding": true}

// buildPage builds the page a route shows, with the router of its window.
func (a *App) buildPage(c *ui.Context, r *ui.Route, router *ui.Router, phone bool) {
	head, rest := splitPath(r.Path())
	p := &Page{App: a, Route: r, Router: router, Head: head, Rest: rest, Phone: phone}
	switch head {
	case "task":
		// A task opens its lead's session.
		if w := a.Workspace(); w != nil {
			for _, t := range w.Tasks {
				if t.ID == rest && t.Lead != "" {
					lead := t.Lead
					a.Update(func() { router.Replace("/session/" + lead) })
				}
			}
		}
		return
	case "approvals":
		// Approvals live in the board's panel.
		a.Update(func() { router.Replace("/board") })
		return
	}
	r.Title(TitleOf(head))
	d, ok := Lookup(head)
	if !ok {
		d = PageDef{Head: head, View: placeholder}
	}
	d.View(c, p)
}

// placeholder stands for a page that is not native yet.
func placeholder(c *ui.Context, p *Page) {
	body := func() {
		PageHead(c, TitleOf(p.Head), "", nil)
		Empty(c, T("Not native yet"), func() {
			Muted(c, "/"+p.Head+" "+p.Rest)
		})
	}
	if ownStage[p.Head] && !p.Phone {
		Panel(c).Grow(1).Padding(18, 20).Children(body)
		return
	}
	body()
}
