package nui

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The desktop frame of frame.tsx: a glass top bar under the window's
// controls (back and forward, where you are, the sample-workspace pill,
// running and waiting counts, search), the glass navigation panel inset
// from the window's edges, and the stage where pages lay out their glass
// panels. The window is transparent over the system's material
// (vibrancy), under a tint of the appearance; without one (browsers) the
// ambient washes of theme.css are drawn instead.

// BP is a width breakpoint of layout.tsx: W ≥ 1440, S ≥ 1180, C ≥ 900,
// N below (the frame); P is a phone.
type BP int

const (
	BPP BP = iota
	BPN
	BPC
	BPS
	BPW
)

// BPOf is the breakpoint of a content width.
func BPOf(width float32) BP {
	switch {
	case width < 600:
		return BPP
	case width < 900:
		return BPN
	case width < 1180:
		return BPC
	case width < 1440:
		return BPS
	}
	return BPW
}

// navState is the sidebar's: collapsed to the rail (the person's choice
// at S and W), expanded in a narrow window (overlay: N, or C, where it is
// hidden or the rail until asked for; it stands beside the page like any
// other), and which tree rows are open.
type navState struct {
	tree      treeMemo // the agent tree of the last workspace (nav.go)
	collapsed bool
	overlay   bool
	bp        BP
	// closed: sections ("s:projects"), projects ("p:<id>") and agents
	// ("a:<id>") the person closed; opened: agents they opened (agents
	// are closed unless busy).
	closed, opened map[string]bool
	flyout         string // the rail's open flyout: "projects"
	// pageDrag: a page entry was being dragged in the last frame.
	pageDrag bool
	revealed string // the route whose row the tree last scrolled to
	// filter is the tree's filter box (⌘⇧F focuses it); focus asks the
	// box for the focus in its next frame.
	filter string
	focus  bool
	// searching: the box is open (it is a magnifying glass beside the ＋
	// until clicked); grace frames keep it open while it takes the focus.
	searching bool
	grace     int
	// order is where each project and team sorts (placed), and overTree
	// whether the pointer was over the tree, which holds the order still.
	order    map[string]rowOrder
	overTree bool
	// crumb is the top bar's path part whose list is open ("" none).
	crumb string
}

func (n *navState) init() {
	n.closed, n.opened = map[string]bool{}, map[string]bool{}
	n.order = map[string]rowOrder{}
}

// ToggleNav collapses the sidebar to the rail or expands it (⌥⌘S).
func (a *App) ToggleNav() {
	if a.nav.bp <= BPC {
		a.nav.overlay = !a.nav.overlay
	} else {
		a.nav.collapsed = !a.nav.collapsed
	}
}

// Go goes to a page in the desktop window (menus, deep links).
func (a *App) Go(path string) { a.router().Push(path) }

// router is where Go shows a page: the desktop window's router, or on a
// phone the router of the tab that built last (the one the person acts
// in: only the tab shown builds), since each tab keeps its own history
// and the App's router is not on screen there.
func (a *App) router() *ui.Router {
	if r := a.tabRouter; r != nil && a.platform.Phone {
		return r
	}
	return a.Router
}

// View is the desktop window's content.
func (a *App) View(c *ui.Context) {
	buildingShown = nil
	a.builds++
	a.syncEvents()
	a.applyTheme(c)
	// Right-click menus draw in the window, as the app's menu buttons' do
	// (menus.go); the phone's view keeps the system's.
	c.SetMenuPresentation(ui.PopoverMenus)
	k := Tok(c)
	width, _ := c.Size()
	bp := BPOf(width)
	if bp == BPP {
		bp = BPN
	}
	if bp != a.nav.bp {
		a.nav.bp, a.nav.overlay = bp, false
	}
	a.shortcuts(c)
	// A sideways swipe nothing took would go back or forward in the
	// history, as a browser's does: here it left a page by accident. The
	// window takes what is left of it (Leftover, scrollaxis.go); what
	// scrolls sideways takes its own first (Sideways, scrollx.go).
	c.Root().HandleInput(Leftover)
	if c.Vibrancy() {
		c.Root().Background(ui.Transparent)
	}
	ui.Box(c).Fill().Children(func() {
		a.backdrop(c, k)
		rail := !a.nav.overlay && (bp == BPC || (bp >= BPS && a.nav.collapsed))
		hidden := bp == BPN && !a.nav.overlay
		left := float32(InsetPx)
		switch {
		case hidden:
		case rail:
			left += RailW + InsetPx
		default:
			// Expanded is the same at every width: beside the page, which
			// gives it the room (it was drawn over the page in a narrow
			// window, with the page showing through its glass).
			left += NavW + InsetPx
		}
		a.stage(c, left)
		if !hidden {
			a.navPanel(c, rail)
		}
		a.topBar(c, bp, rail || hidden)
		a.newMenuLayer(c, a.Router, false)
		a.overlays(c, true)
	})
}

