package newmenu

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// phoneMenu opens New conversation's More options in a phone's window
// (390 × 844), a saved template chosen.
func phoneMenu(t *testing.T) (*nui.App, *ui.Tester, string) {
	t.Helper()
	nui.SetLang("en")
	b := nui.NewSourceBackend(sample.New(false), nui.Platform{OS: "ios", Phone: true, Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: "claude"}}, {Member: client.Member{Program: "claude"}}}, nil)
	tt := ui.NewTesterWith(a.PhoneView("/board"), 390, 844, ui.TesterOptions{})
	tt.Frame()
	a.OpenNew(nui.NewAt{})
	for range 3 {
		tt.Frame()
	}
	if err := tt.Click("New conversation"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.Click("More options"); err != nil {
		t.Fatal(err)
	}
	menuOf(a).x.tpl = id
	for range 3 {
		tt.Frame()
	}
	return a, tt, id
}

// A phone's list has no template rows, so the chosen template's ⋯ in
// More options renames and deletes it.
func TestPhoneTemplateMenu(t *testing.T) {
	a, tt, id := phoneMenu(t)
	b, ok := tt.Access("More: Pair")
	if !ok {
		t.Fatalf("no template ⋯ on a phone: %q", tt.Texts())
	}
	if b.Bounds.W < 44 || b.Bounds.H < 44 {
		t.Errorf("the ⋯ is %v: under a finger's 44", b.Bounds)
	}
	if err := tt.Click("More: Pair"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Rename…"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	menuOf(a).name = "Trio"
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if p := findPreset(a, id); p == nil || p.Name != "Trio" {
		t.Fatalf("not renamed: %+v", p)
	}
	if err := tt.Click("More: Trio"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Delete template"); err != nil {
		t.Fatalf("%v; menu %q", err, tt.Menu())
	}
	tt.Frame()
	if findPreset(a, id) != nil {
		t.Fatal("not deleted")
	}
	if menuOf(a).x.tpl != "" {
		t.Errorf("the deleted template is still chosen: %q", menuOf(a).x.tpl)
	}
}

// On a phone, where nothing hovers, an option's ⓘ opens its meaning in a
// sheet.
func TestPhoneInfoOpensSheet(t *testing.T) {
	_, tt, _ := phoneMenu(t)
	tip := "The branch its work starts from; empty: the project's current one."
	if tt.HasText(tip) {
		t.Fatal("the meaning shows before the ⓘ is tapped")
	}
	if err := tt.Click("About Branch (optional)"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	for range 2 {
		tt.Frame()
	}
	if !tt.HasText(tip) {
		t.Fatalf("no meaning after the tap: %q", tt.Texts())
	}
}
