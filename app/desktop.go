package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/shellicons"
)

const (
	titleBarHeight = 52
	sidebarWidth   = 236
)

// Paddock's colors (docs/CONCEPTS.md §4): solid neutral content, CatVinci
// navy as the accent (cream in dark mode), gold as a rare mark.
var (
	navy  = ui.Hex("#1d2b3a")
	cream = ui.Hex("#f7f2e8")
	gold  = ui.Hex("#a88d5e")

	statusGreen  = ui.Hex("#30a46c")
	statusOrange = ui.Hex("#ff9f0a")
	statusRed    = ui.Hex("#e5484d")
	statusGray   = ui.Hex("#8e8e93")
)

// desktopShell is the window of a desktop: a glass sidebar, a toolbar of
// glass capsules over the page, the page itself, a native terminal, the
// command palette and the approval sheet.
type desktopShell struct {
	win  *mygo.Window
	page *mygo.WebView

	mu        sync.Mutex
	route     client.Status // unused placeholder for symmetry
	path      string
	title     string
	boardView string
	inspector bool

	tasksOpen, agentsOpen, resourcesOpen bool

	// Command palette.
	palette      bool
	paletteQuery string
	paletteSel   int

	// Approval sheet.
	sheetID string

	// Terminal mode.
	term      termSession
	termTitle string
	termFor   string
	termErr   string

	pendingPages string
	toastMsg     string
	toastAt      time.Time
}

var desktop *desktopShell

func startDesktop() {
	d := &desktopShell{path: "/board", title: "Team board", boardView: "graph", inspector: true,
		tasksOpen: true, agentsOpen: true, resourcesOpen: true}
	desktop = d
	if !settings.get().Onboarded {
		d.path, d.title = "/onboarding", "Welcome"
	}
	d.win = mygo.NewWindow(mygo.WindowOptions{
		Title:           "Paddock",
		Width:           1360,
		Height:          860,
		MinWidth:        980,
		MinHeight:       600,
		Hidden:          true,
		TitleBarStyle:   mygo.TitleBarHiddenInset,
		TitleBarHeight:  titleBarHeight,
		Vibrancy:        mygo.VibrancySidebar,
		BackgroundColor: "light-dark(#ffffff, #1c1c1e)",
		StateKey:        "main",
		Content:         ui.View(d.view),
	})
	d.win.OnReadyToShow(func() {
		if d.page != nil {
			return
		}
		v, err := d.win.NewWebView(mygo.WebViewOptions{URL: "/#" + d.path, BackgroundColor: "light-dark(#ffffff, #1c1c1e)"})
		if err != nil {
			log.Print(err)
			return
		}
		d.win.Update(func() { d.page = v })
		onReload(func() { v.Page().Reload() })
		d.win.Show()
	})
	shell.onRoute = func(r RouteInfo) {
		d.win.Update(func() {
			d.path, d.title = r.Path, r.Title
			if r.View != "" {
				d.boardView = r.View
			}
		})
	}
	shell.onPalette = func() { d.win.Update(func() { d.openPalette() }) }
	shell.onApproval = func(id string) { d.win.Update(func() { d.sheetID = id }) }
	shell.onTerminal = func(id string) { d.win.Update(func() { d.openTerminal(id) }) }
	data.onChange = func() { d.win.Invalidate() }
	setAppMenu(d)
}

// go navigates the page and the shell's selection.
func (d *desktopShell) go_(path string) {
	if path == "/terminal" && d.term == nil {
		d.openTerminal("")
	}
	d.path = path
	d.palette = false
	if d.page != nil {
		_ = Navigate.Emit(d.win, path)
	}
}

func (d *desktopShell) toast(msg string) {
	d.win.Update(func() { d.toastMsg, d.toastAt = msg, time.Now() })
}

func (d *desktopShell) pagesReady(version string) {
	d.win.Update(func() { d.pendingPages = version })
}

// accent is the navy accent, cream in dark mode.
func accent(t *ui.Theme) ui.Color {
	if t.Dark {
		return cream
	}
	return navy
}

func accentText(t *ui.Theme) ui.Color {
	if t.Dark {
		return navy
	}
	return ui.RGB(255, 255, 255)
}