func (a *App) shortcuts(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		a.OpenPalette()
	}
	if c.Shortcut(ui.Cmd|ui.Alt, ui.KeyS) {
		a.ToggleNav()
	}
	if c.Shortcut(ui.Cmd, ui.KeyN) {
		a.OpenNew(NewAt{})
	}
	if c.Shortcut(ui.Cmd|ui.Shift, ui.KeyF) {
		a.FilterTree()
	}
}

// FilterTree shows the sidebar, its projects open, and puts the focus in
// the tree's filter box (⌘⇧F).
func (a *App) FilterTree() {
	if a.nav.bp <= BPC {
		a.nav.overlay = true
	} else {
		a.nav.collapsed = false
	}
	a.nav.closed["s:projects"] = false
	a.nav.openSearch()
}

// backdrop is what shows behind the panels: the window's tint over the
// system's material, or the ambient washes where there is none.
func (a *App) backdrop(c *ui.Context, k *Tokens) {
	if c.Vibrancy() {
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(k.WindowTint).PassThrough()
		return
	}
	ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Background(k.Ambient[0]).PassThrough().Children(func() {
		wash := func(x, y float32, col ui.Color) {
			ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).PassThrough().RadialGradient(ui.RadialGradient{
				Center: ui.Point{X: x, Y: y},
				Stops:  []ui.GradientStop{{Color: col, At: 0}, {Color: col.Alpha(0), At: 0.6}},
			})
		}
		wash(0.08, 0, k.Ambient[1])
		wash(1, 0.1, k.Ambient[2])
		wash(0.6, 1, k.Ambient[3])
	})
}

// stage holds the page: in one glass panel that scrolls, or laid out by
// the page itself (PageDef.OwnStage).
func (a *App) stage(c *ui.Context, left float32) {
	st := ui.Column(c).Absolute().Top(BarH + InsetPx).Bottom(InsetPx).Left(left).Right(InsetPx).Gap(Gap).MinWidth(0)
	st.Children(func() {
		if a.wsErr != nil && a.ws == nil {
			Panel(c).Grow(1).Children(func() { a.failed(c) })
			return
		}
		a.updatingMark(c)
		if head, _ := splitPath(a.Router.Path()); head != "board" { // the board says it among its notices
			a.hubNotice(c)
		}
		a.Router.View(c, func(r *ui.Route) {
			a.sessionLayout(c, r)
			head, _ := splitPath(r.Path())
			d, ok := Lookup(head)
			{
				// The page's content width, for layouts that follow their
				// own (Room): the stage less the panel's rim and the
				// page's sides, within the page's most.
				ww, wh := c.Size()
				content := ww - left - InsetPx - 2 - 2*PageSide
				if d.MaxWidth > 0 {
					content = min(content, d.MaxWidth)
				}
				setRoom(head, ww, content)
				room.windowH = wh
			}
			if (ok && d.OwnStage) || (!ok && ownStage[head]) {
				ui.Column(c).Grow(1).Gap(Gap).MinHeight(0).Children(func() { a.buildPage(c, r, a.Router, false) })
				return
			}
			Panel(c).Grow(1).Children(func() {
				Scroll(c).Grow(1).Children(func() {
					// At the panel's left on every page (not centred):
					// a page's title and content start where every
					// other page's do; MaxWidth only bounds the right.
					col := PageColumn(c, 24).PaddingRight(PageSide - ScrollGutter).FillWidth()
					if d.MaxWidth > 0 {
						col.MaxWidth(d.MaxWidth + 2*PageSide)
					}
					col.Children(func() {
						a.buildPage(c, r, a.Router, false)
					})
				})
			})
		})
		if td, ok := a.b.(TerminalDock); ok && !a.platform.Phone {
			a.terminalDock(c, td)
		}
	})
}

