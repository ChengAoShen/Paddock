package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The desktop window is the page itself, drawn as the design mockups
// (design/mockups) are: a glass top bar, a glass navigation panel and glass
// content panels, all in the page, over the desktop seen through the
// window (a transparent window on the system's under-window material).
// The shell keeps what the page cannot do: the window and its material,
// the menu bar, the native terminal (its own window), notifications.

const titleBarHeight = 52

// Toast is a short message the page shows (pages rolled back, approvals
// sent from the menu).
var Toast = mygo.NewEvent[string]("toast")

// OpenPalette opens the page's command palette (⌘K from the menu bar).
var OpenPalette = mygo.NewEvent[bool]("palette")

type desktopShell struct {
	win *mygo.Window

	mu    sync.Mutex
	terms map[string]*termWindow // by session/name ("/" = a plain shell)
}

var desktop *desktopShell

func startDesktop() {
	d := &desktopShell{terms: map[string]*termWindow{}}
	desktop = d
	path := "/board"
	if !settings.get().Onboarded {
		path = "/onboarding"
	}
	opts := mygo.WindowOptions{
		Title:          "Paddock",
		URL:            "/#" + path,
		Width:          1440,
		Height:         900,
		MinWidth:       1080,
		MinHeight:      640,
		TitleBarStyle:  mygo.TitleBarHiddenInset,
		TitleBarHeight: titleBarHeight,
		Transparent:    true,
		Vibrancy:       mygo.VibrancyUnderWindow,
		StateKey:       "main-1440",
	}
	if nativeUI() {
		// The same window, chrome and material, drawn by package nui
		// instead of the web pages (PADDOCK_UI=native).
		opts.URL, opts.Content = "", ui.View(newNativeApp(path).View)
	}
	d.win = mygo.NewWindow(opts)
	if nuiApp != nil {
		nuiApp.Attach(d.win.Update)
	}
	onReload(func() {
		if p := d.win.Page(); p != nil {
			p.Reload()
		}
	})
	shell.onTerminal = func(id string) { d.openTerminal(id) }
	setAppMenu(d)
}

// go_ navigates the page.
func (d *desktopShell) go_(path string) {
	if path == "/terminal" {
		d.openTerminal("")
		return
	}
	if a := nuiApp; a != nil {
		a.Update(func() { a.Go(path) })
		return
	}
	_ = Navigate.Emit(d.win, path)
}

func (d *desktopShell) toast(msg string) {
	if a := nuiApp; a != nil {
		a.Update(func() { a.Toast(msg) })
		return
	}
	_ = Toast.Emit(d.win, msg)
}

// openPalette opens the command palette (⌘K from the menu bar).
func (d *desktopShell) openPalette() {
	if a := nuiApp; a != nil {
		a.Update(a.OpenPalette)
		return
	}
	_ = OpenPalette.Emit(d.win, true)
}

func (d *desktopShell) pagesReady(version string) { broadcastPagesStatus() }

// ── Terminal windows ───────────────────────────────────────

// termWindow is a native window around a terminal: an agent's own TUI,
// or a shell in its worktree.
type termWindow struct {
	win *mygo.Window

	mu     sync.Mutex
	term   termSession
	status string // shown under the terminal, or instead of it
	closed bool
}

// openTerminal shows a session's terminal, opening it the first time:
// its agent's own TUI ("" opens a shell in the home directory).
func (d *desktopShell) openTerminal(sessionID string) { d.openSessionTerminal(sessionID, "agent") }

// openShell shows a shell in a session's worktree.
func (d *desktopShell) openShell(sessionID string) { d.openSessionTerminal(sessionID, "shell") }

// openMachineShell shows a shell on a machine (its home folder): this one
// when node is "", another of the Hub's machines by its name.
func (d *desktopShell) openMachineShell(node, label string) {
	sid := "machine"
	if node != "" {
		sid += "@" + node
	}
	key := sid + "/shell"
	d.mu.Lock()
	if tw := d.terms[key]; tw != nil {
		d.mu.Unlock()
		tw.win.Show()
		tw.win.Focus()
		return
	}
	d.mu.Unlock()
	spec := termSpec{Session: sid}
	if hubTerminalsAvailable() {
		spec.Agentd = "shell"
	} else if node != "" {
		return // another machine's shell needs the Hub's terminals
	}
	tw := &termWindow{status: tr("Connecting…", "正在连接…")}
	tw.win = mygo.NewWindow(mygo.WindowOptions{
		Title: tr("Shell", "终端") + " · " + label, Width: 960, Height: 600, MinWidth: 480, MinHeight: 300,
		BackgroundColor: "light-dark(#ffffff, #1c1c1e)",
		Content:         ui.View(tw.view),
	})
	tw.win.OnClose(func(*mygo.CloseEvent) {
		tw.mu.Lock()
		tw.closed = true
		term := tw.term
		tw.mu.Unlock()
		if term != nil {
			term.Close()
		}
		d.mu.Lock()
		if d.terms[key] == tw {
			delete(d.terms, key)
		}
		d.mu.Unlock()
	})
	d.mu.Lock()
	d.terms[key] = tw
	d.mu.Unlock()
	go tw.run(spec, nil)
}

