package newmenu

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

func templatesApp(t *testing.T) (*nui.App, *client.Workspace) {
	t.Helper()
	m := sample.New(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	t.Cleanup(a.Close)
	w, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}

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

// The template area: the four ready-made templates, the saved ones, the
// shared ones and a way to paste one, in the general "＋ New" menu too
// (not only the Graph's).
func TestTemplateArea(t *testing.T) {
	a, w := templatesApp(t)
	SaveTemplate(a, "Mine", []TemplateAgent{{Member: client.Member{Program: "codex"}}, {Member: client.Member{Program: "claude"}}}, nil)
	s := &Menu{open: true}
	rows := s.rows(pageOf(a), w)
	keys := map[string]row{}
	for _, r := range rows {
		keys[r.key] = r
	}
	for _, b := range Builtins {
		if _, ok := keys["tpl:"+b.Key]; !ok {
			t.Errorf("no ready-made %q: %v", b.Key, rows)
		}
		if len(BuiltinDrafts(b.Key)) == 0 {
			t.Errorf("%q makes no drafts", b.Key)
		}
	}
	if len(Builtins) != 4 {
		t.Errorf("%d ready-made templates, want 4", len(Builtins))
	}
	if _, ok := keys["tplpaste"]; !ok {
		t.Error("no way to paste a shared template")
	}
	found := false
	for k := range keys {
		found = found || len(k) > 5 && k[:5] == "ctpl:"
	}
	if !found {
		t.Error("the saved template is not listed")
	}
}

// A template shared and pasted back: the same agents, names and duties,
// marked shared; never a machine or the bypass mode, whatever was saved.
func TestTemplateShareRoundTrip(t *testing.T) {
	a, _ := templatesApp(t)
	id := SaveTemplate(a, "Crew", []TemplateAgent{
		{Member: client.Member{Program: "codex", Mode: "bypass", Device: "laptop"}, Name: "Lead", Duty: "Runs it"},
		{Member: client.Member{Program: "claude", Mode: "edits", Role: client.RoleReviewer}, Name: "Check"},
	}, &client.AdvisorSpec{Program: "claude", Model: "opus"})
	saved, _ := TemplateByID(a, id)
	if saved.Agents[0].Mode != "" {
		t.Errorf("a saved template keeps bypass: %+v", saved.Agents[0])
	}
	code := ShareCode(saved)
	if _, err := ImportTemplate(a, "look: "+code+"\n"); err != nil {
		t.Fatal(err)
	}
	var got Template
	for _, x := range Templates(a) {
		if x.Shared {
			got = x
		}
	}
	if got.Name != "Crew" || len(got.Agents) != 2 || got.Agents[0].Name != "Lead" || got.Agents[0].Duty != "Runs it" ||
		got.Agents[1].Role != client.RoleReviewer || got.Advisor == nil || got.Advisor.Model != "opus" {
		t.Fatalf("pasted %+v", got)
	}
	if got.Agents[0].Device != "" || got.Agents[0].Mode != "" || got.Agents[1].Mode != "edits" {
		t.Errorf("pasted machine or mode %+v", got.Agents)
	}
	if _, err := ImportTemplate(a, "hello"); err == nil {
		t.Error("a paste with no template was taken")
	}
}
