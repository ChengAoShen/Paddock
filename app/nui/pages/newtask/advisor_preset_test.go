package newtask

import (
	"context"
	"encoding/json"
	"testing"

	"paddock/app/client"
)

// A template keeps its advisor; one saved before advisors loads with none.
func TestPresetAdvisor(t *testing.T) {
	w, err := client.NewMock(false).Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	saved := presets
	t.Cleanup(func() { presets = saved })

	var old []preset
	if err := json.Unmarshal([]byte(`[{"ID":"1","Name":"Old","Shape":"lead-workers","Members":[{"role":"lead","program":"claude"},{"role":"worker","program":"codex"}]}]`), &old); err != nil {
		t.Fatal(err)
	}
	presets = old
	f := newForm()
	f.project = w.Projects[0].ID
	f.adv.on = true
	choose(w, &f, allWorkflows()[len(allWorkflows())-1])
	if f.adv.on || f.advisorSpec() != nil {
		t.Fatalf("an old template has an advisor: %+v", f.adv)
	}

	// Saved with an advisor on, it comes back with it.
	f.adv.on = true
	f.adv.spec = client.AdvisorSpec{Program: "codex", Model: "gpt-6.2-sol", ReviewPlan: true}
	f.rev = reviewWhen{set: true} // "Review the work when done" off (review.go)
	name := "With an advisor"
	f.saving = &name
	savePreset(&f)
	b, _ := json.Marshal(presets)
	var back []preset
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	presets = back
	g := newForm()
	choose(w, &g, allWorkflows()[len(allWorkflows())-1])
	s := g.advisorSpec()
	if s == nil || s.Program != "codex" || s.Model != "gpt-6.2-sol" || !s.ReviewPlan || s.ReviewDone || s.Cap != 5 || s.Rounds != 2 {
		t.Fatalf("the template's advisor came back as %+v", s)
	}
}
