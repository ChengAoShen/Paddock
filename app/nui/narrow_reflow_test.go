package nui_test

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// At 650 wide with the sidebar open, Routing's diagram and the list of
// conversations make room for their texts: the diagram's boxes stood over
// one another ("grou", "clau"), a row's title was cut to one character.
func TestNarrowWithSidebarReflows(t *testing.T) {
	nui.SetLang("zh")
	client.SetLanguage("zh", true)
	defer func() { nui.SetLang("en"); client.SetLanguage("en", true) }()
	open := func(path string) *ui.Tester {
		a, _ := newApp(t, path)
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt := ui.NewTester(a.View, 650, 2000)
		settleHead(tt) // and closes the import dialog another test left open
		if !tt.HasText(nui.T("Hide sidebar")) {
			a.ToggleNav()
		}
		for range 4 {
			tt.Frame()
		}
		return tt
	}

	// Routing: no text of the diagram over another.
	tt := open("/routing")
	var texts []ui.AccessInfo
	for _, e := range tt.AccessAll() {
		// the diagram's boxes are buttons, their texts in them
		if (e.Role == ui.RoleText || e.Role == ui.RoleButton) && e.Bounds.W > 0 && e.Bounds.X > 240 && e.Bounds.Y > 250 && e.Bounds.Y < 1000 {
			texts = append(texts, e)
		}
	}
	if len(texts) < 10 {
		t.Fatalf("routing: %d texts in %q", len(texts), tt.Texts())
	}
	for i, a := range texts {
		for _, b := range texts[i+1:] {
			if overlap(a.Bounds, b.Bounds) && !inside(a.Bounds, b.Bounds) && !inside(b.Bounds, a.Bounds) {
				t.Errorf("routing: %q %v over %q %v", a.Name, a.Bounds, b.Name, b.Bounds)
			}
		}
	}

	// Conversations: a row gives its title the room of the project chip
	// (the project goes in the line under the title) and of the status's
	// word (its dot stays).
	tt = open("/sessions")
	rows := 0
	for _, e := range tt.AccessAll() {
		if e.Role != ui.RoleButton || e.Bounds.Y < 450 || e.Bounds.H != 52 || e.Bounds.W < 300 {
			continue
		}
		rows++
		if !strings.Contains(e.Name, "Paddock · ") && !strings.Contains(e.Name, "Research · ") && !strings.Contains(e.Name, "Platform · ") {
			t.Errorf("conversations: no project in the line under the title: %q", e.Name)
		}
		for _, s := range []client.Status{client.StatusRunning, client.StatusWaiting} {
			if strings.Contains(e.Name, nui.StatusText(s)) {
				t.Errorf("conversations: the status's word in a narrow row: %q", e.Name)
			}
		}
	}
	if rows < 3 {
		for _, e := range tt.AccessAll() {
			if e.Role == ui.RoleButton && e.Bounds.Y > 400 {
				t.Logf("%q %v", e.Name, e.Bounds)
			}
		}
		t.Errorf("conversations: %d rows", rows)
	}
}

// inside reports whether a lies within b.
func inside(a, b ui.Rect) bool {
	return a.X >= b.X-1 && a.Y >= b.Y-1 && a.X+a.W <= b.X+b.W+1 && a.Y+a.H <= b.Y+b.H+1
}

func overlap(a, b ui.Rect) bool {
	const in = 1 // touching edges are not over each other
	return a.X+in < b.X+b.W && b.X+in < a.X+a.W && a.Y+in < b.Y+b.H && b.Y+in < a.Y+a.H
}

// A program's row of three lines (also on other machines) keeps room
// above and below it: its name and its last line touched the hairlines.
func TestAgentRowsHaveRoom(t *testing.T) {
	a, _ := newApp(t, "/agents")
	tt := ui.NewTester(a.View, 1440, 900)
	settleHead(tt)
	var claude, codex ui.Rect
	for _, e := range tt.AccessAll() {
		b := e.Bounds
		if e.Role != ui.RoleText || b.Y < 120 {
			continue
		}
		if e.Name == "Claude Code" && claude.H == 0 {
			claude = b
		}
		if e.Name == "Codex" && codex.H == 0 {
			codex = b
		}
	}
	// the lowest text of Claude Code's row: under its name, at its left,
	// above Codex
	last := claude
	for _, e := range tt.AccessAll() {
		b := e.Bounds
		if e.Role == ui.RoleText && b.Y > claude.Y && b.Y+b.H < codex.Y && b.X < claude.X+200 && b.Y+b.H > last.Y+last.H {
			last = b
		}
	}
	if claude.H == 0 || codex.H == 0 || last == claude {
		t.Fatalf("no rows: %v %v %v", claude, codex, last)
	}
	if gap := codex.Y - (last.Y + last.H); gap < 10 {
		t.Errorf("%.1f between Claude Code's last line and Codex's name", gap)
	}
}