func statusColor(s client.Status) ui.Color {
	switch s {
	case client.StatusRunning, client.StatusStarting:
		return statusGreen
	case client.StatusWaiting:
		return statusOrange
	case client.StatusError:
		return statusRed
	}
	return statusGray
}

func statusLabel(s client.Status) string {
	switch s {
	case client.StatusWaiting:
		return "Needs approval"
	case client.StatusRunning:
		return "Running"
	case client.StatusStarting:
		return "Starting"
	case client.StatusDone:
		return "Done"
	case client.StatusError:
		return "Error"
	case client.StatusQueued:
		return "Queued"
	case client.StatusIdle:
		return "Idle"
	case client.StatusStopped:
		return "Stopped"
	}
	return string(s)
}

// symbol draws an SF Symbol, or the line icon standing in for it.
func symbol(c *ui.Context, name string, size float32, col ui.Color) sfsymbols.SymbolElement {
	return sfsymbols.Symbol(c, name).Size(size).Color(col).Fallback(shellicons.Glyph(name))
}

// logo draws an official logo, or the program's initial in a tile.
func logo(c *ui.Context, key, name string, size float32) {
	if s := shellicons.Logo(key); s != nil {
		ui.Image(c, s).Size(size, size).Shrink(0)
		return
	}
	t := c.Theme()
	initial := "?"
	if name != "" {
		initial = strings.ToUpper(name[:1])
	}
	ui.Box(c).Size(size, size).Shrink(0).Radius(size / 4).Background(t.SurfacePressed).Center().Children(func() {
		ui.Text(c, initial).FontSize(size * 0.6).Bold()
	})
}

func (d *desktopShell) view(c *ui.Context) {
	t := c.Theme()
	t.Accent, t.AccentText, t.InactiveAccent = accent(t), accentText(t), accent(t)
	vibrant := c.Vibrancy()
	if vibrant {
		c.Root().Background(ui.Transparent)
	} else {
		c.Root().Background(t.Background)
	}
	if c.Shortcut(ui.Cmd, ui.KeyK) {
		if d.palette {
			d.palette = false
		} else {
			d.openPalette()
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyN) {
		d.go_("/new")
	}
	w := data.cached()
	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		side := ui.Column(c).Width(sidebarWidth).Shrink(0)
		if !vibrant {
			side.Background(t.Surface)
		}
		side.Children(func() { d.sidebar(c, w) })
		pane := ui.Column(c).Grow(1).MinWidth(0)
		pane.Background(contentBackground(t))
		pane.Children(func() { d.content(c, w) })
	})
	if d.palette {
		d.paletteView(c, w)
	}
	if d.sheetID != "" {
		d.approvalSheet(c, w)
	}
	if d.toastMsg != "" {
		if time.Since(d.toastAt) > 5*time.Second {
			d.toastMsg = ""
		} else {
			c.Toast(d.toastMsg)
			d.toastMsg = ""
		}
	}
}

func contentBackground(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#1c1c1e")
	}
	return ui.Hex("#ffffff")
}