// openSessionTerminal shows a session's terminal name ("agent" or
// "shell"). With this machine's agentd or a paired Hub, the terminal is
// agentd's (the agent's TUI resumes the session's conversation, in
// terminal mode); with the sample workspace, or for a plain shell, it is
// a local pseudo-terminal.
func (d *desktopShell) openSessionTerminal(sessionID, name string) {
	if sessionID == "" {
		name = ""
	}
	key := sessionID + "/" + name
	d.mu.Lock()
	if tw := d.terms[key]; tw != nil && sessionID != "" {
		d.mu.Unlock()
		tw.win.Show()
		tw.win.Focus()
		return
	}
	d.mu.Unlock()

	spec, title := termSpec{Session: sessionID}, tr("Shell", "终端")
	var local []string // the TUI to run here when agentd cannot be reached
	if w := data.cached(); w != nil && sessionID != "" {
		for _, a := range w.Agents {
			if a.ID != sessionID {
				continue
			}
			title = a.ProgramName + " · " + a.Name
			if name == "shell" {
				title = tr("Shell", "终端") + " · " + a.Name
			}
			spec.Program = a.Program
			if dir := expandHome(a.Dir); dir != "" {
				if st, err := os.Stat(dir); err == nil && st.IsDir() {
					spec.Dir = dir
				}
			}
			if cmd := tuiCommand(a.Program); name == "agent" && cmd != "" && w.Source == "live" && !a.Offline && a.Device == hostnameOf(w) {
				local = []string{cmd}
			}
		}
		if hubTerminalsAvailable() {
			spec.Agentd = name
		} else {
			spec.Command = local
		}
	}
	tw := &termWindow{status: tr("Connecting…", "正在连接…")}
	tw.win = mygo.NewWindow(mygo.WindowOptions{
		Title: title, Width: 960, Height: 600, MinWidth: 480, MinHeight: 300,
		BackgroundColor: "light-dark(#ffffff, #1c1c1e)",
		Content:         ui.View(tw.view),
	})
	tw.win.OnClose(func(*mygo.CloseEvent) {
		tw.mu.Lock()
		tw.closed = true
		term := tw.term
		tw.mu.Unlock()
		if term != nil {
			term.Close() // agentd's terminal keeps running
		}
		d.mu.Lock()
		if d.terms[key] == tw {
			delete(d.terms, key)
		}
		d.mu.Unlock()
	})
	d.mu.Lock()
	d.terms[key] = tw
	d.mu.Unlock()
	go tw.run(spec, local)
}

// run attaches or starts the terminal (off the main thread: reaching a
// Hub takes a while) and follows it: when the program ends the window
// closes, or says why it did not.
func (tw *termWindow) run(spec termSpec, local []string) {
	term, err := openTerm(spec)
	var op *net.OpError
	if err != nil && spec.Agentd != "" && data.source().Kind() == "live" && errors.As(err, &op) {
		// agentd is not running here: a local terminal, as without one.
		log.Printf("terminal: agentd: %v; using a local terminal", err)
		spec.Agentd, spec.Command = "", local
		term, err = openTerm(spec)
	}
	tw.mu.Lock()
	if tw.closed {
		tw.mu.Unlock()
		if term != nil {
			term.Close()
		}
		return
	}
	if err != nil {
		tw.status = tr("The terminal could not start: ", "终端无法启动：") + err.Error()
	} else {
		tw.term, tw.status = term, ""
		if term.Readonly() {
			tw.status = tr("View only: this device can watch this terminal but not type in it.", "只读：此设备只能观看这个终端，不能输入。")
		}
	}
	tw.mu.Unlock()
	tw.win.Invalidate()
	if term == nil {
		return
	}
	<-term.Done()
	code, ok := term.Exit()
	tw.mu.Lock()
	closed := tw.closed
	switch {
	case !ok:
		tw.status = tr("Disconnected from the terminal.", "与终端的连接已断开。")
	default:
		tw.status = fmt.Sprintf(tr("Exited (code %d).", "已退出（代码 %d）。"), code)
	}
	tw.mu.Unlock()
	if closed {
		return
	}
	// The agent's TUI ended (the session is back in conversation mode),
	// or a shell exited cleanly: nothing more to see.
	if ok && (spec.Agentd == "agent" || code == 0) {
		tw.win.Close()
		return
	}
	tw.win.Invalidate()
}

func (tw *termWindow) view(c *ui.Context) {
	t := c.Theme()
	tw.mu.Lock()
	term, status := tw.term, tw.status
	tw.mu.Unlock()
	switch {
	case term == nil:
		ui.Text(c, status).Padding(24).TextColor(t.TextMuted)
	case status == "":
		term.View(c).Fill().AutoFocus()
	default:
		ui.Column(c).Fill().Children(func() {
			term.View(c).Grow(1).AutoFocus()
			ui.Text(c, status).Padding(6).FontSize(12).TextColor(t.TextMuted)
		})
	}
}

func hostnameOf(w *client.Workspace) string {
	for _, d := range w.Devices {
		if d.This || d.Kind == "hub" {
			return d.Name
		}
	}
	return ""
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

// tr picks the shell's string for the pages' language.
func tr(en, zh string) string {
	if uiLanguage() == "zh" {
		return zh
	}
	return en
}

// uiLanguage is "zh" or "en": the setting, else the system's language.
func uiLanguage() string {
	switch l := settings.get().Language; l {
	case "zh", "en":
		return l
	}
	for _, k := range []string{"PADDOCK_LANG", "LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := os.Getenv(k); v != "" {
			if strings.HasPrefix(strings.ToLower(v), "zh") {
				return "zh"
			}
			return "en"
		}
	}
	if l := mygo.App.Locale(); strings.HasPrefix(strings.ToLower(l), "zh") {
		return "zh"
	}
	return "en"
}

var _ = log.Printf