// SessionColumns reports whether the conversation page shows two or more
// columns (set by the session page).
var SessionColumns func(a *App) bool

// sessionLayout tells the router how much of a conversation's path its
// page keeps: the router builds a page anew for another path, so a click
// in an unfocused column, which makes its conversation the route's, would
// lose its press with the page. While columns show, the page is kept as
// the route goes from one conversation to another ("/session/" a layout);
// alone, as before, each conversation has its own page ("/session/<id>").
// The layout's own view is empty and takes no room.
func (a *App) sessionLayout(c *ui.Context, r *ui.Route) {
	pattern := "/session/{id}/{rest...}"
	if SessionColumns != nil && SessionColumns(a) {
		pattern = "/session/{rest...}"
	}
	if !r.Match(pattern) {
		return
	}
	ui.Box(c).Absolute().Width(0).Height(0).Children(func() {
		r.View(c, func(*ui.Route) {})
	})
}

func (a *App) failed(c *ui.Context) {
	Empty(c, T("Paddock could not read the workspace"), func() {
		Muted(c, ErrText(a.wsErr))
		Btn(c, T("Try again"), "", BtnDefault, BtnMd).OnClick(func() { a.wsErr = nil; a.reloadWorkspace() })
	}).PaddingTop(80)
}

// ── The top bar ─────────────────────────────────────────────

type crumb struct {
	label, to  string
	icon, name string // a logo key before the label (the session's agent)
	// list is what a click on it lists (crumbList): "project", "team"
	// or "agent", of id; "" for a plain part.
	list, id string
}

func (a *App) topBar(c *ui.Context, bp BP, navHidden bool) {
	k := Tok(c)
	bar := c.TitleBar()
	w := a.Workspace()
	head, rest := splitPath(a.Router.Path())
	padLeft := bar.Left + 20
	if bar.Left == 0 && runtime.GOOS != "darwin" && !a.platform.Browser {
		padLeft = 8
	}
	if bar.Left == 0 && a.platform.Browser && !a.platform.Phone {
		// The website's demo stands for the macOS app: its window buttons,
		// drawn where the app leaves them room.
		padLeft = 20 + 3*12 + 2*8 + 20
		defer trafficLights(c)
	}
	row := ui.Row(c).Absolute().Top(0).Left(0).Right(0).Height(BarH).Gap(16).Padding(0, bar.Right+20, 0, padLeft).DragWindow()
	row.Background(k.GlassBG).BorderWidth(0, 0, 1, 0).BorderColor(k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow.Alpha(.5))
	row.Children(func() {
		if m, ok := a.b.(AppMenu); ok && (appMenuOS == "windows" || appMenuOS == "linux") {
			IconBtn(c, "line.3.horizontal", T("Menu"), 16).MarginRight(-8).
				PopoverMenuButton(func(mn *ui.Menu) { appMenu(mn, m.AppMenuItems()) }, MenuLook(c))
		}
		a.navToggle(c, k, !navHidden)
		a.navButtons(c, k)
		// Only a conversation has a path here (项目 › 任务 › Agent, its
		// parts list who is around): every other page says its own
		// title, and the bar saying it again was a second title.
		if head == "session" {
			crumbs := a.crumbs(w, rest)
			if bp == BPN {
				crumbs = crumbs[len(crumbs)-1:]
			}
			a.crumbRow(c, k, crumbs)
		}
		if w != nil && w.Source == "mock" && head != "onboarding" {
			pill := ui.ButtonBase(c).Height(24).Padding(0, 10).Radius(12).Background(k.AccentSoft).MarginLeft(12).Shrink(0).
				Tooltip(T("Sample workspace, nothing runs. Switch to This machine in Settings."))
			if bp < BPS {
				pill.Size(10, 10).Padding(0).Radius(5).Background(k.Accent)
			}
			pill.Children(func() {
				if bp >= BPS {
					ui.Text(c, T("Sample workspace")).FontSize(FSSm).TextColor(k.AccentInk).SingleLine()
				}
			})
			if pill.Clicked() {
				a.Go("/settings")
			}
		}
		if (head == "board" || head == "session") && bp >= BPC && w != nil {
			a.topCounts(c, k, w, head, rest, bp)
		}
		ui.Spacer(c)
		if head != "onboarding" {
			a.pairPhoneButton(c, k, w)
			a.searchBox(c, k, bp)
		}
	})
}

