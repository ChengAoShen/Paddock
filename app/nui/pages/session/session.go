// Package session is the native session page (frontend/src/pages/
// session.tsx and split.tsx): the conversation (user bubbles, the agent's Markdown streaming, thinking,
// tool calls, sub-agents, approvals, deliverables, checkpoints, splits),
// the composer, the worktree's changes, and splitting a conversation into
// lines.
//
// The team's agents are the sidebar's tree (nui/nav.go), not a column here.
//
// Files: session.go lays out the page (desktop and phone), columns.go the
// row of conversations, head.go the header and its menu, items.go the
// timeline, dock.go the strips over the composer (approval, plan, queue,
// work),
// composer.go the composer, changes.go the changes panel, find.go the
// search in the conversation, actions.go a message's actions, split.go the
// split cards, panel and rejoin dialog, files.go images and attachments,
// side.go the side question ("/btw") and its panel, background.go the
// background tasks, Codex's reviews and its goal.
package session

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "session", Title: "Conversation", OwnStage: true, PhoneScreen: true, View: view})
}

// state is one session's page state. It outlives the page (package-level,
// by session id), so a draft and the folds opened survive going elsewhere
// and coming back, as the web keeps them in the page.
type state struct {
	// followSig, followAt, followBusy: what the conversation's end last
	// showed and when, for followGlide (follow.go).
	followSig         int
	followAt          time.Time
	followBusy        bool
	secretaryOutcomes map[string]string
	id                string
	// colID is the column a sub-agent's conversation shows in when that
	// is not its own id (a column opened before 0.0.22: subview.go).
	colID string
	// dir is the session's directory: paths under it show without it.
	dir string
	// marks are the answered approvals on their calls' rows, by item id
	// (approvalmarks.go).
	marks map[string]apMark
	list  ui.ListState
	md    markdown.Options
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
	planOpen bool   // the plan's list, open under its line (dock.go)
	sideFly  bool   // the changes over the conversation
	btwFly   bool   // the side question over the conversation (no room beside it)

	comp composer
	head headState
	chg  changesState
	find findState
	btw  btwState    // the side question panel (side.go)
	sel  selectState // a reply opened to select from (selecttext.go)
	bg   bgState     // the background tasks, the review and goal dialogs (background.go)

	advisor *advisorAsk // "Ask the advisor…", while open (advisor.go)

	// The image viewer (viewer.go): its state, the items it reads the
	// conversation's images from (as last drawn) and the set it built.
	viewer  kit.Viewer
	viewSrc []client.Item
	vset    viewerSet

	split      *splitPanel // the split panel, while open
	splitStart bool        // its lines are still to ask for
	rejoin     *rejoinDialog

	// The selection in the conversation, as of the last frame: its text
	// and the items it covers.
	selText  string
	selItems []string
	// selShown: the selection is done and can be split out (the header's
	// "Split out").
	selShown bool

	mdTok *nui.Tokens // the tokens md.Theme was made for
	// usedAt is when the state was last asked for (trimStates).
	usedAt time.Time
	// seen is the last reply's length when first shown (streaming).
	seen map[string]int

	// Where the conversation runs, as of the last frame, and the question
	// a localhost link asks when that is another machine (forward.go).
	runs elsewhere
	// filesHere says the conversation's files are on this machine: a
	// path its text names can be shown in Finder (filelinks.go).
	filesHere bool
	// home is the home folder of the machine the conversation runs on
	// ("" when unknown): its tool calls' paths show it as ~ (toolrun.go).
	home    string
	forward *forwardAsk

	// The message menu (right-click on an item, or its bar's button, or a
	// phone's long press): the item it is open on.
	menuItem string
	menuOpen bool

	// apGo is the approval whose card the list goes to in the next frame
	// (the approval strip's Show, dock.go), by its id.
	apGo string
	// apSheet is the approval shown on a sheet over this conversation (a
	// teammate's, or one whose card is not among the items), by its id.
	apSheet      string
	approvalLink string
	// latest is the latest finished reply, whose actions always show.
	latest string
}

