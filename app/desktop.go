package main

import (
	"log"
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
	terms map[string]*termWindow // by session ("" = a plain shell)
}

var desktop *desktopShell

func startDesktop() {
	d := &desktopShell{terms: map[string]*termWindow{}}
	desktop = d
	path := "/board"
	if !settings.get().Onboarded {
		path = "/onboarding"
	}
	d.win = mygo.NewWindow(mygo.WindowOptions{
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
	})
	onReload(func() { d.win.Page().Reload() })
	shell.onTerminal = func(id string) { d.openTerminal(id) }
	setAppMenu(d)
}

// go_ navigates the page.
func (d *desktopShell) go_(path string) {
	if path == "/terminal" {
		d.openTerminal("")
		return
	}
	_ = Navigate.Emit(d.win, path)
}

func (d *desktopShell) toast(msg string) { _ = Toast.Emit(d.win, msg) }

func (d *desktopShell) pagesReady(version string) { broadcastPagesStatus() }

// ── Terminal windows ───────────────────────────────────────

// termWindow is a native window around a terminal: an agent's own TUI,
// or a shell in its worktree.
type termWindow struct {
	win  *mygo.Window
	term termSession
	err  string
}

// openTerminal shows a session's terminal, opening it the first time:
// its agent's own TUI when the program is on this machine, else a shell
// in its directory. "" opens a shell in the home directory.
func (d *desktopShell) openTerminal(sessionID string) {
	d.mu.Lock()
	if tw := d.terms[sessionID]; tw != nil && sessionID != "" {
		d.mu.Unlock()
		tw.win.Show()
		tw.win.Focus()
		return
	}
	d.mu.Unlock()

	spec, title := termSpec{Session: sessionID}, tr("Shell", "终端")
	if w := data.cached(); w != nil && sessionID != "" {
		for _, a := range w.Agents {
			if a.ID != sessionID {
				continue
			}
			title = a.ProgramName + " · " + a.Name
			spec.Program = a.Program
			if dir := expandHome(a.Dir); dir != "" {
				if st, err := os.Stat(dir); err == nil && st.IsDir() {
					spec.Dir = dir
				}
			}
			if cmd := tuiCommand(a.Program); cmd != "" && w.Source == "live" && !a.Offline && a.Device == hostnameOf(w) {
				spec.Command = []string{cmd}
			}
		}
	}
	tw := &termWindow{}
	term, err := openTerm(spec)
	if err != nil {
		tw.err = tr("The terminal could not start: ", "终端无法启动：") + err.Error()
	} else {
		tw.term = term
	}
	tw.win = mygo.NewWindow(mygo.WindowOptions{
		Title: title, Width: 960, Height: 600, MinWidth: 480, MinHeight: 300,
		BackgroundColor: "light-dark(#ffffff, #1c1c1e)",
		Content:         ui.View(tw.view),
	})
	tw.win.OnClose(func(*mygo.CloseEvent) {
		if tw.term != nil {
			tw.term.Close()
		}
		d.mu.Lock()
		if d.terms[sessionID] == tw {
			delete(d.terms, sessionID)
		}
		d.mu.Unlock()
	})
	d.mu.Lock()
	d.terms[sessionID] = tw
	d.mu.Unlock()
}

func (tw *termWindow) view(c *ui.Context) {
	t := c.Theme()
	if tw.term != nil {
		tw.term.View(c).Fill().AutoFocus()
		return
	}
	ui.Text(c, tw.err).Padding(24).TextColor(t.TextMuted)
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
