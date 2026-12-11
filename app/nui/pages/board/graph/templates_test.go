package graph

import (
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui/pages/newtask"
)

// The toolbar has one New button, the Graph's; a card's menu saves its
// team as a template, which "＋ New" then makes drafts of.
func TestGraphSaveTemplateAndNew(t *testing.T) {
	a, m, tt, s0 := newAdvisorApp(t)
	if !tt.HasText("New") || tt.HasText("New team") {
		t.Fatalf("toolbar %q", tt.Texts())
	}

	rightClickCard(t, tt, s0, "a-retry")
	if err := tt.ChooseMenuItem("Save as template…"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	frames(tt, 3, 16*time.Millisecond)
	if !s0.ts.open || s0.ts.root != "a-retry" || !tt.HasText("Template name") {
		t.Fatalf("no dialog: %+v %q", s0.ts, tt.Texts())
	}
	s0.ts.name = "Retry crew"
	frames(tt, 2, 16*time.Millisecond)
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 3, 16*time.Millisecond)
	var got *newtask.Template
	for _, x := range newtask.Templates(a) {
		if x.Name == "Retry crew" {
			x := x
			got = &x
		}
	}
	if got == nil || s0.ts.open {
		t.Fatalf("not saved: %+v", newtask.Templates(a))
	}
	t.Cleanup(func() { newtask.DeleteTemplate(a, got.ID) })
	if len(got.Agents) != 1 || got.Agents[0].Program != "codex" || got.Advisor == nil || got.Advisor.Program != "claude" {
		t.Fatalf("template %+v", got)
	}

	// "＋ New" lists it under "From template"; chosen, it makes its drafts.
	pageStateOf(a).newAsk.on = true
	frames(tt, 3, 16*time.Millisecond)
	if !s0.nm.open || !tt.HasText("From template") {
		t.Fatalf("no menu: %q", tt.Texts())
	}
	if err := tt.Click("Retry crew"); err != nil {
		t.Fatalf("%v: %q", err, tt.Texts())
	}
	frames(tt, 6, 16*time.Millisecond)
	w, _ := m.Workspace(t.Context())
	if len(w.Drafts) != 2 || w.Drafts[1].Parent != w.Drafts[0].ID || w.Drafts[1].Role != client.DraftAdvisor || w.Drafts[0].Program != "codex" {
		t.Fatalf("drafts %+v", w.Drafts)
	}
}
