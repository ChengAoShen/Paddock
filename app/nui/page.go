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
	// PhoneLeadRow pages start with a row of their own that has room at its
	// start (a button at its end): a phone's Sample chip goes there, not on a
	// row of its own. Such a page calls LeadChip at the start of that row.
	PhoneLeadRow bool
	// MaxWidth bounds the page's column in its panel at the right (the
	// panel's whole width when 0); the column starts at the panel's left
	// on every page (PageColumn).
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
	// SystemBar is true where the system's navigation bar shows the page's
	// title and the back button over the page (a phone's tab): the page
	// then shows neither itself.
	SystemBar  bool
	bar        *[]BarAction
	phoneTitle *string
}

// BarAction is a button of a phone's navigation bar, at its end.
type BarAction struct {
	Title  string // names it, e.g. "Add subscription"
	Symbol string // its icon's name, e.g. "plus"
	Click  func()
}

// BarAction puts a button at the end of the system's navigation bar while
// the page shows, and reports whether it did: where it reports false (no
// such bar), the page shows a button of its own.
func (p *Page) BarAction(title, symbol string, click func()) bool {
	if !p.SystemBar || p.bar == nil {
		return false
	}
	*p.bar = append(*p.bar, BarAction{Title: title, Symbol: symbol, Click: click})
	return true
}

// PhoneTitle is the large title at the top of a phone's page, which shows
// only where the system's bar does not show the title already.
// LeadChip draws, at the start of a PhoneLeadRow page's first row, what
// the phone's frame left for it there (the Sample chip); it tells whether
// there was something.
func LeadChip(c *ui.Context, p *Page) bool {
	fn := p.App.leadChip
	p.App.leadChip = nil
	if fn == nil {
		return false
	}
	fn(c)
	return true
}

// HasLeadChip tells whether the phone's frame left something for the
// page's first row (LeadChip).
func HasLeadChip(p *Page) bool { return p.App.leadChip != nil }

func PhoneTitle(c *ui.Context, p *Page, title string) {
	if p.phoneTitle != nil {
		*p.phoneTitle = title
	}
	if p.SystemBar {
		return
	}
	ui.Text(c, title).FontSize(30).Bold().LetterSpacing(-0.6).TextColor(Tok(c).Text).Padding(10, 0, 8, 0)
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
	"board": "Team board", "sessions": "Conversations", "quotas": "Quotas", "routing": "Routing",
	"deliverables": "Deliverables", "agents": "Agent programs", "library": "Extensions", "devices": "Devices", "settings": "Settings",
	"terminal": "Terminal", "onboarding": "Welcome", "session": "Conversation", "me": "Me",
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
	a.buildPageBar(c, r, router, phone, nil)
}

// phoneTitles are the names a phone's bar gives the pages its tabs open
// on, the tabs' own.
var phoneTitles = map[string]string{"board": "Board", "quotas": "Quotas", "routing": "Routing"}

// buildPageBar is buildPage that collects the page's buttons for the
// system's navigation bar in bar, where the bar shows (bar is not nil).
func (a *App) buildPageBar(c *ui.Context, r *ui.Route, router *ui.Router, phone bool, bar *[]BarAction) {
	a.buildPageBarTitle(c, r, router, phone, bar, nil)
}

func (a *App) buildPageBarTitle(c *ui.Context, r *ui.Route, router *ui.Router, phone bool, bar *[]BarAction, titleOut *string) {
	head, rest := splitPath(r.Path())
	p := &Page{App: a, Route: r, Router: router, Head: head, Rest: rest, Phone: phone, SystemBar: bar != nil, bar: bar, phoneTitle: titleOut}
	if phone {
		// A phone's tab is built without the desktop frame: its own room
		// (Room), not the last desktop page's.
		ww, _ := c.Size()
		setRoom(head+":phone", ww, ww-2*PageSide)
	}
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
	case "new":
		// The start page there was: its link opens the "＋ New" menu.
		legacyNewLink(a, r, router)
		return
	case "approvals":
		// Approvals live in the board's panel.
		a.Update(func() { router.Replace("/board") })
		return
	}
	r.Title(TitleOf(head))
	if t, ok := phoneTitles[head]; ok && phone {
		r.Title(T(t))
	}
	d, ok := Lookup(head)
	if !ok {
		d = PageDef{Head: head, View: noSuchPage}
	}
	d.View(c, p)
	if phone && bar == nil && router.CanGoBack() && c.Shortcut(0, ui.KeyEscape) {
		router.Back()
	}
}

// noSuchPage stands for a path no page answers (a link that named none):
// it says so and goes back.
func noSuchPage(c *ui.Context, p *Page) {
	body := func() {
		PageHead(c, T("No such page"), "", nil)
		Empty(c, T("No such page"), func() {
			Muted(c, strings.TrimSpace("/"+p.Head+" "+p.Rest))
			if Btn(c, T("Back"), "chevron.left", BtnDefault, BtnSm).Clicked() {
				if p.Router.CanGoBack() {
					p.Back()
				} else {
					p.Replace("/board")
				}
			}
		})
	}
	if ownStage[p.Head] && !p.Phone {
		Panel(c).Grow(1).Padding(PageTop, PageSide).Children(body)
		return
	}
	body()
}
