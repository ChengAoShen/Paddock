package newtask_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The agents' permission is chosen in one place, each agent's row: the
// same four modes of Paddock for every program, a program that cannot
// ask having "Ask before changes" disabled.

// noAsk is the sample with Kimi CLI as a program that has no mode that
// asks first (as OpenCode, Kimi and Pi were found once).
type noAsk struct {
	recordTasks
}

func (n *noAsk) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := n.Mock.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Programs = slices.Clone(w.Programs)
		for i := range cp.Programs {
			if cp.Programs[i].ID == "kimi" {
				cp.Programs[i].NoAsk = true
				cp.Programs[i].Can = nil
			}
		}
		w = &cp
	}
	return w, err
}

func permApp(t *testing.T, lang string) (*nui.App, *noAsk) {
	t.Helper()
	nui.SetLang(lang)
	nui.SyncReads = true
	t.Cleanup(func() { nui.SyncReads = false })
	client.SetLanguage("en", true)
	src := &noAsk{recordTasks{Mock: client.NewMock(false)}}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/new", Sync: true})
	t.Cleanup(a.Close)
	if lang != "en" {
		a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
	}
	return a, src
}

// pickers are the rows' permission pickers, top to bottom.
func pickers(tt *ui.Tester) []ui.AccessInfo {
	var out []ui.AccessInfo
	for _, x := range tt.AccessAll() {
		if x.Description == nui.T("Permission mode") && x.Bounds.W > 0 {
			out = append(out, x)
		}
	}
	return out
}

func clickInfo(tt *ui.Tester, x ui.AccessInfo) {
	tt.ClickAt(x.Bounds.X+x.Bounds.W/2, x.Bounds.Y+x.Bounds.H/2)
	frames(tt, 2)
}

// choose picks mode in the i-th row's picker.
func choose(t *testing.T, tt *ui.Tester, i int, mode string) {
	t.Helper()
	ps := pickers(tt)
	if i >= len(ps) {
		t.Fatalf("row %d: %d pickers", i, len(ps))
	}
	clickInfo(tt, ps[i])
	if err := tt.ChooseMenuItem(mode); err != nil {
		t.Fatalf("row %d: %v: %q", i, err, tt.Menu())
	}
	frames(tt, 2)
}

func modesOf(ms []client.Member) []string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Mode)
	}
	return out
}

