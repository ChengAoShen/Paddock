package nui

import (
	"slices"
	"sort"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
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
	// View makes the page, once for each path it is opened at: what the
	// workspace changes, its bindings follow.
	View func(p *Page)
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

// Page is what a page is made with: the App, the route it shows and the
// router of its window (the desktop's, or a phone tab's own).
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
	SystemBar bool

	ws      *ui.Memo[*client.Workspace]
	content func() float32          // Room: the page's content width as the frame gives it
	bar     *ui.Signal[[]BarAction] // the system's bar's buttons
	chip    func()                  // LeadChip
}

// loader has Load read only while the page shows.
func (p *Page) loader() (*App, func() bool) {
	if p.Route == nil {
		return p.App, nil // a layer over the page (NewMenuLayer)
	}
	return p.App, p.Route.Active
}

// Workspace is the App's workspace (nil while it first loads), followed
// while the page shows: a page the router keeps hidden stands still, and
// catches up as it shows again. Derive what a view shows with Pick.
func (p *Page) Workspace() *client.Workspace { return p.ws.Get() }

// Width is the width of the page's content, followed: the window's less
// the sidebar and the page's sides, and no more than its MaxWidth.
func (p *Page) Width() float32 { return p.content() }

// WindowHeight is the height of the page's window, followed.
func (p *Page) WindowHeight() float32 { return ui.Current().Size().Get().Height }

// Room is the width e has for its children, followed, for a layout the
// styles cannot say (a diagram): e's own once it is laid out, and before
// that, for the first frame, the page's less inset, how much narrower than
// the page's content e is.
func (p *Page) Room(e ui.Element, inset float32) func() float32 {
	size := e.Size()
	return func() float32 {
		if w := size.Get().Width; w > 0 {
			return w
		}
		return max(0, p.Width()-inset)
	}
}

// BarAction is a button of a phone's navigation bar, at its end.
type BarAction struct {
	Title  string // names it, e.g. "Add subscription"
	Symbol string // its icon's name, e.g. "plus"
	Click  func()
}

// BarAction puts a button at the end of the system's navigation bar while
// the component calling it lasts and its page is the one shown (the router
// keeps the page under it), and reports whether it did: where it reports
// false (no such bar), the page shows a button of its own.
func (p *Page) BarAction(title, symbol string, click func()) bool {
	if !p.SystemBar || p.bar == nil {
		return false
	}
	bar := p.bar
	put := func(on bool) {
		bar.Update(func(l []BarAction) []BarAction {
			l = slices.DeleteFunc(slices.Clone(l), func(b BarAction) bool { return b.Title == title })
			if on {
				l = append(l, BarAction{Title: title, Symbol: symbol, Click: click})
			}
			return l
		})
	}
	put(ui.Untrack(p.Route.Active))
	ui.Watch(p.Route.Active, func(on, _ bool) { put(on) })
	ui.OnCleanup(func() { put(false) })
	return true
}

// LeadChip makes, at the start of a PhoneLeadRow page's first row, what
// the phone's frame left for it there (the Sample chip); it tells whether
// there was something.
func LeadChip(p *Page) bool {
	if p.chip == nil {
		return false
	}
	p.chip()
	return true
}

// HasLeadChip tells whether the phone's frame left something for the
// page's first row (LeadChip).
func HasLeadChip(p *Page) bool { return p.chip != nil }

// PhoneTitle is the large title at the top of a phone's page, which shows
// only where the system's bar does not show the title already.
func PhoneTitle[V ui.StringValue](p *Page, title V) {
	if p.Phone {
		p.Route.Title(title)
	}
	if p.SystemBar {
		return
	}
	ui.Text(title).Style(s.FontSize(30), s.FontWeight(s.Bold), s.LetterSpacing(-0.6), s.TextColor(tokens.Text), s.Padding(10, 0, 8, 0))
}