// sidebar is the navigation: workspace, tasks, agents and resources.
func (d *desktopShell) sidebar(c *ui.Context, w *client.Workspace) {
	t := c.Theme()
	ui.Box(c).Height(titleBarHeight).Shrink(0).DragWindow()
	ui.Column(c).Padding(0, 14, 10, 14).Gap(2).Shrink(0).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "Paddock").FontSize(15).Bold()
			ui.Box(c).Grow(1)
			if w != nil {
				src := map[string]string{"mock": "Sample", "live": "Live", "hub": "Hub"}[w.Source]
				ui.Text(c, src).FontSize(10.5).TextColor(t.TextMuted).Padding(1, 6).Radius(5).Border(1, t.Border)
			}
		})
		if w != nil {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				col, label := statusGray, "Offline"
				if w.Hub.Online {
					col, label = statusGreen, "Online"
				}
				ui.Box(c).Size(7, 7).Radius(3.5).Background(col)
				ui.Textf(c, "%s · %s", w.Hub.Name, label).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			})
		}
	})
	ui.Scroll(c).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Padding(2, 10, 10, 10).Gap(1).Children(func() {
			running, waiting := 0, 0
			if w != nil {
				for _, a := range w.Agents {
					if a.Status == client.StatusRunning {
						running++
					}
				}
				waiting = len(w.Approvals)
			}
			d.navRow(c, "/board", "square.grid.2x2", "Team board", badge(waiting, statusOrange))
			d.navRow(c, "/deliverables", "photo.on.rectangle", "Deliverables", nil)
			d.navRow(c, "/terminal", "terminal", "Terminal", nil)
			_ = running

			d.section(c, "Tasks", &d.tasksOpen)
			if d.tasksOpen && w != nil {
				for _, task := range w.Tasks {
					task := task
					d.taskRow(c, task)
				}
			}
			d.section(c, "Agents", &d.agentsOpen)
			if d.agentsOpen && w != nil {
				agents := append([]client.Agent(nil), w.Agents...)
				sort.SliceStable(agents, func(i, j int) bool { return rank(agents[i].Status) < rank(agents[j].Status) })
				n := 0
				for _, a := range agents {
					if a.Role == client.RoleSubagent || a.Status == client.StatusDone || a.Status == client.StatusQueued {
						continue
					}
					if n++; n > 7 {
						break
					}
					d.agentRow(c, a)
				}
			}
			d.section(c, "Workspace", &d.resourcesOpen)
			if d.resourcesOpen {
				d.navRow(c, "/quotas", "gauge", "Subscriptions & quotas", nil)
				d.navRow(c, "/routing", "arrow.triangle.branch", "Routing & groups", nil)
				d.navRow(c, "/agents", "cpu", "Agent programs", nil)
				d.navRow(c, "/devices", "laptopcomputer.and.iphone", "Devices", nil)
				d.navRow(c, "/library", "books.vertical", "Library", nil)
			}
		})
	})
	ui.Column(c).Padding(6, 10, 12, 10).Shrink(0).Children(func() {
		d.navRow(c, "/settings", "gearshape", "Settings", nil)
		if w != nil {
			online := 0
			for _, dev := range w.Devices {
				if dev.Online {
					online++
				}
			}
			ui.Textf(c, "%d of %d devices online", online, len(w.Devices)).FontSize(11).TextColor(t.TextMuted).Padding(4, 8, 0, 8)
		}
	})
}

func rank(s client.Status) int {
	switch s {
	case client.StatusWaiting:
		return 0
	case client.StatusRunning:
		return 1
	case client.StatusError:
		return 2
	}
	return 3
}

func badge(n int, col ui.Color) func(c *ui.Context) {
	if n == 0 {
		return nil
	}
	return func(c *ui.Context) {
		ui.Textf(c, "%d", n).FontSize(11).Bold().TextColor(ui.RGB(255, 255, 255)).Padding(0, 6).Radius(8).Background(col)
	}
}

func (d *desktopShell) selected(path string) bool {
	p := d.path
	if i := strings.IndexByte(p, '?'); i >= 0 {
		p = p[:i]
	}
	return p == path || (path != "/" && strings.HasPrefix(p, path+"/"))
}

// row is a sidebar row: 28 DIPs high, the selection a quiet pill.
func (d *desktopShell) row(c *ui.Context, selected bool, children func()) ui.Element {
	t := c.Theme()
	r := ui.Row(c).Height(28).Padding(0, 8).Gap(8).Radius(7).AlignItems(ui.Center)
	if selected {
		if t.Dark {
			r.Background(ui.RGBA(255, 255, 255, 0.12))
		} else {
			r.Background(ui.RGBA(0, 0, 0, 0.075))
		}
	} else if r.Hovered() {
		if t.Dark {
			r.Background(ui.RGBA(255, 255, 255, 0.06))
		} else {
			r.Background(ui.RGBA(0, 0, 0, 0.04))
		}
	}
	r.Children(children)
	return r
}

