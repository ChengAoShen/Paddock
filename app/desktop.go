package main

import (
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/internal/applog"
)

// The desktop window shows the native UI (package nui), drawn as the
// design mockups (design/mockups) are: a glass top bar, a glass
// navigation panel and glass content panels over the desktop seen
// through the window (a transparent window on the system's under-window
// material). The shell adds the menu bar, the native terminal (its own
// windows) and notifications.

const titleBarHeight = 52

type desktopShell struct {
	win *mygo.Window
	// update is the main window's Update, nil until it is made.
	update func(func())

	mu    sync.Mutex
	terms map[string]*termWindow // by session/name ("/<n>" = a plain shell)
	// The terminal panel docked at the bottom of the main window: its
	// tabs (keys of terms, in order), the one shown, whether it is open.
	dock       []string
	dockActive string
	dockOpen   bool
	popped     []string // keys of terminals in windows of their own
	shells     int
	// rev is set anew as the terminals change: what draws the panel reads
	// it (changed), the fields themselves being shared between goroutines.
	rev *ui.Signal[int]
}

var desktop *desktopShell

// quitAsked is set once quitting was asked for knowingly (the person
// answered quitask.go's question, an update relaunches): the quit goes on.
var quitAsked atomic.Bool

func startDesktop() {
	d := &desktopShell{terms: map[string]*termWindow{}, rev: ui.NewSignal(0)}
	desktop = d
	st := settings.get()
	path := "/home" // the Overview is the start page
	if !st.Onboarded {
		path = "/onboarding"
	}
	a := newNativeApp(path)
	setAppMenu(d) // before the window, whose view takes its shortcuts
	d.win = mygo.NewWindow(mygo.WindowOptions{
		Title:          "Paddock",
		Width:          1440,
		Height:         900,
		MinWidth:       1080,
		MinHeight:      640,
		TitleBarStyle:  mygo.TitleBarHiddenInset,
		TitleBarHeight: titleBarHeight,
		Transparent:    true,
		Vibrancy:       mygo.VibrancyUnderWindow,
		StateKey:       "main-1440",
		Content:        ui.View(withShortcuts(a.View)),
		Hidden:         startsInBackground(), // opened at login: the menu bar icon shows it
	})
	d.update = d.win.Update
	configureFullScreenTitleBar(d.win)
	// A Hub this computer joined is read much less often while the window
	// is hidden or minimized (client.SetForeground): through the relay,
	// every read is billed to the relay everyone shares.
	client.SetForeground(!startsInBackground())
	d.win.OnHide(func() { client.SetForeground(false) })
	d.win.OnMinimize(func() { client.SetForeground(false) })
	d.win.OnShow(func() { client.SetForeground(true) })
	d.win.OnRestore(func() { client.SetForeground(true) })
	// Asleep, the notices of the Hub it joined were lost; a window left
	// open never went away.
	mygo.Power.OnResume(client.Woke)
	askBeforeQuit(d)
	watchInstalls()
	// The red close button hides the window, as ⌘W does: this app is the
	// Hub, and closing its window quit it (the owner's Hub went down that
	// way, and every device lost it). Quit is ⌘Q or the menu bar icon. A
	// quit under way closes the window for real.
	var quitting atomic.Bool
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) { quitting.Store(e.SessionEnding || !e.DefaultPrevented()) })
	mygo.App.OnQuitCanceled(func() { quitting.Store(false) })
	d.win.OnClose(func(e *mygo.CloseEvent) {
		if quitting.Load() {
			return
		}
		e.PreventDefault()
		client.SetForeground(false) // closed is hidden: read only after a change
		hideWindow(d.win)
	})
	a.Attach(d.win.Update)
	shell.onTerminal = func(id string) { d.openTerminal(id) }
	// The main window, hidden by ⌘W, shows again from the Dock icon.
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			if d.win.IsMinimized() {
				d.win.Restore()
			}
			d.win.Show()
		}
	})
	d.startTray()
	mygo.App.OnNotificationClick(d.noticeClicked)
	// The Hub hosted here ends its sessions and leaves the relay; the
	// forwarded ports close; this computer's node (when it runs agents for
	// the Hub) stops, to start again at the next launch; last, this
	// machine's gateway and agentd close: the agents get their stop and the
	// databases close. A real quit only (⌘Q, the menu bar's Quit, the
	// session ending, an update's relaunch): a closed window keeps the Hub.
	mygo.App.OnQuit(func() {
		done := make(chan struct{})
		go func() { closeForwards(); close(done) }()
		select {
		case <-done:
		case <-time.After(time.Second): // a connection being made holds the link
		}
		stopped := make(chan struct{})
		go func() { thisNode.stop(); close(stopped) }()
		select {
		case <-stopped:
		case <-time.After(5 * time.Second):
		}
		stopHubHosting()
		closeLocal(localCloseWait)
		applog.Flush() // the log's last records
	})
}

// go_ goes to a page.
func (d *desktopShell) go_(path string) {
	if path == "/terminal" {
		d.openTerminal("")
		return
	}
	a := nuiApp
	a.Update(func() { a.Go(path) })
}

