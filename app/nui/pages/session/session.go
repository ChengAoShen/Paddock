// Package session is the native session page (frontend/src/pages/
// session.tsx and split.tsx): the agent tree with the plan, the
// conversation (user bubbles, the agent's Markdown streaming, thinking,
// tool calls, sub-agents, approvals, deliverables, checkpoints, splits),
// the composer, the worktree's changes, and splitting a conversation into
// lines.
//
// Files: session.go lays out the page (desktop and phone), head.go the
// header and its menu, tree.go the agent tree, items.go the timeline,
// composer.go the composer, changes.go the changes panel, find.go the
// search in the conversation, actions.go a message's actions, split.go the
// split cards, panel and rejoin dialog, files.go images and attachments,
// side.go the side question ("/btw") and its panel, background.go the
// background tasks, Codex's reviews and its goal.
package session

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/addagent"
)

func init() {
	nui.Register(nui.PageDef{Head: "session", Title: "Conversation", OwnStage: true, PhoneScreen: true, View: view})
}

// state is one session's page state. It outlives the page (package-level,
// by session id), so a draft and the folds opened survive going elsewhere
// and coming back, as the web keeps them in the page.
type state struct {
	id string
	// dir is the session's directory: paths under it show without it.
	dir  string
	list ui.ListState
	md   markdown.Options
	// mdSoft is thoughts' and plans' Markdown.
	mdSoft markdown.Options

	// Items read from the Hub beyond the in-memory window, oldest first.
	earlier      []client.Item
	noMore       bool
	loadingOlder bool

	// open are the folds opened: tool calls, thoughts, sub-agents and
	// Paddock's own notes, by item id.
	open map[string]bool

	phoneTab string // "chat" | "changes"
	treeFly  bool   // the tree over the conversation (narrow windows)
	sideFly  bool   // the changes over the conversation
	btwFly   bool   // the side question over the conversation (no room beside it)

	comp composer
	head headState
	chg  changesState
	find findState
	btw  btwState // the side question panel (side.go)
	bg   bgState  // the background tasks, the review and goal dialogs (background.go)

	advisor *advisorAsk // "Ask the advisor…", while open (advisor.go)

	zoom string // the image opened larger, by its ref ("" for none)

	split      *splitPanel // the split panel, while open
	splitStart bool        // its lines are still to ask for
	rejoin     *rejoinDialog

	// The selection in the conversation, as of the last frame: its text
	// and the items it covers.
	selText  string
	selItems []string

	mdTok *nui.Tokens // the tokens md.Theme was made for
	// seen is the last reply's length when first shown (streaming).
	seen map[string]int

	// Where the conversation runs, as of the last frame, and the question
	// a localhost link asks when that is another machine (forward.go).
	runs    elsewhere
	forward *forwardAsk

	// The message menu (right-click on an item, or its bar's button, or a
	// phone's long press): the item it is open on.
	menuItem string
	menuOpen bool

	// apRows are the rows of the approvals' cards, as of the last frame
	// (the approval strip's Answer goes there).
	apRows map[string]int
	// latest is the latest finished reply, whose actions always show.
	latest string
}

var states = map[string]*state{}

// stateOf is a session's page state.
func stateOf(id string) *state {
	st := states[id]
	if st == nil {
		st = &state{id: id, open: map[string]bool{}, phoneTab: "chat"}
		st.md.ShareSelection = true
		st.mdSoft.ShareSelection = true
		states[id] = st
	}
	return st
}

// side: the changes panel docked beside the conversation (the web keeps it
// in localStorage: one choice for every session).
var side bool

// Panel widths (layout.tsx usePanelWidth's defaults).
const (
	treeW   = 224 // its rows are one line each, cut short: wider was empty room
	sideW   = 340
	minConv = 520 // contentMin: the conversation's least width
)

// sessionID is the route's session: "a-lead" of /session/a-lead.
func sessionID(p *nui.Page) string {
	id, _, _ := strings.Cut(p.Rest, "/")
	return id
}

// loadDetail reads the session (refreshed on its changes).
func loadDetail(p *nui.Page, id string) nui.Data[*client.SessionDetail] {
	return nui.Load(p.App, "session:"+id, func(ctx context.Context, s client.Source) (*client.SessionDetail, error) {
		return s.Session(ctx, id)
	})
}