func (a *App) navToggle(c *ui.Context, k *Tokens, shown bool) {
	label := T("Show sidebar")
	if shown {
		label = T("Hide sidebar")
	}
	b := Frost(c, ui.ButtonBase(c).Size(34, 30).Radius(15).Center().Shrink(0).MarginRight(-8)).Label(label).Tooltip(label + " (⌥⌘S)")
	b.TextColor(k.Text)
	if shown {
		b.TextColor(k.AccentInk)
	}
	if b.Hovered() {
		b.Background(k.SegOn)
	}
	b.Children(func() { Icon(c, "sidebar.left", 16) })
	if b.Clicked() {
		a.ToggleNav()
	}
}

func (a *App) navButtons(c *ui.Context, k *Tokens) {
	Frost(c, ui.Row(c).Height(30).Padding(2).Radius(15).Shrink(0)).Label(T("Navigation")).Children(func() {
		btn := func(icon, label string, can bool, do func()) {
			b := ui.ButtonBase(c).Size(32, 26).Radius(13).Center().Disabled(!can).Label(label).Tooltip(label)
			if can {
				b.TextColor(k.Text)
				if b.Hovered() {
					b.Background(k.Hover)
				}
			} else {
				b.TextColor(k.Placeholder).Opacity(.55)
			}
			b.Children(func() { Icon(c, icon, 15) })
			if b.Clicked() {
				do()
			}
		}
		btn("chevron.left", T("Back")+" (⌘[)", a.Router.CanGoBack(), a.Router.Back)
		btn("chevron.right", T("Forward")+" (⌘])", a.Router.CanGoForward(), a.Router.Forward)
	})
}

// RoleName is an agent's name as the pages show it (board.tsx roleName):
// "Lead" for an unnamed lead.
func RoleName(ag client.Agent) string {
	if ag.Role == client.RoleSecretary && (ag.Name == "" || ag.Name == "Secretary Bot" || ag.Name == "General Bot" || ag.NameSource == "system") {
		// the Hub names it in English: the pages say it in their language
		return T("Secretary Bot")
	}
	// The Hub names a lead in the app's language (负责人; 主控 before
	// 0.0.23) and the pages show it as it is; only an old team's English
	// "lead" is still said here.
	if ag.Role == client.RoleHistory && (ag.Name == "负责人" || ag.Name == "主控") {
		return T("Earlier lead")
	}
	if ag.Name == "" || strings.EqualFold(ag.Name, "lead") {
		if ag.Role == client.RoleHistory {
			return T("Earlier lead") // hand-off history, not a second lead
		}
		if ag.Role == client.RoleLead || ag.Name != "" {
			return T("Lead")
		}
		if ag.Name == "" {
			return ag.ID
		}
	}
	return ag.Name
}

// RowName is a conversation row's agent name as the pages show it
// (RoleName): the Hub's "lead" is "Lead" in the views' language.
func RowName(r client.ConversationRow) string {
	return RoleName(client.Agent{ID: r.ID, Name: r.Name, Role: r.Role})
}

// WhoName names who gave an agent its work, for a card's "Task from"
// row: the agent with its program ("Lead · Claude Code"), or the person.
func WhoName(w *client.Workspace, id string) string {
	switch strings.ToLower(id) {
	case "":
		return ""
	case "you", "user", "human", "me":
		return T("You")
	}
	if w != nil {
		for _, x := range w.Agents {
			if x.ID == id {
				if x.ProgramName != "" {
					return RoleName(x) + " · " + x.ProgramName
				}
				return RoleName(x)
			}
		}
	}
	return id
}