// stateOf is a session's page state.
func stateOf(a *nui.App, id string) *state {
	now := time.Now()
	st := pageStateOf(a).states[id]
	if st == nil {
		st = &state{id: id, open: map[string]bool{}, phoneTab: "chat"}
		st.md.ShareSelection = true
		st.mdSoft.ShareSelection = true
		pageStateOf(a).states[id] = st
		pageStateOf(a).statesTrimmed = time.Time{} // one more: trim now
	}
	st.usedAt = now
	trimStates(a, now)
	return st
}

// States outlive their pages for the draft and the folds opened, but what
// they cache for drawing (the Markdown views' images and layouts, the
// older messages read from the Hub) was kept for every conversation ever
// opened, for the life of the process. A state lets that go once it has
// not shown for stateIdle, or once stateKeep others showed after it (a
// person going through many conversations in a few minutes held 1.5–3 MB
// for each); it is made again when the conversation shows. One shown now
// (in a column) is used every frame and so is never let go.
const (
	stateIdle  = 10 * time.Minute
	stateKeep  = 4
	stateShown = 5 * time.Second
)

func trimStates(a *nui.App, now time.Time) {
	ps := pageStateOf(a)
	if now.Sub(ps.statesTrimmed) < time.Minute {
		return
	}
	ps.statesTrimmed = now
	byUse := make([]*state, 0, len(ps.states))
	for _, st := range ps.states {
		byUse = append(byUse, st)
	}
	slices.SortFunc(byUse, func(x, y *state) int { return y.usedAt.Compare(x.usedAt) })
	for i, st := range byUse {
		idle := now.Sub(st.usedAt)
		if st.loadingOlder {
			continue // older items on the way join what it holds
		}
		if idle >= stateIdle || (i >= stateKeep && idle >= stateShown) {
			st.trim()
		}
	}
}

// trim lets go what a state caches for drawing, keeping what the person
// made (the draft, the folds opened, where the list was).
func (st *state) trim() {
	st.md = markdown.Options{ShareSelection: st.md.ShareSelection}
	st.mdSoft = markdown.Options{ShareSelection: st.mdSoft.ShareSelection}
	st.mdTok = nil
	st.earlier, st.noMore, st.seen = nil, false, nil
	if st.btw.items != nil {
		st.btw.items.trim() // the side question's (side.go sets its theme each frame)
	}
}

// side: the changes panel docked beside the conversation (the web keeps it
// in localStorage: one choice for every session).

// sideFile is the deliverable the side panel shows in place of the changes
// ("" for the changes): a deliverable card of the conversation opened it.

// closeSide closes the side panel (the changes or a deliverable).
func closeSide(a *nui.App) { pageStateOf(a).side, pageStateOf(a).sideFile = false, "" }