func (d *desktopShell) navRow(c *ui.Context, path, sym, label string, trailing func(*ui.Context)) {
	t := c.Theme()
	sel := d.selected(path)
	col := t.TextMuted
	if sel {
		col = accent(t)
	}
	r := d.row(c.Key(path), sel, func() {
		symbol(c, sym, 15, col).Shrink(0)
		txt := ui.Text(c, label).FontSize(13).SingleLine().Grow(1)
		if sel {
			txt.Bold()
		}
		if trailing != nil {
			trailing(c)
		}
	})
	r.Label(label)
	if r.Clicked() {
		d.go_(path)
	}
}

func (d *desktopShell) section(c *ui.Context, title string, open *bool) {
	t := c.Theme()
	h := ui.Row(c.Key("sec-"+title)).Padding(14, 8, 4, 8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(11).Bold().TextColor(t.TextMuted)
		ui.Box(c).Grow(1)
		arrow := "›"
		if *open {
			arrow = "⌄"
		}
		ui.Text(c, arrow).FontSize(11).TextColor(t.TextMuted)
	})
	if h.Clicked() {
		*open = !*open
	}
}

func (d *desktopShell) taskRow(c *ui.Context, task client.Task) {
	t := c.Theme()
	path := "/session/" + task.Lead
	sel := d.selected(path)
	r := d.row(c.Key("task-"+task.ID), sel, func() {
		ui.Box(c).Size(8, 8).Radius(4).Background(statusColor(task.Status)).Shrink(0)
		ui.Text(c, task.Title).FontSize(13).SingleLine().Grow(1).MinWidth(0)
	})
	r.Tooltip(task.Title + " · " + statusLabel(task.Status))
	r.Label(task.Title + ", " + statusLabel(task.Status))
	if r.Clicked() {
		d.go_(path)
	}
	_ = t
}

func (d *desktopShell) agentRow(c *ui.Context, a client.Agent) {
	t := c.Theme()
	path := "/session/" + a.ID
	sel := d.selected(path)
	r := d.row(c.Key("agent-"+a.ID), sel, func() {
		logo(c, a.Icon, a.ProgramName, 15)
		ui.Column(c).Grow(1).MinWidth(0).Children(func() {
			ui.Textf(c, "%s", a.Name).FontSize(13).SingleLine()
		})
		ui.Text(c, short(a.ProgramName)).FontSize(11).TextColor(t.TextMuted).SingleLine()
		ui.Box(c).Size(7, 7).Radius(3.5).Background(statusColor(a.Status)).Shrink(0)
	})
	r.Tooltip(fmt.Sprintf("%s · %s · %s\n%s", a.ProgramName, a.Model, statusLabel(a.Status), a.Activity))
	r.Label(fmt.Sprintf("%s, %s, %s", a.Name, a.ProgramName, statusLabel(a.Status)))
	if r.Clicked() {
		d.go_(path)
	}
}

func short(program string) string {
	return strings.TrimSuffix(strings.TrimSuffix(program, " CLI"), " Code")
}

// content is the page, or the terminal, under the toolbar.
func (d *desktopShell) content(c *ui.Context, w *client.Workspace) {
	t := c.Theme()
	ui.Box(c).Grow(1).Basis(0).Children(func() {
		terminalMode := d.selected("/terminal")
		if terminalMode {
			d.terminalView(c, w)
		} else if d.page != nil {
			ui.WebView(c, d.page).Fill()
		} else {
			ui.Text(c, "Loading…").Padding(80, 24).TextColor(t.TextMuted)
		}
		d.toolbar(c, w, terminalMode)
	})
}

// capsule is a group of toolbar controls on the system's Liquid Glass,
// which samples the page under it.
func capsule(c *ui.Context, fn func()) ui.Element {
	return ui.Row(c).Height(34).Padding(0, 4).Gap(2).Radius(17).AlignItems(ui.Center).
		Material(glass.Glass{Native: true}).Children(fn)
}

func toolButton(c *ui.Context, key, sym, label string, active bool) ui.Element {
	t := c.Theme()
	b := ui.Row(c.Key(key)).Height(28).Padding(0, 9).Gap(6).Radius(14).AlignItems(ui.Center)
	col := t.Text
	if active {
		if t.Dark {
			b.Background(ui.RGBA(255, 255, 255, 0.16))
		} else {
			b.Background(ui.RGBA(0, 0, 0, 0.08))
		}
	} else if b.Hovered() {
		b.Background(ui.RGBA(128, 128, 128, 0.12))
	}
	b.Children(func() {
		if sym != "" {
			symbol(c, sym, 14, col)
		}
		if label != "" {
			ui.Text(c, label).FontSize(12.5).TextColor(col).SingleLine()
		}
	})
	b.Label(label)
	return b
}