// crumbs is a conversation's path: its project, its task, its agent.
func (a *App) crumbs(w *client.Workspace, rest string) []crumb {
	if w == nil {
		return []crumb{{label: TitleOf("session")}}
	}
	ag, task, proj := findAgent(w, rest)
	if ag == nil {
		// one the workspace does not have (its page says so)
		return []crumb{{label: T("Conversations"), to: "/sessions"}}
	}
	var cs []crumb
	if proj != nil {
		cs = append(cs, crumb{label: proj.Name, to: "/board?project=" + proj.ID, list: "project", id: proj.ID})
	} else {
		cs = append(cs, crumb{label: T("Team board"), to: "/board"})
	}
	// A task named after its project (one made from a folder alone) is
	// not said twice: "Downloads › Downloads › Lead".
	if task != nil && (proj == nil || task.Title != proj.Name) {
		to := "/board?task=" + task.ID
		if task.Lead != "" && task.Lead != ag.ID {
			to = "/session/" + task.Lead
		}
		cs = append(cs, crumb{label: task.Title, to: to, list: "team", id: ag.ID})
	}
	name := RoleName(*ag)
	if name == "" {
		name = ag.ProgramName
	}
	return append(cs, crumb{label: name, icon: ag.Icon, name: ag.ProgramName, list: "agent", id: ag.ID})
}

func projectFilter(q string) []string {
	var ids []string
	for _, s := range strings.Split(q, ",") {
		if s != "" {
			ids = append(ids, s)
		}
	}
	return ids
}

// findAgent finds a session's agent, task and project.
func findAgent(w *client.Workspace, id string) (*client.Agent, *client.Task, *client.Project) {
	var ag *client.Agent
	for i := range w.Agents {
		if w.Agents[i].ID == id {
			ag = &w.Agents[i]
		}
	}
	if ag == nil {
		return nil, nil, nil
	}
	var task *client.Task
	for i := range w.Tasks {
		if w.Tasks[i].ID == ag.TaskID {
			task = &w.Tasks[i]
		}
	}
	if task == nil {
		return ag, nil, nil
	}
	for i := range w.Projects {
		if w.Projects[i].ID == task.ProjectID {
			return ag, task, &w.Projects[i]
		}
	}
	return ag, task, nil
}

func (a *App) crumbRow(c *ui.Context, k *Tokens, cs []crumb) {
	ui.Row(c).Gap(4).MinWidth(0).Shrink(1).MarginLeft(8).Label(T("Location")).Children(func() {
		for i, cr := range cs {
			last := i == len(cs)-1
			if i > 0 {
				Icon(c, "chevron.right", 12).TextColor(k.Text3)
			}
			max := 22
			if last {
				max = 32
			}
			label := MidTrunc(cr.label, max)
			content := func() {
				if cr.icon != "" {
					Mark(c, cr.icon, cr.name, 16)
				}
				t := ui.Text(c, label).SingleLine()
				if last {
					t.FontWeight(600).TextColor(k.Text)
				} else {
					t.FontWeight(500).TextColor(k.Text2)
				}
			}
			if cr.list != "" && a.Workspace() != nil {
				// A part that lists who is around it: the project's teams,
				// the team's agents, the agent's own.
				b := ui.ButtonBase(c.Key("crumb:"+cr.list)).Height(28).Padding(0, 6, 0, 8).Gap(6).Radius(RBtn).Tooltip(cr.label).
					Label(T("Show who is around {0}", cr.label))
				if last {
					b.Shrink(1).MinWidth(0)
				} else {
					b.Shrink(0)
				}
				open := a.nav.crumb == cr.list
				if open || b.Hovered() {
					b.Background(k.Hover)
				}
				b.Children(func() {
					content()
					Icon(c, "chevron.down", 9).TextColor(k.Text3).Shrink(0)
				})
				if b.Clicked() {
					if open {
						a.nav.crumb = ""
					} else {
						a.nav.crumb = cr.list
					}
				}
				a.crumbList(c, k, b, cr)
				continue
			}
			if cr.to != "" && !last {
				b := ui.ButtonBase(c).Height(28).Padding(0, 8).Gap(6).Radius(RBtn).Tooltip(cr.label).Shrink(0)
				if b.Hovered() {
					b.Background(k.Hover)
				}
				b.Children(content)
				if b.Clicked() {
					to := cr.to
					a.Go(to)
				}
				continue
			}
			row := ui.Row(c).Height(28).Padding(0, 8).Gap(6).MinWidth(0)
			if last {
				row.Shrink(1)
			} else {
				row.Shrink(0)
			}
			row.Children(content)
		}
	})
}