// Panel widths (layout.tsx usePanelWidth's defaults).
const (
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
	if !p.Phone {
		cs := columnsOf(p.App) // columns.go
		cs.sync(p.App, id)
		if len(cs.ids) > 1 {
			columns(c, p, cs, w)
			return
		}
	}
	if _, _, ok := parseSubColumn(id); ok {
		// A sub-agent's record left alone when its parent's column closed.
		nui.Panel(c).Grow(1).Children(func() { subRecord(c, p, id, w) })
		return
	}
	d := loadDetail(p, id)
	if !d.Ready {
		frame(c, p, func() { nui.Loading(c) })
		return
	}
	if d.Value == nil && secretaryOff(w, id) {
		// /session/secretary with the Bot off: not an error, what it does
		// once on and what turns it on, as the Overview widget says it
		// (not "Not on" over a button 打开).
		p.SetTitle(nui.T("Secretary Bot"))
		frame(c, p, func() {
			nui.Empty(c, nui.T("It watches every team once it is on; it uses quota only then."), func() {
				if nui.Can(w, "full") {
					label, route := nui.SecretaryOffAction(w)
					if nui.Btn(c, label, "", nui.BtnDefault, nui.BtnSm).Clicked() {
						p.Go(route)
					}
				}
				if nui.Btn(c, nui.T("Secretary Bot settings"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
					p.Go("/settings?section=secretary")
				}
			})
		})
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
	st := stateOf(p.App, id)
	shown(c, p, st, det, w, true)
	if p.Phone {
		phone(c, p, st, det, w)
	} else {
		desktop(c, p, st, det, w)
	}
	overlays(c, p, st, det, w)
	closeSideOnEscape(c, p, st, det)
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
	if focused {
		if link := p.Query("approval"); link != st.approvalLink {
			st.approvalLink, st.apGo = link, link
		}
	}
	st.dir = det.Agent.Dir
	// the home folder of the machine it runs on: its paths show as ~/…
	st.home = nui.MachineHome(p.App, w, det.Agent.Device, det.Agent.Dir)
	p.App.SessionShown(det.Agent.ID)
	if sub := p.App.TakeSubSeek(det.Agent.ID); sub != "" {
		// A sub-agent the workspace did not know yet, opened from
		// anywhere (nui.OpenAgent asks for its card): on the desktop its
		// own conversation, read-only, beside this one (subview.go); else
		// its card here.
		if id := subCardOf(det, w, sub); id != "" {
			if own := subOf(det, w, id); !p.Phone && own != "" {
				openBeside(p.App, own)
			} else {
				st.find.show = id // items.go opens it and scrolls to it
			}
		}
	}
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
	if pageStateOf(p.App).side && !bare(det.Agent) && !p.Phone && c.Shortcut(ui.Cmd, ui.KeyW) { // the menu's ⌘W, where the menu bar does not take it
		closeSide(p.App)
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyB) {
		st.btw.open = !st.btw.open
	}
}

func stopOnEscape(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	a := d.Agent
	if !(d.Busy || a.Status == client.StatusRunning) || a.Role == client.RoleSubagent || !escapeFree(p, st, d) {
		return
	}
	if c.Shortcut(0, ui.KeyEscape) {
		control(p, a.ID, "cancel")
	}
}

// escapeFree: nothing else has a use for Escape (see stopOnEscape).
func escapeFree(p *nui.Page, st *state, d *client.SessionDetail) bool {
	return !(p.Phone || st.find.open || st.split != nil || st.rejoin != nil || st.head.confirm != nil ||
		st.viewer.Open || st.menuOpen || st.comp.menuShown(d) || st.btw.open || st.bg.open || st.bg.review != nil || st.bg.goal != nil || st.bg.fork != nil || st.advisor != nil)
}

// closeSideOnEscape: Escape closes the side panel, ahead of stopping the
// turn (it is the one thing in view that Escape is for).
func closeSideOnEscape(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	if pageStateOf(p.App).side && !bare(d.Agent) && escapeFree(p, st, d) && c.Shortcut(0, ui.KeyEscape) {
		closeSide(p.App)
	}
}

// frame shows a state of the page (loading, not found) where the page
// goes.
func frame(c *ui.Context, p *nui.Page, body func()) {
	if p.Phone {
		ui.Column(c).Grow(1).Children(func() {
			phoneBack(c, p)
			body()
		})
		return
	}
	nui.Panel(c).Grow(1).Padding(18, 20).Children(body)
}

// desktop lays out the conversation and the changes side by side, by the
// room there is (LAYOUT.md §4): the changes become a drawer where they do
// not fit.
func desktop(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	row := ui.Row(c).Grow(1).Gap(nui.Gap).MinHeight(0).AlignItems(ui.Stretch)
	space := row.LayoutBounds().W
	ww, _ := c.Size()
	if space == 0 {
		space = ww - nui.NavW - 3*nui.InsetPx
	}
	sw := float32(sideW)
	if nui.BPOf(ww) != nui.BPW {
		sw = 300
	}
	fits := func(more ...float32) bool {
		s := space
		for _, x := range more {
			s -= x + nui.Gap
		}
		return s >= minConv
	}
	// The side question docks before the changes do (it is what was just
	// asked for), and goes over the conversation only when it cannot.
	btwDocked := st.btw.open && fits(sw)
	st.btwFly = st.btw.open && !btwDocked
	more := []float32{sw}
	if btwDocked {
		more = append(more, sw)
	}
	sideDocked := pageStateOf(p.App).side && fits(more...) && !bare(d.Agent) // the secretary and the advisor have no changes
	st.sideFly = pageStateOf(p.App).side && !sideDocked && !bare(d.Agent)
	st.head.col = ""
	row.Children(func() {
		panel := nui.Panel(c).Grow(1).MinWidth(0)
		panel.Children(func() {
			header(c, p, st, d, w)
			conversation(c, p, st, d, w, panel)
		})
		if btwDocked {
			nui.Panel(c).Width(sw).Shrink(0).Label(nui.T("Side question")).Children(func() { sidePanel(c, p, st, d, w) })
		}
		if sideDocked {
			nui.Panel(c).Width(sw).Shrink(0).Label(nui.T("Changes")).Children(func() { sideBody(c, p, st, d, w) })
		}
	})
}

// phone is the session on a phone: a back bar (where the system's bar has
// no back button), the header with Chat and Changes in it, then the
// conversation and its composer, or the changes.
func phone(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	panel := ui.Column(c).Grow(1).MinHeight(0).Background(k.SheetBG)
	panel.Children(func() {
		if bare(d.Agent) {
			st.phoneTab = "chat"
		}
		phoneBack(c, p)
		header(c, p, st, d, w)
		if st.phoneTab == "changes" {
			nui.Scroll(c).Grow(1).Children(func() { changes(c, p, st, d) })
			return
		}
		conversation(c, p, st, d, w, panel)
	})
}

// phoneBack is the phone's back bar (.backbar), where the system's bar has
// no back button: without that bar, or for a conversation opened with
// nothing behind it. Chat and Changes are in the header (headSwitch).
func phoneBack(c *ui.Context, p *nui.Page) {
	k := nui.Tok(c)
	if p.SystemBar && p.Router.CanGoBack() {
		return
	}
	ui.Row(c).Height(52).Padding(0, 12, 0, 8).Gap(8).Shrink(0).Children(func() {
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
	})
}

// overlays are what shows over the page: the drawers of a narrow window,
// the split panel, the rejoin dialog, an image opened larger and the
// message menu.
func overlays(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	if st.sideFly && !p.Phone {
		open := true
		drawer(c, &open, 360, nui.T("Changes"), func() { sideBody(c, p, st, d, w) })
		if !open {
			closeSide(p.App)
		}
	}
	if st.btw.open && (p.Phone || st.btwFly) {
		sideSheet(c, p, st, d, w)
	}
	if st.bg.open && (p.Phone || st.head.narrow) && len(d.Tasks) > 0 {
		tasksSheet(c, p, st, d)
	}
	reviewSheetView(c, p, st, d, w) // review.go
	forkDialog(c, p, st, d)         // fork.go
	goalDialog(c, p, st, d)
	askAdvisorDialog(c, p, st, d) // advisor.go
	if st.split != nil {
		splitPanelView(c, p, st, d, w)
	}
	if st.rejoin != nil {
		rejoinView(c, p, st)
	}
	if st.viewer.Open {
		imageViewer(c, p, st, w)
	} else if sub := st.btw.items; st.btw.open && sub != nil && sub.viewer.Open {
		imageViewer(c, p, sub, w)
	}
	forwardDialog(c, p, st)
	selectSheet(c, p, st) // over the side question's sheet
}

// findAgent is the agent of all with id.
func findAgent(all []client.Agent, id string) (client.Agent, bool) {
	for _, a := range all {
		if a.ID == id {
			return a, true
		}
	}
	return client.Agent{}, false
}

// drawer is a panel over the page from the right (layout.tsx Drawer).
func drawer(c *ui.Context, open *bool, width float32, label string, body func()) {
	k := nui.Tok(c)
	nui.GuardDialog(c, open, nil, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.ScrimSoft).Padding(nui.BarH+nui.InsetPx, nui.InsetPx, nui.InsetPx, nui.InsetPx).AlignItems(ui.End)
		kit.DialogPanel(c, panel.Width(width).FillHeight(), nui.RPanel).Clip().Label(label)
		panel.Children(body)
	})
}