// toolbar floats over the page: the title, the board's views, search,
// the inspector and New Task, in capsules of glass.
func (d *desktopShell) toolbar(c *ui.Context, w *client.Workspace, terminalMode bool) {
	t := c.Theme()
	right := c.TitleBar().Right
	ui.Row(c).Absolute().Top(0).Left(0).Right(0).Height(titleBarHeight).Padding(0, 14+right, 0, 18).Gap(10).
		AlignItems(ui.Center).PassThrough().Children(func() {
		ui.Row(c).Grow(1).Height(titleBarHeight).AlignItems(ui.Center).DragWindow().Children(func() {
			title := d.title
			if terminalMode {
				title = "Terminal"
				if d.termTitle != "" {
					title = d.termTitle
				}
			}
			ui.Text(c, title).FontSize(15).Bold().SingleLine()
		})
		if d.selected("/board") {
			capsule(c, func() {
				for _, v := range []struct{ id, sym, label string }{
					{"graph", "circle.hexagongrid", "Graph"}, {"timeline", "chart.bar.xaxis", "Timeline"}, {"columns", "rectangle.split.3x1", "Columns"},
				} {
					if toolButton(c, "view-"+v.id, v.sym, v.label, d.boardView == v.id).Clicked() {
						d.boardView = v.id
						d.go_("/board?view=" + v.id)
					}
				}
			})
		}
		if d.pendingPages != "" && pages != nil && pages.Status().Pending != "" {
			capsule(c, func() {
				if toolButton(c, "pages-update", "arrow.down.circle", "Update pages "+d.pendingPages, false).Clicked() {
					d.pendingPages = ""
					go func() {
						if err := activatePages(); err != nil {
							d.toast(err.Error())
						}
					}()
				}
			})
		}
		capsule(c, func() {
			s := toolButton(c, "search", "magnifyingglass", "Search  ⌘K", false)
			if s.Clicked() {
				d.openPalette()
			}
			if d.selected("/board") || d.selected("/session") {
				if toolButton(c, "inspector", "sidebar.right", "", d.inspector).Tooltip("Inspector").Clicked() {
					d.inspector = !d.inspector
					_ = InspectorToggled.Emit(d.win, d.inspector)
				}
			}
		})
		nb := ui.Row(c.Key("new-task")).Height(34).Padding(0, 14).Gap(6).Radius(17).AlignItems(ui.Center).
			Material(glass.Glass{Native: true, Tint: withAlpha(accent(t), 0.9), Interactive: true}).Children(func() {
			symbol(c, "plus", 13, accentText(t))
			ui.Text(c, "New task").FontSize(12.5).Bold().TextColor(accentText(t))
		})
		nb.Label("New task")
		if nb.Clicked() {
			d.go_("/new")
		}
	})
}

func withAlpha(col ui.Color, a float32) ui.Color {
	return ui.RGBA(col.R, col.G, col.B, a)
}