// PhoneHead is a phone page's title and its buttons: in the system's
// navigation bar where there is one, else a row of the page's own.
func PhoneHead[V ui.StringValue](p *Page, title V, buttons ...BarAction) {
	if p.SystemBar {
		PhoneTitle(p, title)
		for _, b := range buttons {
			p.BarAction(b.Title, b.Symbol, b.Click)
		}
		return
	}
	ui.Row().Style(s.Align(s.Center), s.MinWidth(0)).Children(func() {
		PhoneTitle(p, title)
		ui.Spacer()
		for _, b := range buttons {
			IconBtn(b.Symbol, b.Title, 20).Style(s.Width(PhoneTap), s.Height(PhoneTap), s.NoShrink(true)).OnClick(b.Click)
		}
	})
}

// PhoneTap is the least height of what a finger taps.
const PhoneTap = 44

// Query reads the page's query, followed, e.g. Query("view") of
// /board?view=graph.
func (p *Page) Query(name string) string { return p.Route.Query(name) }

// Go goes to a page, after this one in the history: "/session/a-lead",
// "?view=timeline" (this page with another query).
func (p *Page) Go(path string) { p.Router.Push(path) }

// Replace shows a page in this one's place in the history.
func (p *Page) Replace(path string) { p.Router.Replace(path) }

// Back goes back in the history.
func (p *Page) Back() { p.Router.Back() }

// SetTitle names the page for the window and the router's history menu
// (the breadcrumb comes from the frame).
func (p *Page) SetTitle(title func() string) { p.Route.Title(title) }

// splitPath turns "/session/a-lead/x" into "session", "a-lead/x".
func splitPath(path string) (head, rest string) {
	path = strings.TrimPrefix(path, "/")
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	head, rest, _ = strings.Cut(path, "/")
	if head == "" {
		head = "home"
	}
	return head, rest
}

// pageTitles are the top bar's names of the pages (frame.tsx pageTitles),
// for heads with no page registered yet too.
var pageTitles = map[string]string{
	"board": "Team board", "reports": "Reports", "sessions": "Conversations", "quotas": "Quotas", "routing": "Routing",
	"deliverables": "Deliverables", "agents": "Agent programs", "library": "Extensions", "devices": "Devices", "settings": "Settings",
	"onboarding": "Welcome", "session": "Conversation", "me": "Me",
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

// phoneTitles are the names a phone's bar gives the pages its tabs open
// on, the tabs' own.
var phoneTitles = map[string]string{"board": "Board", "quotas": "Quotas", "routing": "Routing"}

// newPage is the page a route shows, before it is made.
func (a *App) newPage(r *ui.Route, router *ui.Router, content func() float32) *Page {
	head, rest := splitPath(r.Path())
	p := &Page{App: a, Route: r, Router: router, Head: head, Rest: rest, content: content}
	var last *client.Workspace
	p.ws = ui.NewMemo(func() *client.Workspace {
		if r.Active() || last == nil {
			last = a.ws.Get()
		}
		return last
	})
	return p
}

// makePage makes p's page.
func (p *Page) makePage() {
	title := TitleOf(p.Head)
	if t, ok := phoneTitles[p.Head]; ok && p.Phone {
		title = T(t)
	}
	p.Route.Title(title)
	d, ok := Lookup(p.Head)
	if !ok {
		d = PageDef{Head: p.Head, View: noSuchPage}
	}
	d.View(p)
}

// noSuchPage stands for a path no page answers (a link that named none):
// it says so and goes back.
func noSuchPage(p *Page) {
	body := func() {
		PageHead(T("No such page"), "", nil)
		Empty(T("No such page"), func() {
			Muted(strings.TrimSpace("/" + p.Head + " " + p.Rest))
			Btn(T("Back"), "chevron.left", BtnDefault, BtnSm).OnClick(func() {
				if p.Router.CanGoBack() {
					p.Back()
				} else {
					p.Replace("/home")
				}
			})
		})
	}
	if ownStage[p.Head] && !p.Phone {
		Panel().Style(s.Grow(1), s.Padding(PageTop, PageSide)).Children(body)
		return
	}
	body()
}
