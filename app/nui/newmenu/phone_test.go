package newmenu

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// phoneMenu opens the panel in a phone's window (390 × 844), a template
// saved.
func phoneMenu(t *testing.T) (*nui.App, *ui.Tester, string) {
	t.Helper()
	a, _ := nuitest.App(t, sample.New(false), "en", "/board", nui.Platform{OS: "ios", Phone: true, Sample: true, ShellVersion: "test"})
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: "claude"}}, {Member: client.Member{Program: "claude"}}}, nil)
	tt := nuitest.Window(t, a.PhoneView("/board"), 390, 844)
	a.OpenNew(nui.NewAt{})
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "New task", "Use a template", "What to do")
	nuitest.Gone(t, tt, "New project") // a phone makes none
	return a, tt, id
}

// A template's ⋯ renames and deletes it on a phone too; one chosen fills
// the task.
func TestPhoneTemplateMenu(t *testing.T) {
	a, tt, id := phoneMenu(t)
	nuitest.Click(t, tt, "Use a template", "Pair")
	nuitest.Want(t, tt, "What to do", "Claude Code · Claude Code")
	nuitest.Click(t, tt, "Use a template")
	b, ok := tt.AccessNamed("More: Pair")
	if !ok {
		t.Fatalf("no template ⋯ on a phone: %q", tt.Texts())
	}
	if b.UnclippedBounds.W < 44 || b.UnclippedBounds.H < 44 {
		t.Errorf("the ⋯ is %v: under a finger's 44", b.UnclippedBounds)
	}
	nuitest.Click(t, tt, "More: Pair", "Rename…")
	rename(t, tt, a, id)
	nuitest.Click(t, tt, "More: Trio", "Delete template")
	if findPreset(a, id) != nil {
		t.Fatal("not deleted")
	}
	nuitest.Gone(t, tt, "Trio")
}

// A phone with no project is not stuck either: the task's form has the ways
// to one.
func TestPhoneWithNoProject(t *testing.T) {
	a, _ := nuitest.App(t, bare{sample.New(false)}, "en", "/board", nui.Platform{OS: "ios", Phone: true, Sample: true, ShellVersion: "test"})
	tt := nuitest.Window(t, a.PhoneView("/board"), 390, 844)
	a.OpenNew(nui.NewAt{Prompt: "fix it"})
	nuitest.Settle(tt)
	nuitest.Click(t, tt, "Open a folder…", browser)
	nuitest.Gone(t, tt, browser, "Open a folder…")
	kept(t, tt, "fix it")
}

// On a phone, where nothing hovers, an option's ⓘ opens its meaning in a
// sheet.
func TestPhoneInfoOpensSheet(t *testing.T) {
	_, tt, _ := phoneMenu(t)
	nuitest.Click(t, tt, "More options")
	tip := "The branch its work starts from; empty: the project's current one."
	nuitest.Gone(t, tt, tip)
	nuitest.Click(t, tt, "About Branch (optional)")
	nuitest.Want(t, tt, tip)
}