// terminalView is terminal mode: an agent's own TUI, or a shell in its
// worktree, under Paddock's status strip.
func (d *desktopShell) terminalView(c *ui.Context, w *client.Workspace) {
	t := c.Theme()
	ui.Column(c).Fill().Padding(titleBarHeight, 0, 0, 0).Children(func() {
		ui.Row(c).Height(34).Padding(0, 16).Gap(12).AlignItems(ui.Center).Shrink(0).Background(contentBackground(t)).Children(func() {
			if w != nil {
				run, wait := 0, len(w.Approvals)
				for _, a := range w.Agents {
					if a.Status == client.StatusRunning {
						run++
					}
				}
				ui.Box(c).Size(7, 7).Radius(3.5).Background(statusGreen)
				ui.Textf(c, "%d running", run).FontSize(12).TextColor(t.TextMuted)
				if wait > 0 {
					ui.Box(c).Size(7, 7).Radius(3.5).Background(statusOrange)
					b := ui.Textf(c, "%d need approval", wait).FontSize(12).TextColor(t.Text)
					if b.Clicked() && len(w.Approvals) > 0 {
						d.sheetID = w.Approvals[0].ID
					}
				}
			}
			ui.Box(c).Grow(1)
			if d.termFor != "" {
				if ui.Button(c, "Back to conversation").Clicked() {
					d.go_("/session/" + d.termFor)
				}
			}
			if ui.Button(c, "New shell").Clicked() {
				d.closeTerminal()
				d.openTerminal("")
			}
		})
		ui.Divider(c)
		if d.term != nil {
			d.term.View(c).Grow(1).Basis(0).FillWidth().AutoFocus()
		} else {
			msg := d.termErr
			if msg == "" {
				msg = "Starting the terminal…"
			}
			ui.Text(c, msg).Padding(24).TextColor(t.TextMuted)
		}
	})
}

func (d *desktopShell) closeTerminal() {
	if d.term != nil {
		d.term.Close()
		d.term = nil
	}
}

// openTerminal starts a terminal for a session: its agent's own TUI when
// the program is on this machine (resuming is up to the agent), else a
// shell in its directory. "" opens a shell in the home directory.
func (d *desktopShell) openTerminal(sessionID string) {
	d.closeTerminal()
	opt := termSpec{Session: sessionID}
	d.termTitle, d.termFor, d.termErr = "Shell", sessionID, ""
	if w := data.cached(); w != nil && sessionID != "" {
		for _, a := range w.Agents {
			if a.ID != sessionID {
				continue
			}
			d.termTitle = a.ProgramName + " · " + a.Name
			if dir := expandHome(a.Dir); dir != "" {
				if st, err := os.Stat(dir); err == nil && st.IsDir() {
					opt.Dir = dir
				}
			}
			opt.Program = a.Program
			if cmd := tuiCommand(a.Program); cmd != "" && w.Source == "live" {
				opt.Command = []string{cmd}
			}
		}
	}
	term, err := openTerm(opt)
	if err != nil {
		d.termErr = "The terminal could not start: " + err.Error()
	} else {
		d.term = term
	}
	d.path = "/terminal"
	if d.page != nil {
		_ = Navigate.Emit(d.win, "/terminal")
	}
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		if h, err := os.UserHomeDir(); err == nil {
			return h + p[1:]
		}
	}
	return p
}

// tuiCommand is the program whose own TUI terminal mode shows.
func tuiCommand(program string) string {
	return map[string]string{"claude": "claude", "codex": "codex", "antigravity": "agy", "opencode": "opencode",
		"qwen": "qwen", "kimi": "kimi", "gemini": "gemini", "copilot": "copilot"}[program]
}

// paletteEntry is a command of the palette.
type paletteEntry struct {
	group, title, hint, icon, sym string
	run                           func()
}

func (d *desktopShell) openPalette() {
	d.palette, d.paletteQuery, d.paletteSel = true, "", 0
}