// openNew opens the "＋ New" menu over the page shown (⌘N from the menu
// bar).
func (d *desktopShell) openNew() {
	a := nuiApp
	a.Update(func() { a.OpenNew(nui.NewAt{}) })
}

// openPalette opens the command palette (⌘K from the menu bar).
func (d *desktopShell) openPalette() {
	a := nuiApp
	a.Update(a.OpenPalette)
}

// nextAttention opens the next session that needs the person (⌘J from the
// menu bar).
func (d *desktopShell) nextAttention() {
	a := nuiApp
	a.Update(a.NextAttention)
}

// ── Terminal windows ───────────────────────────────────────

// termWindow is a native window around a terminal: an agent's own TUI,
// or a shell in its worktree.
type termWindow struct {
	win *mygo.Window // nil while docked in the main window's terminal panel

	key, title string
	onClose    func() // once, when it closes for good
	closeOnce  sync.Once

	mu     sync.Mutex
	term   termSession
	status string // shown under the terminal, or instead of it
	closed bool
	shown  *ui.Signal[termShown] // term and status as the views show them (tell)
}

// termShown is what a terminal's view shows.
type termShown struct {
	term   termSession
	status string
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
		d.show(tw)
		return
	}
	d.mu.Unlock()
	spec := termSpec{Session: sid}
	if hubTerminalsAvailable() {
		spec.Agentd = "shell"
	} else if node != "" {
		return // another machine's shell needs the Hub's terminals
	}
	d.present(key, tr("Shell", "终端")+" · "+label, &termWindow{}, spec, nil)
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
		d.show(tw)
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
	if sessionID == "" {
		// Plain shells: as many as asked for, each a tab of its own.
		d.mu.Lock()
		d.shells++
		key = fmt.Sprintf("/%d", d.shells)
		d.mu.Unlock()
	}
	d.present(key, title, &termWindow{}, spec, local)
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
		tw.status = tr("The terminal could not start: ", "终端没能启动：") + err.Error()
	} else {
		tw.term, tw.status = term, ""
		if term.Readonly() {
			tw.status = tr("View only: this device can watch this terminal but not type in it.", "只读：此设备只能观看这个终端，不能输入。")
		}
	}
	tw.mu.Unlock()
	tw.tell()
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
	// A shell on the Hub may end without a code (Ctrl-D over the
	// connection): it ended all the same.
	if (ok && (spec.Agentd == "agent" || code == 0)) || (!ok && spec.Agentd == "shell") {
		mygo.RunOnMain(func() { desktop.closeTerm(tw) })
		return
	}
	tw.tell()
}

// tell shows the terminal and its status as they are now, wherever the
// terminal shows.
func (tw *termWindow) tell() {
	desktop.update(func() {
		tw.mu.Lock()
		v := termShown{tw.term, tw.status}
		tw.mu.Unlock()
		tw.shown.Set(v)
	})
}

// windowView is a popped-out terminal's window: a slim bar to put it back
// into the panel, over the terminal.
func (tw *termWindow) windowView() {
	dark := ui.DarkTheme()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
		ui.Row().Style(s.Height(30), s.Padding(0, 8, 0, 12), s.Align(s.Center), s.NoShrink(true), s.Background(s.Hex("#18181b"))).Children(func() {
			ui.Text(tw.title).Style(s.FontSize(12), s.TextColor(dark.TextMuted), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
			back := tr("Back to the panel", "放回面板")
			ui.ButtonBase().Style(s.Height(22), s.Padding(0, 8), s.Radius(5), s.Hover(s.Background(s.Hex("#2a2a2e")))).Label(back).
				Children(func() { ui.Text(back).Style(s.FontSize(12), s.TextColor(dark.Text)) }).
				OnClick(func() { mygo.RunOnMain(func() { desktop.dockBack(tw) }) })
		})
		ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(tw.body)
	})
}

// body is the terminal, with its status under it or instead of it.
func (tw *termWindow) body() {
	muted := s.TextColor(ui.DarkTheme().TextMuted)
	status := func() string { return tw.shown.Get().status }
	ui.DynamicOn(func() termSession { return tw.shown.Get().term }, func(term termSession) {
		if term == nil {
			ui.Text(status).Style(s.Padding(24), muted)
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			term.View().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).AutoFocus()
			ui.Show(func() bool { return status() != "" }, func() { ui.Text(status).Style(s.Padding(6), s.FontSize(12), muted) })
		})
	})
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

// tr picks the shell's string for the UI's language.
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
	return osLanguage(mygo.App.PreferredLanguages())
}

// osLanguage is "zh" or "en" by the system's languages, most preferred
// first: the first of them that is Chinese or English. (The toolkit's
// Locale picks among the app's catalogs, and Paddock has none, so it is
// always English: a phone set to Chinese showed English.)
func osLanguage(preferred []string) string {
	for _, l := range preferred {
		switch l = strings.ToLower(l); {
		case strings.HasPrefix(l, "zh"):
			return "zh"
		case strings.HasPrefix(l, "en"):
			return "en"
		}
	}
	return "en"
}

var _ = log.Printf
