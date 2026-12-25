package agents

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
	"paddock/internal/config/hometest"
)

func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}

// saved keeps the defaults set, and answers how a program is set up.
type saved struct {
	*sample.Mock
	set []client.AgentDefault
}

func (s *saved) SetDefault(ctx context.Context, id string, d client.AgentDefault) error {
	s.set = append(s.set, d)
	return s.Mock.SetDefault(ctx, id, d)
}

func open(t *testing.T, lang, path string, w, h float32) (*saved, *nui.App, *ui.Tester) {
	t.Helper()
	src := &saved{Mock: sample.New(false)}
	phone := w < 500
	a, _ := nuitest.App(t, src, lang, path, nui.Platform{Sample: true, Phone: phone, ShellVersion: "test"})
	view := a.View
	if phone {
		view = a.PhoneView(path)
	}
	return src, a, nuitest.Window(t, view, w, h)
}

// The list at the left, the first program's panel at the right; another
// chosen shows its own. What the page is for is its title's tip.
func TestPage(t *testing.T) {
	_, a, tt := open(t, "en", "/agents", 1440, 1300)
	nuitest.Want(t, tt, "Claude Code", "Codex", "Not installed", "Quota pool", "Through the quota pool", "Also on:", "Allowed without asking",
		"accounts are on the Quotas page, groups on the Routing page.")
	was := tt.Stats().Made
	a.Refresh()
	nuitest.Settle(tt)
	if n := tt.Stats().Made - was; n != 0 {
		t.Errorf("a read with nothing new made %d elements", n)
	}
	for _, x := range tt.AccessAll() {
		if x.Name == "Agent programs" && x.Bounds.X > 250 {
			nuitest.TipBesideRect(t, tt, x.Bounds, "Coding agents on each machine and how each starts")
			break
		}
	}
	nuitest.Click(t, tt, "OpenCode")
	nuitest.Want(t, tt, "Uses the pool, switching when an account runs out", "Set up")
	nuitest.Gone(t, tt, "Through the quota pool")
	if got := a.Router.Location(); got != "/agents?program=opencode" {
		t.Errorf("at %s", got)
	}
}

// What is typed is saved once it rests; what cannot be saved is said; a
// choice is saved at once and keeps what was typed.
func TestPanelSaves(t *testing.T) {
	src, _, tt := open(t, "en", "/agents", 1440, 2200)
	nuitest.Click(t, tt, "More", "No limit")
	tt.Type("40")
	nuitest.Settle(tt)
	if len(src.set) != 0 {
		t.Fatalf("saved before it rested: %+v", src.set)
	}
	tt.Advance(2 * nui.FormDelay)
	nuitest.Settle(tt)
	if n := len(src.set); n != 1 || src.set[0].MaxTurns != 40 {
		t.Fatalf("saved %+v", src.set)
	}
	tt.Type("x")
	tt.Advance(2 * nui.FormDelay)
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Max turns must be a whole number.")
	if len(src.set) != 1 {
		t.Fatalf("a bad value was saved: %+v", src.set[1:])
	}
	tt.Key(0, ui.KeyBackspace)
	tt.Advance(2 * nui.FormDelay)
	nuitest.Settle(tt)
	nuitest.Gone(t, tt, "Max turns must be a whole number.")
	nuitest.Click(t, tt, "Accept Edits")
	for _, x := range tt.AccessAll() {
		if x.Bounds.H == 32 && x.Bounds.X > 250 && strings.HasPrefix(x.Name, "Plan") {
			pick(t, tt, x.Name)
			break
		}
	}
	if last := src.set[len(src.set)-1]; last.Mode != "plan" || last.MaxTurns != 40 {
		t.Fatalf("saved %+v", last)
	}
	nuitest.Gone(t, tt, "Accept Edits")
}

// A rule is added to the tools allowed; leaving the program saves what is
// waiting.
func TestToolRules(t *testing.T) {
	src, _, tt := open(t, "en", "/agents", 1440, 1300)
	nuitest.Click(t, tt, "Change", "A tool or rule, such as Bash(git diff:*) or WebSearch")
	tt.Type("WebSearch")
	tt.Key(0, ui.KeyEnter)
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Remove WebSearch")
	nuitest.Click(t, tt, "Codex")
	if len(src.set) != 1 || !slices.Equal(src.set[0].AllowedTools, []string{"WebSearch"}) {
		t.Fatalf("saved %+v", src.set)
	}
}

// The machine picker lists every machine, the offline ones not to be
// chosen; another machine's programs have no settings here.
func TestMachinePicker(t *testing.T) {
	_, _, tt := open(t, "en", "/agents", 1440, 1300)
	nuitest.Click(t, tt, "Studio Mac")
	nuitest.Want(t, tt, "build-server", "gpu-workstation", "Offline")
	_ = tt.Click("gpu-workstation")
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Through the quota pool")
	if !tt.HasText("Offline") {
		nuitest.Click(t, tt, "Studio Mac")
	}
	pick(t, tt, "build-server")
	nuitest.Gone(t, tt, "Through the quota pool", "Allowed without asking")
}

// pick chooses the option named name of the list open.
func pick(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	for _, x := range tt.AccessAll() {
		if x.Name == name && x.Bounds.H == 32 && x.Bounds.X > 250 { // not the sidebar's row
			tt.ClickAt(ui.Point{X: x.Bounds.X + x.Bounds.W/2, Y: x.Bounds.Y + x.Bounds.H/2})
			nuitest.Settle(tt)
			return
		}
	}
	t.Fatalf("no option %q", name)
}

// Pictures in Chinese, on a computer and a phone (NUI_SHOTS=<dir>).
func TestAgentsShots(t *testing.T) {
	for _, x := range []struct {
		name, path string
		w, h       float32
		click      string
	}{
		{"agents", "/agents", 1440, 1300, ""},
		{"agents-more", "/agents", 1440, 1900, "More"},
		{"agents-codex", "/agents?program=codex", 1440, 1300, "More"},
		{"agents-open", "/agents?program=opencode", 1440, 1300, ""},
		{"agents-setup", "/agents?program=opencode", 1440, 1300, "Set up"},
		{"agents-machines", "/agents", 1440, 1300, "Studio Mac"},
		{"agents-phone", "/agents", 402, 1300, ""},
		{"agents-phone-one", "/agents?program=claude", 402, 2600, "More"},
	} {
		t.Run(x.name, func(t *testing.T) {
			_, _, tt := open(t, "zh", x.path, x.w, x.h)
			if x.click != "" {
				nuitest.Click(t, tt, nui.T(x.click))
			}
			nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), x.name)
		})
	}
}