func TestPermissionPerAgent(t *testing.T) {
	a, src := permApp(t, "en")
	tt := ui.NewTester(a.View, 1440, 2400)
	frames(tt, 3)
	// The page-wide control is gone: its three segments were buttons.
	for _, x := range tt.AccessAll() {
		if x.Role == ui.RoleButton && (x.Name == "Ask before changes" && x.Description != nui.T("Permission mode")) {
			t.Errorf("a permission button outside the rows: %+v", x)
		}
	}
	if err := tt.Click("Lead + workers"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if n := len(pickers(tt)); n != 3 {
		t.Fatalf("%d pickers for a lead and two workers", n)
	}
	// Every program gets the four modes, in Paddock's words.
	clickInfo(tt, pickers(tt)[1]) // Codex
	menu := tt.Menu()
	for _, want := range []string{"Ask before changes", "Auto-allow edits", "Read-only plan", "Bypass", "Codex sometimes says it cannot write instead of asking."} {
		if !slices.Contains(menu, want) {
			t.Errorf("Codex's menu has no %q: %q", want, menu)
		}
	}
	tt.CloseMenu()
	frames(tt, 2)

	// The lead in plan; a new worker takes the lead's mode.
	choose(t, tt, 0, "Read-only plan")
	if err := tt.Click("Add worker"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	ps := pickers(tt)
	if len(ps) != 4 || ps[3].Name != "Read-only plan" {
		t.Fatalf("the new worker's mode: %+v", ps)
	}
	choose(t, tt, 1, "Auto-allow edits")
	// The start card says them in one line.
	if !tt.HasText("lead Read-only plan · 2 agents Auto-allow edits · 1 agent Read-only plan") {
		t.Errorf("summary: %q", tt.Texts())
	}
	// "Set all" sets every row.
	if err := tt.Click("Set all"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if err := tt.ChooseMenuItem("Bypass"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	frames(tt, 2)
	for i, p := range pickers(tt) {
		if p.Name != nui.Bypass() {
			t.Errorf("row %d after Set all: %q", i, p.Name)
		}
	}
	choose(t, tt, 2, "Ask before changes")
	typeInto(t, tt, "What should the agents do? Optional: left empty, the lead waits for your first message", "Add passkey sign-in")
	frames(tt, 2)
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if len(src.made) != 1 {
		t.Fatalf("%d tasks made", len(src.made))
	}
	nt := src.made[0]
	if got := modesOf(nt.Members); !slices.Equal(got, []string{"bypass", "bypass", "ask", "bypass"}) || nt.Permission != "" {
		t.Fatalf("sent modes %q, permission %q", got, nt.Permission)
	}
}

// A program that cannot ask: "Ask before changes" is disabled with why,
// and its row starts in the first mode it takes.
func TestPermissionProgramThatCannotAsk(t *testing.T) {
	a, _ := permApp(t, "en")
	tt := ui.NewTester(a.View, 1440, 2400)
	frames(tt, 3)
	if err := tt.Click("Program"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if err := tt.ChooseMenuItem("Kimi CLI · Experimental"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	frames(tt, 3)
	ps := pickers(tt)
	if len(ps) != 1 || ps[0].Name != "Auto-allow edits" {
		t.Fatalf("Kimi's row: %+v", ps)
	}
	clickInfo(tt, ps[0])
	if !slices.Contains(tt.Menu(), "Kimi CLI does not ask before changes. Use it only where that is fine.") {
		t.Errorf("no note: %q", tt.Menu())
	}
	if err := tt.ChooseMenuItem("Ask before changes"); err == nil {
		t.Error("Ask before changes could be chosen for a program that cannot ask")
	}
}

// Each program's limits, as its records carry them.
func TestModeLimits(t *testing.T) {
	nui.SetLang("en")
	w := &client.Workspace{Programs: []client.Program{
		{ID: "claude", Name: "Claude Code", Can: &client.ProgramCan{Sessions: true, Approvals: true}},
		{ID: "codex", Name: "Codex", Can: &client.ProgramCan{Sessions: true, Approvals: true}},
		{ID: "pi", Name: "Pi", Can: &client.ProgramCan{Sessions: true, Approvals: true, EditsAsk: true}},
		{ID: "kimi", Name: "Kimi CLI", NoAsk: true},
		{ID: "x", Name: "X", Can: &client.ProgramCan{Sessions: true}},
	}, Defaults: map[string]client.AgentDefault{}}
	for _, c := range []struct {
		prog, mode, want string
		offAsk, note     bool
	}{
		{"claude", "", "ask", false, false},
		{"claude", "acceptEdits", "edits", false, false},
		{"claude", "bypassPermissions", "bypass", false, false},
		{"codex", "full-access", "bypass", false, true},
		{"codex", "read-only", "ask", false, true},
		{"pi", "plan", "plan", false, false},
		{"kimi", "", "edits", true, true},
		{"kimi", "ask", "edits", true, true},
		{"kimi", "bypass", "bypass", true, true},
		{"x", "", "edits", true, true},
	} {
		l := nui.LimitsOf(w, c.prog)
		if got := nui.EffectiveMode(w, c.prog, c.mode); got != c.want || (l.Off["ask"] != "") != c.offAsk || (l.Note != "") != c.note {
			t.Errorf("%s %q: %q off %v note %q", c.prog, c.mode, got, l.Off, l.Note)
		}
	}
	if nui.LimitsOf(w, "pi").Hint["edits"] == "" {
		t.Error("Pi: no word that it asks before edits too")
	}
	w.Defaults["codex"] = client.AgentDefault{Driver: "native"}
	if nui.LimitsOf(w, "codex").Note != "" {
		t.Error("Codex on Paddock's driver asks first: no note")
	}
}

// Pictures of the agents' permission, in Chinese, wide and narrow: a
// single agent, a lead and two workers in mixed modes, a program that
// cannot ask with its menu open, the "Set all" menu:
// NUI_SHOTS=dir go test ./nui/pages/newtask -run TestPermShots.
func TestPermShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	save := func(tt *ui.Tester, name string) {
		nuitest.SavePNG(t, filepath.Join(dir, name+".png"), tt.Image())
	}
	for _, w := range []int{1440, 1000} {
		sw := "-zh-" + itoa(w)
		a, _ := permApp(t, "zh")
		tt := ui.NewTester(a.View, w, 2000)
		tt.SetScale(2)
		frames(tt, 3)
		save(tt, "perm-single"+sw)

		if err := tt.Click("主控 + 工作 Agent"); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		frames(tt, 3)
		save(tt, "perm-team"+sw)
		choose(t, tt, 1, "改动前询问")
		choose(t, tt, 2, "只读规划")
		save(tt, "perm-team-mixed"+sw)
		clickInfo(tt, pickers(tt)[1])
		save(tt, "perm-team-menu"+sw)
		tt.CloseMenu()
		frames(tt, 2)
		if err := tt.Click("全部设为"); err != nil {
			t.Fatal(err)
		}
		frames(tt, 2)
		save(tt, "perm-setall-menu"+sw)
		tt.CloseMenu()
		frames(tt, 2)
		// An advisor and a reviewer: read-only, fixed.
		if err := tt.Click("执行者 + 顾问"); err != nil {
			t.Fatal(err)
		}
		frames(tt, 3)
		save(tt, "perm-advisor"+sw)

		a2, _ := permApp(t, "zh")
		tt2 := ui.NewTester(a2.View, w, 2000)
		tt2.SetScale(2)
		frames(tt2, 3)
		if err := tt2.Click("程序"); err != nil {
			t.Fatal(err)
		}
		frames(tt2, 2)
		if err := tt2.ChooseMenuItem("Kimi CLI · 实验性"); err != nil {
			t.Fatalf("%v: %q", err, tt2.Menu())
		}
		frames(tt2, 3)
		clickInfo(tt2, pickers(tt2)[0])
		save(tt2, "perm-noask-menu"+sw)
	}
}