// MidTrunc shortens a long label in the middle, keeping both ends
// readable (frame.tsx mid).
func MidTrunc(s string, max int) string {
	rs := []rune(s)
	if len(rs) <= max {
		return s
	}
	head := (max - 1) * 6 / 10
	if (max-1)*6%10 != 0 {
		head++
	}
	return string(rs[:head]) + "…" + string(rs[len(rs)-(max-1-head):])
}

// needsYouIn counts the items that need the person (client.NeedsYou) of
// the agents in scope, or of their tasks.
func needsYouIn(w *client.Workspace, scope []client.Agent) int {
	ids, tasks := map[string]bool{}, map[string]bool{}
	for _, x := range scope {
		ids[x.ID] = true
		if x.TaskID != "" {
			tasks[x.TaskID] = true
		}
	}
	n := 0
	for _, it := range w.Attention {
		if it.NeedsYou() && (it.SessionID != "" && ids[it.SessionID] || it.SessionID == "" && tasks[it.TaskID]) {
			n++
		}
	}
	return n
}

func (a *App) topCounts(c *ui.Context, k *Tokens, w *client.Workspace, head, rest string, bp BP) {
	scope := w.Agents
	machine, here := "", false
	if head == "session" {
		ag, task, _ := findAgent(w, rest)
		scope = nil
		if task != nil {
			for _, x := range w.Agents {
				if x.TaskID == task.ID {
					scope = append(scope, x)
				}
			}
		}
		if ag != nil {
			machine, here = AgentMachine(w, ag.Device)
		}
	} else if ids := projectFilter(a.Router.Query("project")); len(ids) > 0 {
		scope = nil
		for _, x := range w.Agents {
			for _, id := range ids {
				if ProjectOf(w, x) == id {
					scope = append(scope, x)
				}
			}
		}
	}
	// running: the same count as the tray's (client.CountsOf: members,
	// starting busy); waiting: the one "needs you" number
	// (client.NeedsYouOf), of the items in scope.
	n := client.CountsOf(scope)
	running := n.Busy()
	waiting := client.NeedsYouOf(w)
	if len(scope) != len(w.Agents) {
		waiting = needsYouIn(w, scope)
	}
	if running == 0 && waiting == 0 && machine == "" {
		return
	}
	pill := func(color ui.Color, n int, word string) {
		label := fmt.Sprint(n)
		if bp == BPW {
			label = T(word, n)
		}
		ui.Row(c).Height(24).Padding(0, 10).Gap(6).Radius(12).Background(k.Well).Shrink(0).Tooltip(T(word, n)).Children(func() {
			Dot(c, color, 7)
			ui.Text(c, label).FontSize(FSSm).TextColor(k.Text2).SingleLine()
		})
	}
	ui.Row(c).Gap(8).Shrink(0).Children(func() {
		if running > 0 && bp >= BPS {
			pill(k.Green, running, "{0} running")
		}
		if waiting > 0 {
			pill(k.Orange, waiting, "{0} need you")
		}
		if machine != "" && bp == BPW {
			ui.Row(c).Gap(4).Children(func() {
				Icon(c, "device", 13).TextColor(k.Text3)
				ui.Text(c, machine).FontSize(FSSm).TextColor(k.Text2).SingleLine()
				if here {
					ThisMachineTag(c)
				}
			})
		}
	})
}