func (d *desktopShell) paletteEntries(w *client.Workspace) []paletteEntry {
	var out []paletteEntry
	nav := func(title, sym, path string) {
		out = append(out, paletteEntry{group: "Go to", title: title, sym: sym, run: func() { d.go_(path) }})
	}
	out = append(out, paletteEntry{group: "Actions", title: "New task", sym: "plus", hint: "⌘N", run: func() { d.go_("/new") }})
	if w != nil && len(w.Approvals) > 0 {
		n := len(w.Approvals)
		out = append(out, paletteEntry{group: "Actions", title: fmt.Sprintf("Approve all (%d)", n), sym: "checkmark.shield", run: func() {
			ids := make([]string, 0, n)
			for _, a := range w.Approvals {
				ids = append(ids, a.ID)
			}
			go func() {
				for _, id := range ids {
					_ = data.Answer(context.Background(), id, "allow_once")
				}
				d.toast(fmt.Sprintf("Approved %d requests", len(ids)))
			}()
		}})
	}
	out = append(out, paletteEntry{group: "Actions", title: "Open a shell", sym: "terminal", run: func() { d.openTerminal(""); d.palette = false }})
	nav("Team board", "square.grid.2x2", "/board")
	nav("Board · timeline", "chart.bar.xaxis", "/board?view=timeline")
	nav("Board · columns", "rectangle.split.3x1", "/board?view=columns")
	nav("Deliverables", "photo.on.rectangle", "/deliverables")
	nav("Subscriptions & quotas", "gauge", "/quotas")
	nav("Routing & groups", "arrow.triangle.branch", "/routing")
	nav("Agent programs", "cpu", "/agents")
	nav("Devices", "laptopcomputer.and.iphone", "/devices")
	nav("Library", "books.vertical", "/library")
	nav("Settings", "gearshape", "/settings")
	if w != nil {
		for _, task := range w.Tasks {
			task := task
			out = append(out, paletteEntry{group: "Tasks", title: task.Title, hint: statusLabel(task.Status), sym: "list.bullet", run: func() { d.go_("/session/" + task.Lead) }})
		}
		for _, a := range w.Agents {
			a := a
			out = append(out, paletteEntry{group: "Sessions", title: a.Name + " · " + a.ProgramName, hint: a.Model, icon: a.Icon, run: func() { d.go_("/session/" + a.ID) }})
		}
		for _, a := range w.Agents {
			a := a
			if a.Role == client.RoleSubagent {
				continue
			}
			out = append(out, paletteEntry{group: "Terminal", title: "Open " + a.ProgramName + " · " + a.Name + " in terminal", icon: a.Icon, run: func() { d.openTerminal(a.ID); d.palette = false }})
		}
		for _, acc := range w.Accounts {
			acc := acc
			out = append(out, paletteEntry{group: "Switch model", title: "Use " + acc.Label + " for new tasks", icon: acc.Icon, run: func() { d.toast("New tasks will route to " + acc.Label) }})
		}
	}
	q := strings.ToLower(strings.TrimSpace(d.paletteQuery))
	if q == "" {
		var short []paletteEntry
		for _, e := range out {
			if e.group != "Terminal" && e.group != "Switch model" {
				short = append(short, e)
			}
		}
		return short
	}
	var res []paletteEntry
	for _, e := range out {
		if strings.Contains(strings.ToLower(e.title+" "+e.group+" "+e.hint), q) {
			res = append(res, e)
		}
	}
	return res
}

// paletteView is the command palette, on glass over the page.
func (d *desktopShell) paletteView(c *ui.Context, w *client.Workspace) {
	t := c.Theme()
	entries := d.paletteEntries(w)
	if d.paletteSel >= len(entries) {
		d.paletteSel = max(len(entries)-1, 0)
	}
	back := ui.Box(c).Absolute().Fill().PassThrough()
	_ = back
	panel := ui.Column(c).Absolute().Top(86).Left(sidebarWidth+60).Right(60).MaxWidth(640).Radius(18).Padding(8).Gap(4).
		Material(glass.Glass{Native: true}).Shadow(0, 18, 50, 0, ui.RGBA(0, 0, 0, 0.18))
	panel.Children(func() {
		ui.Row(c).Height(40).Padding(0, 10).Gap(8).AlignItems(ui.Center).Children(func() {
			symbol(c, "magnifyingglass", 16, t.TextMuted)
			in := ui.TextInput(c, &d.paletteQuery).Placeholder("Search tasks, sessions, commands…").Grow(1).FontSize(15).Border(0, ui.Transparent).Background(ui.Transparent).AutoFocus()
			if in.Changed() {
				d.paletteSel = 0
			}
			if in.Submitted() && len(entries) > 0 {
				e := entries[d.paletteSel]
				d.palette = false
				e.run()
			}
			ui.Text(c, "esc").FontSize(11).TextColor(t.TextMuted)
		})
		ui.Divider(c)
		ui.Scroll(c).MaxHeight(380).Children(func() {
			ui.Column(c).Gap(1).Padding(4, 0).Children(func() {
				group := ""
				for i, e := range entries {
					if i >= 40 {
						break
					}
					if e.group != group {
						group = e.group
						ui.Text(c.Key("g"+group), group).FontSize(11).Bold().TextColor(t.TextMuted).Padding(8, 10, 3, 10)
					}
					r := ui.Row(c.Key(i)).Height(32).Padding(0, 10).Gap(10).Radius(8).AlignItems(ui.Center)
					if i == d.paletteSel {
						r.Background(withAlpha(accent(t), 0.14))
					}
					if r.Hovered() {
						d.paletteSel = i
					}
					r.Children(func() {
						if e.icon != "" {
							logo(c, e.icon, e.title, 16)
						} else {
							symbol(c, nonEmptyStr(e.sym, "list.bullet"), 15, t.TextMuted).Shrink(0)
						}
						ui.Text(c, e.title).FontSize(13.5).SingleLine().Grow(1).MinWidth(0)
						if e.hint != "" {
							ui.Text(c, e.hint).FontSize(12).TextColor(t.TextMuted).SingleLine()
						}
					})
					if r.Clicked() {
						d.palette = false
						e.run()
					}
				}
				if len(entries) == 0 {
					ui.Text(c, "No matches").Padding(12).TextColor(t.TextMuted)
				}
			})
		})
	})
	if panel.OverlayShortcut(0, ui.KeyEscape) || panel.PressedOutside() {
		d.palette = false
	}
	if panel.OverlayShortcut(0, ui.KeyDown) {
		d.paletteSel = min(d.paletteSel+1, len(entries)-1)
	}
	if panel.OverlayShortcut(0, ui.KeyUp) {
		d.paletteSel = max(d.paletteSel-1, 0)
	}
}

func nonEmptyStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// approvalSheet shows one approval on glass, with its command or diff.
func (d *desktopShell) approvalSheet(c *ui.Context, w *client.Workspace) {
	t := c.Theme()
	var ap *client.Approval
	if w != nil {
		for i := range w.Approvals {
			if w.Approvals[i].ID == d.sheetID {
				ap = &w.Approvals[i]
			}
		}
	}
	if ap == nil {
		d.sheetID = ""
		return
	}
	panel := ui.Column(c).Absolute().Top(70).Right(24).Width(440).Radius(20).Padding(18).Gap(12).
		Material(glass.Glass{Native: true}).Shadow(0, 18, 50, 0, ui.RGBA(0, 0, 0, 0.2))
	panel.Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			logo(c, ap.Icon, ap.Agent, 22)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, ap.Title).FontSize(15).Bold()
				ui.Text(c, ap.Agent).FontSize(12).TextColor(t.TextMuted)
			})
			ui.Text(c, "Needs approval").FontSize(11).Bold().TextColor(statusOrange)
		})
		body := ap.Command
		if body == "" {
			body = ap.Diff
		}
		if body != "" {
			lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
			if len(lines) > 14 {
				lines = append(lines[:14], fmt.Sprintf("… %d more lines", len(lines)-14))
			}
			ui.Column(c).Padding(10, 12).Radius(10).Background(contentBackground(t)).Border(1, t.Border).Children(func() {
				for i, l := range lines {
					txt := ui.Text(c.Key(i), l).FontSize(11.5).Font("monospace").SingleLine()
					switch {
					case strings.HasPrefix(l, "+") && !strings.HasPrefix(l, "+++"):
						txt.TextColor(statusGreen)
					case strings.HasPrefix(l, "-") && !strings.HasPrefix(l, "---"):
						txt.TextColor(statusRed)
					}
				}
			})
		}
		ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
			answer := func(decision string) {
				id := ap.ID
				d.sheetID = ""
				go func() {
					if err := data.Answer(context.Background(), id, decision); err != nil {
						d.toast(err.Error())
					}
				}()
			}
			if ui.Button(c, "Deny").Clicked() {
				answer("reject_once")
			}
			if ui.Button(c, "Always allow").Clicked() {
				answer("allow_always")
			}
			if ui.PrimaryButton(c, "Allow").Clicked() {
				answer("allow_once")
			}
		})
	})
	if panel.OverlayShortcut(0, ui.KeyEscape) || panel.PressedOutside() {
		d.sheetID = ""
	}
}
