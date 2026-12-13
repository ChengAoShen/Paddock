package plan

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/internal/workflow"
)

// engineHub is the Hub's rules engine behind its own HTTP routes, and the
// app's live client talking to it: what the editor saves goes the way it
// goes in the app.
func engineHub(t *testing.T) *client.Live {
	t.Helper()
	e, err := workflow.Open(workflow.Options{Home: t.TempDir(), NoResume: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	mux := http.NewServeMux()
	e.Routes(mux)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	l := client.NewLive(client.LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	t.Cleanup(func() { l.Close() })
	return l
}

// Each rule template of the empty page, as the editor makes it, is a rule
// the engine takes; read back, it opens in the editor as the same
// sentence.
func TestExamplesEngineAccepts(t *testing.T) {
	nui.SetLang("en")
	l := engineHub(t)
	ctx := context.Background()
	w := &client.Workspace{
		Projects: []client.Project{{ID: "p1", Name: "Paddock", Path: t.TempDir()}},
		Programs: []client.Program{{ID: "claude", Name: "Claude Code", Installed: true}},
		Agents: []client.Agent{
			{ID: "a-backend", Role: client.RoleWorker, Name: "Backend"},
			{ID: "a-review", Role: client.RoleWorker, Name: "Security review"},
		},
	}
	n := 0
	for _, x := range templateList(w, time.Now()) {
		if x.rule == nil {
			continue
		}
		n++
		e := newEditor(w, *x.rule)
		if e.event == "done" {
			e.r.When.Place, e.r.Where.Place = "a-backend", "a-review"
		}
		r, missing := e.rule()
		if missing.msg != "" {
			t.Errorf("%s: the editor says %q", x.label, missing.msg)
			continue
		}
		r.Disabled = true // saved, not started: no git or GitHub here
		got, err := l.SaveAutoRule(ctx, r)
		if err != nil {
			t.Errorf("%s: the engine refused it: %v", x.label, err)
			continue
		}
		if got.When.Kind != r.When.Kind || got.What.Do != r.What.Do || got.Where.Place != r.Where.Place {
			t.Errorf("%s: saved %+v, got back %+v", x.label, r, got)
		}
		if a, b := Sentence(w, r), Sentence(w, *got); a != b {
			t.Errorf("%s: %q read back as %q", x.label, a, b)
		}
	}
	if list, err := l.AutoRules(ctx); err != nil || len(list) != n {
		t.Fatalf("the engine has %d rules (%v)", len(list), err)
	}
}

// Rules saved by an older editor (each WHEN kind, the watches included,
// and one this editor does not know) open in the editor and save back
// with their WHEN unchanged.
func TestOldRulesSaveBackUnchanged(t *testing.T) {
	nui.SetLang("en")
	w := &client.Workspace{
		Projects: []client.Project{{ID: "p1", Name: "Paddock", Path: "/src/paddock"}},
		Programs: []client.Program{{ID: "claude", Name: "Claude Code", Installed: true}},
		Agents:   []client.Agent{{ID: "a-backend", Role: client.RoleWorker}, {ID: "a-review", Role: client.RoleWorker}},
	}
	task := client.AutoWhat{Do: client.DoTask, Text: "x"}
	where := client.AutoWhere{Dir: "/src/paddock", Shape: client.WorkflowSingle, Members: []client.Member{{Role: client.RoleLead, Program: "claude", Mode: "auto-edit"}}}
	for name, when := range map[string]client.AutoWhen{
		"schedule":     {Kind: client.WhenSchedule, Cron: "0 3 * * *", TZ: "Asia/Shanghai"},
		"weekly":       {Kind: client.WhenSchedule, Cron: "30 8 * * 2", TZ: "UTC"},
		"cron":         {Kind: client.WhenSchedule, Cron: "*/15 9-17 * * 1-5", TZ: "UTC"},
		"git":          {Kind: client.WhenGit, Branch: "main"},
		"pr_opened":    {Kind: client.WhenGitHub, Events: []string{"pr_opened"}},
		"ci_failed":    {Kind: client.WhenGitHub, Events: []string{"ci_failed"}, Branch: "main"},
		"files":        {Kind: client.WhenFiles, Patterns: []string{"go.mod", "src/**"}},
		"webhook":      {Kind: client.WhenWebhook, Token: "tok"},
		"watch_pr":     {Kind: client.WhenWatch, Source: "pr", Repo: "you/paddock", PR: 218},
		"watch_ci":     {Kind: client.WhenWatch, Source: "ci", Ref: "main"},
		"watch_deploy": {Kind: client.WhenWatch, Source: "deploy", Command: "curl -fsS x"},
		"idle_quota":   {Kind: client.WhenIdleQuota, Provider: "anthropic"},
		"unknown":      {Kind: "rain"},
	} {
		in := client.AutoRule{ID: "r-" + name, Name: name, When: when, Where: where, What: task}
		out, missing := newEditor(w, in).rule()
		if missing.msg != "" && name != "unknown" {
			t.Errorf("%s: the editor says %q", name, missing.msg)
		}
		if got, want := out.When, in.When; !sameWhen(got, want) {
			t.Errorf("%s: WHEN changed:\n was %+v\n now %+v", name, want, got)
		}
	}
}

func sameWhen(a, b client.AutoWhen) bool {
	if a.TZ == "" || b.TZ == "" {
		a.TZ, b.TZ = "", "" // a schedule without a zone gets the machine's
	}
	return a.Kind == b.Kind && a.Cron == b.Cron && a.TZ == b.TZ && a.Branch == b.Branch && a.Source == b.Source && a.Repo == b.Repo &&
		a.PR == b.PR && a.Ref == b.Ref && a.Command == b.Command && a.Token == b.Token && a.Provider == b.Provider &&
		slicesEq(a.Events, b.Events) && slicesEq(a.Patterns, b.Patterns)
}

func slicesEq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