func view(c *ui.Context, p *nui.Page) {
	id := sessionID(p)
	w := p.Workspace()
	if p.SystemBar {
		// A conversation has the screen, without the bar of tabs.
		p.SetTitle(nui.T("Conversation"))
		p.Route.HideTabs()
	}
	if id == "" {
		frame(c, p, func() { nui.Empty(c, nui.T("No conversation"), nil) })
		return
	}
	loadRail(p.App) // rail.go
	if !p.Phone {
		cs := columnsOf(p.App) // columns.go
		cs.sync(p.App, id)
		if len(cs.ids) > 1 {
			columns(c, p, cs, w)
			addagent.View(c, p, w)
			return
		}
	}
	defer addagent.View(c, p, w)
	d := loadDetail(p, id)
	if !d.Ready {
		frame(c, p, func() { nui.Loading(c) })
		return
	}
	if d.Value == nil {
		// Not the page before's title in the bar, and a way on.
		p.SetTitle(nui.T("Conversation"))
		frame(c, p, func() {
			nui.Empty(c, nui.T("Conversation not found"), func() {
				if d.Err != nil {
					nui.Muted(c, nui.ErrText(d.Err))
				}
				if nui.Btn(c, nui.T("Conversations"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					p.Go("/sessions")
				}
			})
		})
		return
	}
	det := d.Value
	st := stateOf(id)
	shown(c, p, st, det, w, true)
	if p.Phone {
		phone(c, p, st, det, w)
	} else {
		desktop(c, p, st, det, w)
	}
	overlays(c, p, st, det, w)
	stopOnEscape(c, p, st, det)
}

// stopOnEscape: Escape stops the running turn, when nothing else has a use
// for it: not the find bar, a dialog or drawer (Shortcut is not seen
// behind one), a menu of the composer, nor the popover of a menu. Never on
// a phone: Android's Back arrives as Escape, and going back must not stop
// the agent.
// shown is what a conversation shown does every frame: it is marked seen;
// the focused one (the only one, but in columns) names the window and
// takes the page's keys.
func shown(c *ui.Context, p *nui.Page, st *state, det *client.SessionDetail, w *client.Workspace, focused bool) {
	st.dir = det.Agent.Dir
	p.App.SessionShown(det.Agent.ID)
	if isSecretary(det.Agent) { // secretary.go
		secretarySeen(p, w, det)
	}
	if !focused {
		return
	}
	p.SetTitle(nui.RoleName(det.Agent))
	if isSecretary(det.Agent) {
		p.SetTitle(nui.T("Secretary Bot"))
	}
	if p.SystemBar {
		// The page's header names the agent, under the system's bar.
		p.SetTitle(nui.T("Conversation"))
	}
	if nui.Can(w, "full") && c.Shortcut(ui.Cmd|ui.Shift, ui.KeyS) {
		openSplit(st, selectionOf(st, det), "")
	}
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		openFind(st)
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyB) {
		st.btw.open = !st.btw.open
	}
}

func stopOnEscape(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	a := d.Agent
	if p.Phone || !(d.Busy || a.Status == client.StatusRunning) || st.find.open || st.split != nil || st.rejoin != nil || st.head.confirm != nil ||
		st.menuOpen || st.comp.menuShown(d) || st.btw.open || st.bg.open || st.bg.review != nil || st.bg.goal != nil || st.advisor != nil {
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		control(p, a.ID, "cancel")
	}
}

// frame shows a state of the page (loading, not found) where the page
// goes.
func frame(c *ui.Context, p *nui.Page, body func()) {
	if p.Phone {
		ui.Column(c).Grow(1).Children(func() {
			phoneBack(c, p, nil)
			body()
		})
		return
	}
	nui.Panel(c).Grow(1).Padding(18, 20).Children(body)
}

// desktop lays out the tree, the conversation and the changes side by
// side, by the room there is (LAYOUT.md §4): the changes become a drawer
// before the tree goes, then the tree goes too (its button in the header
// opens it over the conversation).
func desktop(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	row := ui.Row(c).Grow(1).Gap(nui.Gap).MinHeight(0).AlignItems(ui.Stretch)
	space := row.LayoutBounds().W
	if space == 0 {
		ww, _ := c.Size()
		space = ww - nui.NavW - 3*nui.InsetPx
	}
	ww, _ := c.Size()
	bp := nui.BPOf(ww)
	tw, sw := float32(treeW), float32(sideW)
	if bp != nui.BPW {
		tw, sw = 208, 300
	}
	if treeRail {
		tw = railW // rail.go
	}
	fits := func(tree, sd bool, more ...float32) bool {
		s := space
		if tree {
			s -= tw + nui.Gap
		}
		if sd {
			s -= sw + nui.Gap
		}
		for _, x := range more {
			s -= x + nui.Gap
		}
		return s >= minConv
	}
	treeOn := bp >= nui.BPS && fits(true, false) && !bare(d.Agent) // the secretary and the advisor have no tree, no changes
	// The side question docks before the changes do (it is what was just
	// asked for), and goes over the conversation only when it cannot.
	btwDocked := st.btw.open && fits(treeOn, false, sw)
	st.btwFly = st.btw.open && !btwDocked
	var more []float32
	if btwDocked {
		more = append(more, sw)
	}
	sideDocked := side && fits(treeOn, true, more...) && !bare(d.Agent)
	st.sideFly = side && !sideDocked && !bare(d.Agent)
	if treeOn {
		st.treeFly = false
	}
	st.head.col = ""
	row.Children(func() {
		if treeOn {
			treePanel(c, p, d, w, tw) // rail.go
		}
		nui.Panel(c).Grow(1).MinWidth(0).Children(func() {
			header(c, p, st, d, w, !treeOn && !bare(d.Agent))
			conversation(c, p, st, d, w)
		})
		if btwDocked {
			nui.Panel(c).Width(sw).Shrink(0).Label(nui.T("Side question")).Children(func() { sidePanel(c, p, st, d, w) })
		}
		if sideDocked {
			nui.Panel(c).Width(sw).Shrink(0).Label(nui.T("Changes")).Children(func() {
				nui.Scroll(c).Grow(1).Children(func() { changes(c, p, st, d) })
			})
		}
	})
}

