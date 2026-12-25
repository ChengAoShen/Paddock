package graph

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui/newmenu"
	"paddock/app/nui/nuitest"
)

// A card's menu saves its team as a template, which the Graph's "＋ New"
// then makes drafts of.
func TestGraphSaveTemplateAndNew(t *testing.T) {
	a, m, tt, g := newAdvisorApp(t)
	rightClickCard(t, tt, g, "a-retry")
	choose(t, tt, "Save as template…")
	field, ok := tt.AccessNamed("Template name")
	if !ok || field.Value == "" {
		t.Fatalf("no dialog: %+v %q", field, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyA) // all of the name proposed
	tt.Type("Retry crew")
	nuitest.Click(t, tt, "Save")
	var got *newmenu.Template
	for _, x := range newmenu.Templates(a) {
		if x.Name == "Retry crew" {
			x := x
			got = &x
		}
	}
	if got == nil || g.s.dialogs != 0 {
		t.Fatalf("not saved: %+v", newmenu.Templates(a))
	}
	t.Cleanup(func() { newmenu.DeleteTemplate(a, got.ID) })
	if len(got.Agents) != 1 || got.Agents[0].Program != "codex" || got.Advisor == nil || got.Advisor.Program != "claude" {
		t.Fatalf("template %+v", got)
	}

	// "＋ New" lists it under "From template"; chosen, it makes its drafts.
	tt.Key(0, ui.KeyN)
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "From template")
	nuitest.Click(t, tt, "Retry crew")
	w, _ := m.Workspace(t.Context())
	if len(w.Drafts) != 2 || w.Drafts[1].Parent != w.Drafts[0].ID || w.Drafts[1].Role != client.DraftAdvisor || w.Drafts[0].Program != "codex" {
		t.Fatalf("drafts %+v", w.Drafts)
	}
}
