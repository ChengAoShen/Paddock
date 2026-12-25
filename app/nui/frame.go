package nui

import (
	"fmt"
	"runtime"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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

// Go goes to a page in the desktop window (menus, deep links).
func (a *App) Go(path string) { a.router().Push(path) }

// router is where Go shows a page: the desktop window's router, or on a
// phone the router of the tab that built last (the one the person acts
// in: only the tab shown builds), since each tab keeps its own history
// and the App's router is not on screen there.
func (a *App) router() *ui.Router {
	if r := a.tabRouter; r != nil {
		return r
	}
	return a.Router
}

// View is the desktop window's content.
func (a *App) View() { a.Root(a.desktop) }

func (a *App) desktop() {
	c := ui.Current()
	// Right-click menus of the toolkit's own (a text field's) draw in the
	// window, as the app's menus do; the phone's view keeps the system's.
	c.SetMenuPresentation(ui.PopoverMenus)
	a.nav.welcome = func() bool { head, _ := splitPath(a.Router.Path()); return head == "onboarding" }
	size := c.Size()
	bp := func() BP { return max(BPOf(size.Get().Width), BPN) }
	a.nav.bp.Set(ui.Untrack(bp)) // known from the first frame
	ui.Watch(bp, func(bp, was BP) {
		if a.nav.bp.Set(bp); was != 0 && bp != was {
			a.nav.overlay.Set(false)
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyK, a.OpenPalette)
	ui.Shortcut(ui.Cmd|ui.Alt, ui.KeyS, a.ToggleNav)
	ui.Shortcut(ui.Cmd, ui.KeyN, func() { a.OpenNew(NewAt{}) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyF, a.FilterTree)
	// A sideways swipe nothing took would go back or forward in the
	// history, as a browser's does: here it left a page by accident. The
	// window takes what is left of it (Leftover, scrollaxis.go); what
	// scrolls sideways takes its own first (Sideways, scrollx.go).
	c.Root().OnScroll(Leftover).Style(s.When(c.Vibrancy().Get, s.Background(s.Transparent)))
	ui.Box().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		a.backdrop()
		a.stage()
		ui.Show(func() bool { return !a.nav.hidden() }, func() {
			ui.DynamicOn(a.nav.rail, a.navPanel)
		})
		a.topBar()
		a.newMenuLayer(a.Router, false)
		a.overlays(a.Router, true)
	})
}

// fillAll covers the element around it.
var fillAll = s.Of(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0))

// backdrop is what shows behind the panels: the window's tint over the
// system's material, or the ambient washes where there is none.
func (a *App) backdrop() {
	k := Tok()
	ui.Show(ui.Current().Vibrancy().Get, func() {
		ui.Box().Style(fillAll, s.Background(k.WindowTint)).PassThrough(true)
	}, func() {
		ui.Box().Style(fillAll, s.Background(k.Ambient[0])).PassThrough(true).Children(func() {
			wash := func(x, y float32, col s.Color) {
				ui.Box().Style(fillAll, ui.GradientFill(ui.RadialGradient{
					Center: ui.Point{X: x, Y: y},
					Stops:  []ui.GradientStop{{Color: col, At: 0}, {Color: col.Alpha(0), At: 0.6}},
				})).PassThrough(true)
			}
			wash(0.08, 0, k.Ambient[1])
			wash(1, 0.1, k.Ambient[2])
			wash(0.6, 1, k.Ambient[3])
		})
	})
}

// stage holds the page: in one glass panel that scrolls, or laid out by
// the page itself (PageDef.OwnStage).
func (a *App) stage() {
	size := ui.Current().Size()
	ui.Column().Style(s.Position(s.Absolute), s.Top(BarH+InsetPx), s.Bottom(InsetPx), s.Left(a.nav.left), s.Right(InsetPx), s.Gap(Gap), s.MinWidth(0)).Children(func() {
		ui.Show(func() bool { return a.wsErr.Get() != nil && a.Workspace() == nil }, func() {
			Panel().Style(s.Grow(1)).Children(a.failed)
			return
		}, func() {
			a.updatingMark()
			ui.Show(func() bool { head, _ := splitPath(a.Router.Path()); return head != "board" }, a.hubNotice) // the board says it among its notices
			a.Router.View(func(r *ui.Route) {
				a.sessionLayout(r)
				head, _ := splitPath(r.Path())
				d, ok := Lookup(head)
				// The page's content: the stage less the panel's rim and the
				// page's sides, within the page's most.
				p := a.newPage(r, a.Router, func() float32 {
					w := size.Get().Width - a.nav.left() - InsetPx - 2 - 2*PageSide
					if d.MaxWidth > 0 {
						w = min(w, d.MaxWidth)
					}
					return w
				})
				if (ok && d.OwnStage) || (!ok && ownStage[head]) {
					ui.Column().Style(s.Grow(1), s.Gap(Gap), s.MinHeight(0)).Children(p.makePage)
					return
				}
				Panel().Style(s.Grow(1)).Children(func() {
					Vertical(ui.ScrollView(), a.scrollOf(r.Path())).Style(s.Padding(0, ScrollGutter, 0, 0), s.Grow(1)).Children(func() {
						// At the panel's left on every page (not centred):
						// a page's title and content start where every
						// other page's do; MaxWidth only bounds the right.
						col := PageColumn(24).Style(s.Padding(PageTop, PageSide-ScrollGutter, 24, PageSide), s.Width(s.Fill))
						if d.MaxWidth > 0 {
							col.Style(s.MaxWidth(d.MaxWidth + 2*PageSide))
						}
						col.Children(p.makePage)
					})
				})
			})
			if td, ok := a.b.(TerminalDock); ok && !a.platform.Phone {
				a.terminalDock(td)
			}
		})
	})
}

// scrollOf is where the page of path is scrolled to: it outlives the page
// made anew in another language.
func (a *App) scrollOf(path string) *ui.ScrollState {
	st := a.scrolls[path]
	if st == nil {
		st = ui.NewScrollState()
		a.scrolls[path] = st
	}
	return st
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
func (a *App) sessionLayout(r *ui.Route) {
	pattern := "/session/{id}/{rest...}"
	if SessionColumns != nil && SessionColumns(a) {
		pattern = "/session/{rest...}"
	}
	if !r.Match(pattern) {
		return
	}
	ui.Box().Style(s.Position(s.Absolute), s.Width(0), s.Height(0)).Children(func() {
		r.View(func(*ui.Route) {})
	})
}

func (a *App) failed() {
	Empty(T("Paddock could not read the workspace"), func() {
		Muted(func() string {
			if err := a.wsErr.Get(); err != nil {
				return ErrText(err)
			}
			return ""
		})
		Btn(T("Try again"), "", BtnDefault, BtnMd).OnClick(func() {
			a.wsErr.Set(nil)
			a.reloadWorkspace()
		})
	}).Style(s.Padding(80, 0, 0, 0))
}

// ── The top bar ─────────────────────────────────────────────

type crumb struct {
	label, to  string
	icon, name string // a logo key before the label (the session's agent)
	// list is what a click on it lists (crumbList): "project", "team"
	// or "agent", of id; "" for a plain part.
	list, id string
}

func (a *App) topBar() {
	c := ui.Current()
	k := Tok()
	bar := c.TitleBar()
	demo := a.platform.Browser && !a.platform.Phone && ui.Untrack(func() bool { return bar.Get().Left == 0 })
	pad := func() s.Edges {
		b := bar.Get()
		left := b.Left + 20
		switch {
		case b.Left != 0:
		case demo:
			// The website's demo stands for the macOS app: its window
			// buttons, drawn where the app leaves them room.
			left = 20 + 3*12 + 2*8 + 20
		case runtime.GOOS != "darwin" && !a.platform.Browser:
			left = 8
		}
		return s.Pad(0, b.Right+20, 0, left)
	}
	head := ui.NewMemo(func() string { h, _ := splitPath(a.Router.Path()); return h })
	wide := func(at BP) func() bool { return func() bool { return a.nav.bp.Get() >= at } }
	ui.Row().Style(s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Height(BarH), s.Gap(16), s.Padding(pad),
		s.Background(k.GlassBG), s.BorderWidth(0, 0, 1, 0), s.BorderColor(k.GlassBorder), s.Shadow(s.BoxShadow{Y: 8, Blur: 32, Color: k.GlassShadow.Alpha(.5)})).DragWindow().Children(func() {
		if m, ok := a.b.(AppMenu); ok && (appMenuOS == "windows" || appMenuOS == "linux") {
			MenuButton(IconBtn("line.3.horizontal", T("Menu"), 16).Style(s.Margin(0, -8, 0, 0)), func(mn *Menu) { appMenu(mn, m.AppMenuItems()) })
		}
		// The welcome leads one way: nothing in the window leads out of it.
		ui.Show(func() bool { return !a.nav.welcome() }, func() {
			a.navToggle()
			a.navButtons()
		})
		// Only a conversation has a path here (项目 › 任务 › Agent, its
		// parts list who is around): every other page says its own
		// title, and the bar saying it again was a second title.
		ui.Show(func() bool { return head.Get() == "session" }, a.crumbRow)
		sample := Pick(a, func(w *client.Workspace) bool { return w.Source == "mock" })
		ui.Show(func() bool { return sample.Get() && head.Get() != "onboarding" }, func() {
			ui.ButtonBase().Style(s.Width(10), s.Height(10), s.Padding(0), s.Radius(5), s.Background(k.Accent), s.Margin(0, 0, 0, 12), s.NoShrink(true),
				s.When(wide(BPS), s.Width(s.Auto), s.Height(24), s.Padding(0, 10), s.Radius(12), s.Background(k.AccentSoft))).
				Label(T("Sample workspace")).Tooltip(T("Sample workspace, nothing runs. Switch to This machine in Settings.")).Children(func() {
				ui.Show(wide(BPS), func() {
					ui.Text(T("Sample workspace")).Style(s.FontSize(FSSm), s.TextColor(k.AccentInk), s.SingleLine(true))
				})
			}).OnClick(func() { a.Go("/settings") })
		})
		ui.Show(func() bool { return !a.nav.welcome() }, a.topCounts)
		ui.Spacer()
		ui.Show(func() bool { return head.Get() != "onboarding" }, func() {
			a.pairPhoneButton()
			a.searchBox()
			a.newButton()
		})
	})
	if demo {
		trafficLights()
	}
}

func (a *App) navToggle() {
	k := Tok()
	shown := func() bool { return !a.nav.hidden() && !a.nav.rail() }
	label := func() string {
		if shown() {
			return T("Hide sidebar")
		}
		return T("Show sidebar")
	}
	Frost(ui.ButtonBase().Style(s.Width(34), s.Height(30), s.Radius(15), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Margin(0, -8, 0, 0))).
		Style(s.TextColor(k.Text), s.When(shown, s.TextColor(k.AccentInk)), s.Hover(s.Background(k.SegOn))).
		Label(label).Tooltip(func() string { return label() + KeysText(" (⌥⌘S)") }).
		Children(func() { Icon("sidebar.left", 16) }).OnClick(a.ToggleNav)
}

func (a *App) navButtons() {
	k := Tok()
	Frost(ui.Row().Style(s.Height(30), s.Padding(2), s.Radius(15), s.NoShrink(true))).Label(T("Navigation")).Children(func() {
		btn := func(icon, label string, can func() bool, do func()) {
			ui.ButtonBase().Style(s.Width(32), s.Height(26), s.Radius(13), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.Text), s.Hover(s.Background(k.Hover)),
				s.Disabled(s.TextColor(k.Placeholder), s.Opacity(.55*.5), s.Background(s.Transparent))).
				Disabled(func() bool { return !can() }).Label(label).Tooltip(label).
				Children(func() { Icon(icon, 15) }).OnClick(do)
		}
		btn("chevron.left", T("Back")+KeysText(" (⌘[)"), a.Router.CanGoBack, a.Router.Back)
		btn("chevron.right", T("Forward")+KeysText(" (⌘])"), a.Router.CanGoForward, a.Router.Forward)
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
	for _, id := range strings.Split(q, ",") {
		if id != "" {
			ids = append(ids, id)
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

// crumbRow is a conversation's path. Its parts list who is around it: the
// project's teams, the team's agents, the agent's own.
func (a *App) crumbRow() {
	k := Tok()
	type part struct {
		crumb
		first, last bool
	}
	parts := ui.NewMemoFunc(func() []part {
		_, rest := splitPath(a.Router.Path())
		cs := a.crumbs(a.Workspace(), rest)
		if a.nav.bp.Get() == BPN {
			cs = cs[len(cs)-1:]
		}
		out := make([]part, len(cs))
		for i, c := range cs {
			out[i] = part{c, i == 0, i == len(cs)-1}
		}
		return out
	}, slices.Equal[[]part])
	ui.OnCleanup(func() { a.nav.crumb.Set("") })
	ui.Row().Style(s.Gap(4), s.MinWidth(0), s.Shrink(1), s.Margin(0, 0, 0, 8)).Label(T("Location")).Children(func() {
		ui.For(parts, func(p part) string { return p.list + "|" + p.to }, func(p part) {
			if !p.first {
				Icon("chevron.right", 12).Style(s.TextColor(k.Text3))
			}
			look, most := s.Of(s.FontWeight(500), s.TextColor(k.Text2), s.NoShrink(true)), 22
			if p.last {
				look, most = s.Of(s.FontWeight(600), s.TextColor(k.Text), s.Shrink(1), s.MinWidth(0)), 32
			}
			content := func() {
				if p.icon != "" {
					Mark(p.icon, p.name, 16)
				}
				ui.Text(MidTrunc(p.label, most)).Style(s.SingleLine(true))
			}
			base := s.Of(s.Height(28), s.Padding(0, 8), s.Gap(6), s.Radius(RBtn), look)
			switch {
			case p.list != "" && a.ws.Peek() != nil:
				open := func() bool { return a.nav.crumb.Get() == p.list }
				b := ui.ButtonBase().Style(base, s.Padding(0, 6, 0, 8), s.Hover(s.Background(k.Hover)), s.When(open, s.Background(k.Hover))).Tooltip(p.label).
					Label(T("Show who is around {0}", p.label)).Children(func() {
					content()
					Icon("chevron.down", 9).Style(s.TextColor(k.Text3), s.NoShrink(true))
				}).OnClick(func() {
					if a.nav.crumb.Peek() == p.list {
						a.nav.crumb.Set("")
					} else {
						a.nav.crumb.Set(p.list)
					}
				})
				a.crumbList(b, p.crumb, open)
			case p.to != "" && !p.last:
				ui.ButtonBase().Style(base, s.Hover(s.Background(k.Hover))).Tooltip(p.label).Children(content).OnClick(func() { a.Go(p.to) })
			default:
				ui.Row().Style(base).Children(content)
			}
		})
	})
}

// MidTrunc shortens a long label in the middle, keeping both ends
// readable (frame.tsx mid).
func MidTrunc(text string, max int) string {
	rs := []rune(text)
	if len(rs) <= max {
		return text
	}
	head := (max - 1) * 6 / 10
	if (max-1)*6%10 != 0 {
		head++
	}
	return string(rs[:head]) + "…" + string(rs[len(rs)-(max-1-head):])
}

// barCounts are what the top bar counts by a conversation: its team's.
// (The board's are its cards, and the sidebar's badge.)
type barCounts struct{ running, waiting int }

func (a *App) barCounts() barCounts {
	head, rest := splitPath(a.Router.Path())
	w := a.Workspace()
	if w == nil || head != "session" {
		return barCounts{}
	}
	var scope []client.Agent
	if _, task, _ := findAgent(w, rest); task != nil {
		for _, x := range w.Agents {
			if x.TaskID == task.ID {
				scope = append(scope, x)
			}
		}
	}
	// running: the same count as the tray's (client.CountsOf: members,
	// starting busy); waiting: the "needs you" number of the items in scope.
	n := client.CountsOf(scope)
	return barCounts{running: n.Busy(), waiting: client.NeedsYouIn(w, scope)}
}

func (a *App) topCounts() {
	k := Tok()
	n := ui.NewMemo(a.barCounts)
	from := func(bp BP, has func(barCounts) bool) func() bool {
		return func() bool { return a.nav.bp.Get() >= bp && has(n.Get()) }
	}
	pill := func(color s.Color, count func(barCounts) int, word string) {
		words := func() string { return T(word, count(n.Get())) }
		ui.Row().Style(s.Height(24), s.Padding(0, 10), s.Gap(6), s.Radius(12), s.Background(k.Well), s.NoShrink(true)).Tooltip(words).Children(func() {
			Dot(color, 7)
			ui.Text(func() string {
				if a.nav.bp.Get() == BPW {
					return words()
				}
				return fmt.Sprint(count(n.Get()))
			}).Style(s.FontSize(FSSm), s.TextColor(k.Text2), s.SingleLine(true))
		})
	}
	ui.Show(from(BPC, func(c barCounts) bool { return c != barCounts{} }), func() {
		ui.Row().Style(s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Show(from(BPS, func(c barCounts) bool { return c.running > 0 }), func() {
				pill(k.Green, func(c barCounts) int { return c.running }, "{0} running")
			})
			ui.Show(from(BPC, func(c barCounts) bool { return c.waiting > 0 }), func() {
				pill(k.Orange, func(c barCounts) int { return c.waiting }, "{0} need you")
			})
		})
	})
}

// boxHover is the search box under the pointer.
var boxHover = tokens.Hover.Mix(tokens.Well, .5)

func (a *App) searchBox() {
	k := Tok()
	tip := T("Search agents, conversations, messages…") + KeysText(" (⌘K)")
	ui.Show(func() bool { return a.nav.bp.Get() < BPS }, func() {
		IconBtn("magnifyingglass", T("Search"), 16).Tooltip(tip).OnClick(a.OpenPalette)
	}, func() {
		ui.ButtonBase().Style(s.Width(180), s.Height(32), s.Padding(0, 8, 0, 10), s.Gap(8), s.Radius(RBtn), s.Background(k.Well), s.NoShrink(true), s.Justify(s.Start),
			s.When(func() bool { return a.nav.bp.Get() == BPW }, s.Width(220)), s.Hover(s.Background(boxHover))).Label(T("Search")).Tooltip(tip).Children(func() {
			Icon("magnifyingglass", 15).Style(s.TextColor(k.Text3))
			ui.Text(T("Search")).Style(s.TextColor(k.Placeholder), s.Grow(1), s.SingleLine(true))
			ui.Text(KeysText("⌘K")).Style(s.FontSize(FSXs), s.TextColor(k.Text3), s.Padding(1, 6), s.Radius(4), s.Background(k.Well))
		}).OnClick(a.OpenPalette)
	})
}

// ── Overlays: the palette, the dialogs, toasts ──────────────

// overlays are what opens over router's window: the palette, the dialogs
// of menus (OpenDialog), a toast. On the desktop (top) the toast shows
// under the top bar, where the page's head is, not over the last rows of a
// long page; on a phone over the bottom.
func (a *App) overlays(router *ui.Router, top bool) {
	c := ui.Current()
	if top {
		a.paletteView()
	}
	a.dialogLayer(router)
	ui.Watch(func() int { return a.toast.Get().n }, func(n, _ int) {
		if t := a.toast.Peek(); t.msg != "" {
			ui.OnCleanup(c.After(t.stay, func() {
				if a.toast.Peek().n == n {
					a.closeToast()
				}
			}))
		}
	})
	safe := c.SafeArea()
	ui.Show(func() bool { return a.Toasting() && (top || a.tabRouter == router) }, func() {
		ui.Overlay(func() {
			// A row across the window that passes the pointer through, the
			// toast in its middle at the width of its words.
			row := ui.Row().Style(s.Position(s.Absolute), s.Left(16), s.Right(16), s.Justify(s.Center)).PassThrough(true)
			if top {
				row.Style(s.Top(BarH + InsetPx + 8))
			} else {
				// Over the phone's tab bar, not under it.
				row.Style(s.Bottom(func() float32 { return 24 + safe.Get().Bottom }))
			}
			row.Children(func() {
				ui.DynamicOn(func() int { return a.toast.Get().n }, func(int) { a.toastView(a.toast.Peek()) })
			})
		})
	})
}

func (a *App) toastView(t toastState) {
	k := Tok()
	Glass(ui.Row().Style(s.MaxWidth(520), s.Padding(10, 16), s.Gap(12), s.Radius(RTile), s.Align(s.Center))).Style(s.Background(k.SheetBG.Alpha(.96))).Children(func() {
		ui.Text(t.msg).Style(s.TextColor(k.Text), s.Shrink(1), s.MinWidth(0))
		for _, b := range []toastButton{t.no, t.yes} {
			if b.act != nil {
				Btn(b.label, "", BtnGhost, BtnSm).OnClick(func() {
					a.closeToast()
					b.act()
				})
			}
		}
	})
}

// trafficLights draws macOS's window buttons, for the browser build, which
// has none (the website's demo shows the macOS app).
func trafficLights() {
	ui.Row().Style(s.Position(s.Absolute), s.Top((BarH-12)/2), s.Left(20), s.Gap(8)).PassThrough(true).Children(func() {
		for i, col := range []s.Color{s.RGB(0xff, 0x5f, 0x57), s.RGB(0xfe, 0xbc, 0x2e), s.RGB(0x28, 0xc8, 0x40)} {
			ui.Box().Key(i).Style(s.Width(12), s.Height(12), s.Radius(6), s.Background(col), s.BorderWidth(.5), s.BorderColor(s.RGBA(0, 0, 0, .25)))
		}
	})
}

// appMenuOS is the system whose top bar has the ☰ (a test sets it).
var appMenuOS = runtime.GOOS

// appMenu draws the app's menu (AppMenu) as a drawn menu: its items with
// their shortcuts at their end, its submenus, its lines.
func appMenu(m *Menu, items []AppMenuItem) {
	for i, it := range items {
		id := fmt.Sprint("app-menu-", i, "-", it.Label)
		switch {
		case it.Sep:
			m.Separator()
		case it.Sub != nil:
			sub := it.Sub
			m.Submenu(it.Label, func(m *Menu) { appMenu(m, sub) }).ID(id)
		default:
			x := m.Item(it.Label).ID(id)
			if it.Keys != "" {
				x.Trailing(it.Keys)
			}
			if it.Run != nil {
				x.OnClick(it.Run)
			}
		}
	}
}