// phone is the session on a phone: a back bar with Chat and Changes, the
// header, then the conversation and its composer, or the changes.
func phone(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	ui.Column(c).Grow(1).MinHeight(0).Background(k.SheetBG).Children(func() {
		if bare(d.Agent) {
			st.phoneTab = "chat"
			phoneBack(c, p, nil)
		} else {
			phoneBack(c, p, func() {
				nui.Seg(c, &st.phoneTab, nui.Opts("chat", nui.T("Chat"), "changes", nui.T("Changes")))
			})
		}
		header(c, p, st, d, w, false)
		if st.phoneTab == "changes" {
			nui.Scroll(c).Grow(1).Children(func() { changes(c, p, st, d) })
			return
		}
		conversation(c, p, st, d, w)
	})
}

// phoneBack is the phone's back bar (.backbar), with what goes at its end.
func phoneBack(c *ui.Context, p *nui.Page, end func()) {
	k := nui.Tok(c)
	// The system's bar has the back button, but for a conversation opened
	// with nothing behind it.
	own := !p.SystemBar || !p.Router.CanGoBack()
	if !own && end == nil {
		return
	}
	ui.Row(c).Height(52).Padding(0, 12, 0, 8).Gap(8).Shrink(0).Children(func() {
		if own {
			b := ui.ButtonBase(c).Height(40).Padding(0, 4).Gap(2).TextColor(k.AccentInk).Label(nui.T("Back"))
			b.Children(func() {
				nui.Icon(c, "chevron.left", 18)
				ui.Text(c, nui.T("Back")).FontSize(16)
			})
			if b.Clicked() {
				if p.Router.CanGoBack() {
					p.Back()
				} else {
					p.Replace("/sessions")
				}
			}
		}
		ui.Spacer(c)
		if end != nil {
			end()
		}
	})
}

// overlays are what shows over the page: the drawers of a narrow window,
// the split panel, the rejoin dialog, an image opened larger and the
// message menu.
func overlays(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	if st.treeFly && !p.Phone {
		drawer(c, &st.treeFly, true, 300, nui.T("Agent tree"), func() {
			ui.Column(c).Grow(1).Padding(16, 12).Children(func() { tree(c, p, d, w) })
		})
	}
	if st.sideFly && !p.Phone {
		open := true
		drawer(c, &open, false, 360, nui.T("Changes"), func() {
			nui.Scroll(c).Grow(1).Children(func() { changes(c, p, st, d) })
		})
		if !open {
			side = false
		}
	}
	if st.btw.open && (p.Phone || st.btwFly) {
		sideSheet(c, p, st, d, w)
	}
	if st.bg.open && (p.Phone || st.head.narrow) && len(d.Tasks) > 0 {
		tasksSheet(c, p, st, d)
	}
	reviewDialog(c, p, st, d)
	goalDialog(c, p, st, d)
	askAdvisorDialog(c, p, st, d) // advisor.go
	if st.split != nil {
		splitPanelView(c, p, st, d, w)
	}
	if st.rejoin != nil {
		rejoinView(c, p, st)
	}
	if st.zoom != "" {
		imageDialog(c, p, st)
	}
	forwardDialog(c, p, st)
	_ = k
}

// drawer is a panel over the page from one side (layout.tsx Drawer).
func drawer(c *ui.Context, open *bool, left bool, width float32, label string, body func()) {
	k := nui.Tok(c)
	nui.GuardDialog(c, open, nil, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.ScrimSoft).Padding(nui.BarH+nui.InsetPx, nui.InsetPx, nui.InsetPx, nui.InsetPx)
		if left {
			backdrop.AlignItems(ui.Start)
		} else {
			backdrop.AlignItems(ui.End)
		}
		panel.Width(width).FillHeight().Radius(nui.RPanel).Clip().Background(k.SheetBG).Border(1, k.GlassBorder).
			Shadow(0, 8, 32, 0, k.GlassShadow).Label(label)
		panel.Children(body)
	})
}