func (a *App) searchBox(c *ui.Context, k *Tokens, bp BP) {
	tip := T("Search agents, conversations, messages…") + " (⌘K)"
	if bp < BPS {
		if IconBtn(c, "magnifyingglass", T("Search"), 16).Tooltip(tip).Clicked() {
			a.OpenPalette()
		}
		return
	}
	width := float32(180)
	if bp == BPW {
		width = 220
	}
	b := ui.ButtonBase(c).Width(width).Height(32).Padding(0, 8, 0, 10).Gap(8).Radius(RBtn).Background(k.Well).Shrink(0).
		Justify(ui.Start).Label(T("Search")).Tooltip(tip)
	if b.Hovered() {
		b.Background(k.Hover.Mix(k.Well, .5))
	}
	b.Children(func() {
		Icon(c, "magnifyingglass", 15).TextColor(k.Text3)
		ui.Text(c, T("Search")).TextColor(k.Placeholder).Grow(1).SingleLine()
		ui.Text(c, "⌘K").FontSize(FSXs).TextColor(k.Text3).Padding(1, 6).Radius(4).Background(k.Well)
	})
	if b.Clicked() {
		a.OpenPalette()
	}
}

// ── Overlays: toasts and the palette ───────────────────────

// overlays draws the palette, the lists' sheets and a toast. On the
// desktop (top) the toast shows under the top bar, where the page's head
// is, not over the last rows of a long page; on a phone over the bottom.
func (a *App) overlays(c *ui.Context, top bool) {
	menuCloser(c) // sheetgrip.go
	a.paletteView(c)
	a.listOverlays(c)
	a.cleanOverlay(c)
	if GoalOverlay != nil {
		GoalOverlay(c, a)
	}
	if a.toast.msg == "" {
		return
	}
	now := time.Now()
	if now.After(a.toast.until) {
		a.toast = toastState{}
		return
	}
	c.After(a.toast.until.Sub(now))
	k := Tok(c)
	ui.Overlay(c, func() {
		// A row across the window that passes the pointer through, the
		// toast in its middle at the width of its words.
		row := ui.Row(c).Absolute().Left(16).Right(16).Justify(ui.Center).PassThrough()
		if top {
			row.Top(BarH + InsetPx + 8)
		} else {
			// Over the phone's tab bar, not under it.
			_, _, sb, _ := c.SafeArea()
			row.Bottom(24 + sb)
		}
		row.Children(func() {
			Glass(c, ui.Row(c).MaxWidth(520).Padding(10, 16).Gap(12).Radius(RTile).AlignItems(ui.Center)).
				Background(k.SheetBG.Alpha(.96)).Children(func() {
				ui.Text(c, a.toast.msg).TextColor(k.Text).Shrink(1).MinWidth(0)
				if a.toast.act2 != nil {
					if Btn(c, a.toast.label2, "", BtnGhost, BtnSm).Clicked() {
						act := a.toast.act2
						a.toast = toastState{}
						act()
					}
				}
				if a.toast.act != nil {
					if Btn(c, a.toast.label, "", BtnGhost, BtnSm).Clicked() {
						act := a.toast.act
						a.toast = toastState{}
						act()
					}
				}
			})
		})
	})
}

// trafficLights draws macOS's window buttons, for the browser build, which
// has none (the website's demo shows the macOS app).
func trafficLights(c *ui.Context) {
	ui.Row(c).Absolute().Top((BarH - 12) / 2).Left(20).Gap(8).PassThrough().Children(func() {
		for i, col := range []ui.Color{ui.RGB(0xff, 0x5f, 0x57), ui.RGB(0xfe, 0xbc, 0x2e), ui.RGB(0x28, 0xc8, 0x40)} {
			ui.Box(c.Key(i)).Size(12, 12).Radius(6).Background(col).Border(.5, ui.RGBA(0, 0, 0, .25))
		}
	})
}

// appMenuOS is the system whose top bar has the ☰ (a test sets it).
var appMenuOS = runtime.GOOS

// appMenu draws the app's menu (AppMenu) as a drawn menu: its items with
// their shortcuts at their end, its submenus, its lines.
func appMenu(m *ui.Menu, items []AppMenuItem) {
	for i, it := range items {
		id := fmt.Sprint("app-menu-", i, "-", it.Label)
		switch {
		case it.Sep:
			m.Separator()
		case it.Sub != nil:
			sub := it.Sub
			m.Submenu(it.Label, func(m *ui.Menu) { appMenu(m, sub) }).ID(id)
		default:
			x := m.Item(it.Label).ID(id)
			if it.Keys != "" {
				x.Trailing(it.Keys)
			}
			if x.Chosen() && it.Run != nil {
				it.Run()
			}
		}
	}
}
