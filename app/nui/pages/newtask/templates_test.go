package newtask

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

func templatesApp(t *testing.T) (*nui.App, *client.Workspace) {
	t.Helper()
	m := client.NewMock(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/new", Sync: true})
	t.Cleanup(a.Close)
	w, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	saved, of := presets, presetsOf
	t.Cleanup(func() { presets, presetsOf = saved, of })
	presets = nil
	return a, w
}

// A team saved (from the Graph) is listed, renamed and deleted, each
// change kept in the App's preferences; ids stay unique.
func TestTemplateStoreRoundTrip(t *testing.T) {
	a, w := templatesApp(t)
	agents := []TemplateAgent{
		{Member: client.Member{Program: "codex"}, Name: "Lead", Duty: "Runs it"},
		{Member: client.Member{Program: "claude"}, Name: "Docs"},
		{Member: client.Member{Program: "claude", Role: client.RoleReviewer}, Name: "Check"},
	}
	id := SaveTemplate(a, " Crew ", agents, &client.AdvisorSpec{Program: "claude"})
	id2 := SaveTemplate(a, "Solo", agents[:1], nil)
	if id == "" || id == id2 {
		t.Fatalf("ids %q %q", id, id2)
	}
	ts := Templates(a)
	if len(ts) != 2 || ts[0].Name != "Crew" || !ts[0].Team || len(ts[0].Agents) != 3 || ts[0].Advisor == nil {
		t.Fatalf("templates %+v", ts)
	}
	if ts[0].Agents[0].Role != client.RoleLead || ts[0].Agents[1].Role != client.RoleWorker || ts[0].Agents[2].Role != client.RoleReviewer || ts[0].Agents[1].Name != "Docs" {
		t.Fatalf("agents %+v", ts[0].Agents)
	}
	var kept []preset
	if !a.LoadPref(templatesPref, &kept) || len(kept) != 2 {
		t.Fatalf("not kept: %+v", kept)
	}

	if !RenameTemplate(a, id, "Crew 2") || RenameTemplate(a, id, "  ") || RenameTemplate(a, "nope", "x") {
		t.Fatal("rename")
	}
	DeleteTemplate(a, id2)
	ts = Templates(a)
	if len(ts) != 1 || ts[0].Name != "Crew 2" {
		t.Fatalf("after rename and delete %+v", ts)
	}
	kept = nil
	a.LoadPref(templatesPref, &kept)
	if len(kept) != 1 || kept[0].Name != "Crew 2" {
		t.Fatalf("not kept: %+v", kept)
	}

	// Its drafts: the first leads, a reviewer reads only, the advisor last.
	ds := TemplateDrafts(w, ts[0])
	if len(ds) != 4 || !ds[0].MayDelegate || ds[0].Name != "Lead" || ds[0].Duty != "Runs it" {
		t.Fatalf("drafts %+v", ds)
	}
	if ds[2].Role != client.DraftReviewer || !ds[2].ReadOnly || ds[3].Role != client.DraftAdvisor {
		t.Fatalf("drafts %+v", ds)
	}
	if TemplateDrafts(w, Template{Name: "pipe"}) != nil {
		t.Fatal("a pipeline made drafts")
	}
}
