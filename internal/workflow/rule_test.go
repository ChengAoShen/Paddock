package workflow

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/team"
)

// Schedules, triggers and watch runs saved by an older Paddock (their
// JSON as it was) become rules when the engine opens, once: opening again
// changes nothing. A loop still going ends; old runs stay readable.
func TestMigrateOldSchedulesTriggersAndWatches(t *testing.T) {
	home := t.TempDir()
	dir := t.TempDir()
	d, err := openDB(filepath.Join(home, "workflows.db"))
	if err != nil {
		t.Fatal(err)
	}
	// the tables a Paddock before 0.0.22 made
	if _, err := d.Exec(`CREATE TABLE schedules (id TEXT PRIMARY KEY, data TEXT NOT NULL, created TEXT NOT NULL, updated TEXT NOT NULL);
CREATE TABLE triggers (id TEXT PRIMARY KEY, data TEXT NOT NULL, created TEXT NOT NULL, updated TEXT NOT NULL);`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	put := func(table, id, data string) {
		if _, err := d.Exec(`INSERT INTO `+table+`(id, data, created, updated) VALUES(?,?,?,?)`, id, data, ts(now), ts(now)); err != nil {
			t.Fatal(err)
		}
	}
	// A schedule of a lead + workers team, paused; one that started a loop.
	put("schedules", "sch_team", `{"id":"sch_team","name":"nightly deps","workflow":"lead_workers","dir":"`+dir+`","goal":"update deps","cron":"0 3 * * *","tz":"UTC","missed":"once","paused":true,"runs":4,"last_run_id":"run_old1","created":"2026-11-01T00:00:00Z"}`)
	put("schedules", "sch_loop", `{"id":"sch_loop","name":"make it green","definition":{"kind":"loop","lead":{"agent":"codex"},"loop":{"stop":{"kind":"tests"}}},"dir":"`+dir+`","goal":"make the tests pass","cron":"@daily","created":"2026-11-02T00:00:00Z"}`)
	// Triggers: files (with dirs and patterns), webhook (its token stays),
	// github, and one that started a watch (cannot be a rule's WHAT).
	put("triggers", "trg_files", `{"id":"trg_files","name":"on src","kind":"files","workflow":"single","dir":"`+dir+`","goal":"lint it","watch":["src"],"patterns":["**/*.go"],"debounce":"3s","fired":2,"state":{"x":1},"created":"2026-11-03T00:00:00Z"}`)
	put("triggers", "trg_hook", `{"id":"trg_hook","name":"deploy hook","kind":"webhook","dir":"`+dir+`","goal":"check the deploy","token":"tok123","created":"2026-11-04T00:00:00Z"}`)
	put("triggers", "trg_gh", `{"id":"trg_gh","kind":"github","repo":"o/r","events":["pr_opened"],"interval":"10m","dir":"`+dir+`","goal":"review {{event.url}}","paused":true,"created":"2026-11-05T00:00:00Z"}`)
	put("triggers", "trg_watch", `{"id":"trg_watch","kind":"git","definition":{"kind":"watch","watch":{"source":"pr","pr":3}},"dir":"`+dir+`","goal":"x","created":"2026-11-06T00:00:00Z"}`)
	// Runs: an old schedule run (done), a watch still going, a loop paused
	// on its limit with an approval item.
	runRow := func(r Run) {
		r.Started, r.Updated = now, now
		if err := d.putRun(&r); err != nil {
			t.Fatal(err)
		}
	}
	runRow(Run{ID: "run_old1", Kind: KindLead, Name: "nightly deps", Schedule: "sch_team", Status: RunDone, Steps: []Step{{N: 1, Kind: "lead", Session: "s-old", Status: StepDone}}})
	runRow(Run{ID: "run_w1", Kind: KindWatch, Name: "PR 7", Dir: dir, Goal: "get PR 7 merged", Status: RunRunning, Root: "s-watcher",
		Def:   Definition{Kind: KindWatch, Lead: team.MemberSpec{Agent: "claude"}, Watch: &Watch{Source: WatchPR, Repo: "o/r", PR: 7, Helper: team.MemberSpec{Agent: "codex"}, HelperPrompt: "Fix: {{event_summary}}"}},
		State: json.RawMessage(`{"repo":"o/r","handled":{"ci:abc:test":true}}`)})
	runRow(Run{ID: "run_l1", Kind: KindLoop, Name: "loop", Status: RunWaiting, Approval: "wfa_1", Steps: []Step{{N: 1, Kind: "iteration", Session: "s-it1", Status: StepDone, Verdict: "not_met"}}})
	if err := d.putApproval(Pending{ID: "wfa_1", Run: "run_l1", Type: "workflow_limit", Created: now}); err != nil {
		t.Fatal(err)
	}
	d.Close()

	rt := newFakeRT()
	open := func() *Engine {
		e, err := Open(Options{Home: home, Runtime: rt, GitHub: noGitHub{}, NoResume: true})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	e := open()
	rules, err := e.Rules()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]AutoRule{}
	for _, r := range rules {
		byID[r.ID] = r
	}
	if len(rules) != 7 {
		t.Fatalf("%d rules: %+v", len(rules), rules)
	}
	if r := byID["sch_team"]; r.When.Kind != WhenSchedule || r.When.Cron != "0 3 * * *" || r.When.Missed != MissedOnce || !r.Disabled ||
		r.Where.Workflow != KindLead || r.Where.Dir != dir || r.What.Do != DoTask || r.What.Text != "update deps" || r.Runs != 4 || r.Name != "nightly deps" {
		t.Fatalf("schedule rule %+v", r)
	}
	if r := byID["sch_loop"]; r.What.Do != DoGoal || r.What.Text != "make the tests pass" || r.Where.Definition == nil || r.Where.Definition.Lead.Agent != "codex" || r.Disabled {
		t.Fatalf("loop schedule rule %+v", r)
	}
	if r := byID["trg_files"]; r.When.Kind != WhenFiles || len(r.When.Dirs) != 1 || r.When.Dirs[0] != "src" || r.When.Patterns[0] != "**/*.go" ||
		r.When.Debounce.D() != 3*time.Second || r.Runs != 2 || string(r.State) != `{"x":1}` {
		t.Fatalf("files rule %+v", r)
	}
	if r := byID["trg_hook"]; r.When.Kind != WhenWebhook || r.When.Token != "tok123" {
		t.Fatalf("webhook rule %+v", r)
	}
	if r := byID["trg_gh"]; r.When.Kind != WhenGitHub || r.When.Repo != "o/r" || r.When.Interval.D() != 10*time.Minute || !r.Disabled {
		t.Fatalf("github rule %+v", r)
	}
	if r := byID["trg_watch"]; !r.Disabled || !strings.Contains(r.LastError, "cannot start") {
		t.Fatalf("a trigger of a watch %+v", r)
	}
	w := byID["rul_w1"]
	if w.When.Kind != WhenWatch || w.When.Source != WatchPR || w.When.PR != 7 || w.When.Repo != "o/r" || w.Where.Definition.Lead.Agent != "codex" ||
		!strings.HasPrefix(w.What.Text, "Fix: {{event.summary}}") || !strings.Contains(string(w.State), "ci:abc:test") {
		t.Fatalf("watch rule %+v", w)
	}
	// The watch and the loop ended; the loop's approval item went; the
	// old run is the schedule rule's.
	if r := runStatus(t, e, "run_w1"); r.Status != RunStopped || !strings.Contains(r.Reason, "rul_w1") || !rt.isStopped("s-watcher") {
		t.Fatalf("watch run %+v", r)
	}
	if r := runStatus(t, e, "run_l1"); r.Status != RunStopped || len(r.Steps) != 1 || r.Steps[0].Verdict != "not_met" || len(e.Approvals()) != 0 {
		t.Fatalf("loop run %+v, approvals %+v", r, e.Approvals())
	}
	if runs, _ := e.RuleRuns("sch_team", 0); len(runs) != 1 || runs[0].ID != "run_old1" || runs[0].Rule != "sch_team" {
		t.Fatalf("schedule rule's runs %+v", runs)
	}
	// The webhook URL of the old trigger still works.
	srv := httptest.NewServer(routes(e))
	req, _ := http.NewRequest("POST", srv.URL+"/v1/hooks/trg_hook?token=tok123", strings.NewReader(`{"service":"api"}`))
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("old webhook: %v %v", err, res.StatusCode)
	}
	res.Body.Close()
	srv.Close()
	http.DefaultClient.CloseIdleConnections()
	before, _ := e.Rules()
	if e.db.oldTables() {
		t.Fatal("the old tables are still there")
	}
	e.Close()

	// Again: nothing new.
	e = open()
	defer e.Close()
	after, _ := e.Rules()
	if len(after) != len(before) {
		t.Fatalf("%d rules after opening again, %d before", len(after), len(before))
	}
	for i := range after {
		if after[i].ID != before[i].ID || after[i].Runs != before[i].Runs {
			t.Fatalf("rule %s changed: %+v → %+v", before[i].ID, before[i], after[i])
		}
	}
}

// WHEN a place finishes → hand its result to another place: the other
// place gets the result and the note, in its own conversation; the
// first place's turn ending again fires again.
func TestDoneRuleHandsOff(t *testing.T) {
	check := goroutineBaseline(t)
	defer check()
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	a, _ := rt.NewTree(context.Background(), TreeSpec{Lead: team.MemberSpec{Agent: "claude"}})
	b, _ := rt.NewTree(context.Background(), TreeSpec{Lead: team.MemberSpec{Agent: "codex"}})
	r, err := e.SaveRule(AutoRule{When: When{Kind: WhenDone, Place: a.Session}, Where: Where{Place: b.Session}, What: What{Do: DoHandoff, Text: "Review it."}})
	if err != nil {
		t.Fatal(err)
	}
	rt.finish(t, a.Session, Finish{Session: a.Session, Name: "Writer", Report: "wrote the parser"})
	var runs []*Run
	waitUntil(t, "B's run", 2*time.Second, func() bool {
		runs, _ = e.RuleRuns(r.ID, 0)
		return len(runs) == 1 && runs[0].Status == RunDone
	})
	p := rt.promptsOf(b.Session)
	if len(p) != 1 || !strings.HasPrefix(p[0], "[Paddock brief] From the rule ") || !strings.HasSuffix(p[0], ":\n\nWriter finished its work. Its result:\nwrote the parser\n\nReview it.") {
		t.Fatalf("B was told %q", p)
	}
	if runs[0].Steps[0].Session != b.Session || runs[0].Team != b.Team || rt.isStopped(b.Session) {
		t.Fatalf("run %+v (B stopped: %v)", runs[0], rt.isStopped(b.Session))
	}
	rt.finish(t, a.Session, Finish{Session: a.Session, Text: "second"})
	waitUntil(t, "a second run", 2*time.Second, func() bool {
		runs, _ = e.RuleRuns(r.ID, 0)
		return len(runs) == 2
	})
	// The rule cannot send a place's work back to itself.
	if _, err := e.SaveRule(AutoRule{When: When{Kind: WhenDone, Place: a.Session}, Where: Where{Place: a.Session}, What: What{Do: DoHandoff}}); err == nil {
		t.Fatal("a place handing to itself was saved")
	}
	e.Close()
}

// Two rules handing work to each other (A done → B, B done → A) stop: the
// work goes A → B → A → B and the next firing is refused, saying so.
// A turn that only took in a Paddock note fires nothing; one in which
// the agent reported does.
func TestDoneRulesDoNotLoop(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	a, _ := rt.NewTree(context.Background(), TreeSpec{Lead: team.MemberSpec{Agent: "claude"}})
	b, _ := rt.NewTree(context.Background(), TreeSpec{Lead: team.MemberSpec{Agent: "codex"}})
	ab, err := e.SaveRule(AutoRule{When: When{Kind: WhenDone, Place: a.Session}, Where: Where{Place: b.Session}, What: What{Do: DoHandoff}})
	if err != nil {
		t.Fatal(err)
	}
	ba, err := e.SaveRule(AutoRule{When: When{Kind: WhenDone, Place: b.Session}, Where: Where{Place: a.Session}, What: What{Do: DoHandoff}})
	if err != nil {
		t.Fatal(err)
	}
	runs := func(id string) int {
		rs, _ := e.RuleRuns(id, 0)
		n := 0
		for _, r := range rs {
			if r.Status == RunDone {
				n++
			}
		}
		return n
	}
	// A team message taken in is not work.
	rt.finish(t, a.Session, Finish{Session: a.Session, Prompt: "[Paddock team] You have a new message."})
	time.Sleep(100 * time.Millisecond)
	if p := rt.promptsOf(b.Session); len(p) != 0 {
		t.Fatalf("a team message handed on: %q", p)
	}
	// The person's message is.
	rt.finish(t, a.Session, Finish{Session: a.Session, Prompt: "Fix the login.", Text: "fixed"})
	waitUntil(t, "A → B", 2*time.Second, func() bool { return runs(ab.ID) == 1 })
	last := func(s string) string { p := rt.promptsOf(s); return p[len(p)-1] }
	rt.finish(t, b.Session, Finish{Session: b.Session, Prompt: last(b.Session)})
	waitUntil(t, "B → A", 2*time.Second, func() bool { return runs(ba.ID) == 1 })
	rt.finish(t, a.Session, Finish{Session: a.Session, Prompt: last(a.Session)})
	waitUntil(t, "A → B again", 2*time.Second, func() bool { return runs(ab.ID) == 2 })
	if rs, _ := e.RuleRuns(ab.ID, 1); len(rs[0].Chain) != 3 || rs[0].Chain[0] != ab.ID || rs[0].Chain[1] != ba.ID {
		t.Fatalf("chain %q", rs[0].Chain)
	}
	rt.finish(t, b.Session, Finish{Session: b.Session, Prompt: last(b.Session)})
	waitUntil(t, "the loop stopped", 2*time.Second, func() bool {
		x, _ := e.RuleByID(ba.ID)
		return x.LastError == ErrLoop.Error()
	})
	if runs(ba.ID) != 1 {
		t.Fatalf("B → A ran %d times", runs(ba.ID))
	}
	// A Paddock note in whose turn the agent reported is work again, and
	// starts a new chain.
	rt.finish(t, b.Session, Finish{Session: b.Session, Prompt: "[Paddock review] Findings of …", Reported: true})
	waitUntil(t, "B → A after a report", 2*time.Second, func() bool { return runs(ba.ID) == 2 })
}

// WHAT goal: a new agent gets the goal set (no first prompt), or a place
// does; the run follows the goal to its end.
func TestGoalRule(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	x, err := e.SaveRule(AutoRule{When: When{Kind: WhenWebhook}, Where: Where{Dir: t.TempDir(), Definition: &Definition{Lead: team.MemberSpec{Agent: "codex"}}},
		What: What{Do: DoGoal, Text: "Keep the build green."}})
	if err != nil {
		t.Fatal(err)
	}
	r, err := e.RunRule(x.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunDone, 2*time.Second)
	s := r.Steps[0].Session
	if r.Kind != KindGoal || rt.goalOf(s) != "Keep the build green." || len(rt.promptsOf(s)) != 0 || r.Def.Lead.Agent != "codex" || r.Reason != "goal met" {
		t.Fatalf("run %+v, goal %q, prompts %q", r, rt.goalOf(s), rt.promptsOf(s))
	}
	if rt.isStopped(s) || !r.Badges.Has(BadgeLoop) || !r.Badges.Has(BadgeTrigger) {
		t.Fatalf("goal agent stopped %v, badges %q", rt.isStopped(s), r.Badges)
	}
	// On a place.
	p, _ := rt.NewTree(context.Background(), TreeSpec{Lead: team.MemberSpec{Agent: "claude"}})
	y, err := e.SaveRule(AutoRule{When: When{Kind: WhenSchedule, Cron: "@daily"}, Where: Where{Place: p.Session}, What: What{Do: DoGoal, Text: "Triage the issues."}})
	if err != nil {
		t.Fatal(err)
	}
	r, err = e.RunRule(y.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	r = waitStatus(t, e, r.ID, RunDone, 2*time.Second)
	if r.Steps[0].Session != p.Session || rt.goalOf(p.Session) != "Triage the issues." {
		t.Fatalf("run %+v", r)
	}
}

// WHAT review asks the team layer for one review of the place's changes,
// with the rule's WHAT and WHO; the event (a PR opened) goes to the
// reviewer as a note. A place that is gone is the rule's last error.
func TestReviewRule(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	p, _ := rt.NewTree(context.Background(), TreeSpec{Lead: team.MemberSpec{Agent: "claude"}})
	// Unset: the uncommitted changes, by the place itself.
	x, err := e.SaveRule(AutoRule{When: When{Kind: WhenWebhook}, Where: Where{Place: p.Session}, What: What{Do: DoReview}})
	if err != nil {
		t.Fatal(err)
	}
	if run, err := e.RunRule(x.ID, nil); err != nil || run != nil {
		t.Fatalf("review: %v %v", run, err)
	}
	if rs := rt.reviewsAsked(); len(rs) != 1 || rs[0].Session != p.Session || !rs[0].Req.By.Self || rs[0].Req.Note != "" {
		t.Fatalf("reviews %+v", rs)
	}
	x, _ = e.RuleByID(x.ID)
	if x.LastError != "" || x.Runs != 1 || x.LastRun == nil {
		t.Fatalf("rule %+v", x)
	}
	// A PR opened → reviewed against main by another agent, with the event.
	y, err := e.SaveRule(AutoRule{When: When{Kind: WhenGitHub, Repo: "o/r", Events: []string{GHPROpened}}, Where: Where{Place: p.Session},
		What: What{Do: DoReview, Text: "Mind the API.", Review: &team.ReviewRequest{What: team.ReviewBranch, Base: "main", By: team.ReviewBy{Agent: "codex", Model: "gpt-5"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.RunRule(y.ID, map[string]any{"kind": WhenGitHub, "summary": "PR #7 opened: Faster login"}); err != nil {
		t.Fatal(err)
	}
	rs := rt.reviewsAsked()
	got := rs[len(rs)-1].Req
	if got.What != team.ReviewBranch || got.Base != "main" || got.By.Agent != "codex" || got.By.Model != "gpt-5" ||
		got.Note != "Mind the API.\n\nWhat started this review (a github rule): PR #7 opened: Faster login" {
		t.Fatalf("review %+v", got)
	}
	// The JSON the app sends: by is "self", a session id or {agent, model}.
	var z AutoRule
	if err := json.Unmarshal([]byte(`{"what":{"do":"review","review":{"what":"commit","commit":"abc","by":"s9"}}}`), &z); err != nil || z.What.Review.By.Session != "s9" {
		t.Fatalf("json %+v %v", z.What.Review, err)
	}
	// Reviewed by another agent when it is done: the place's own finished
	// work may start that; reviewing itself may not (it would start again).
	if _, err := e.SaveRule(AutoRule{When: When{Kind: WhenDone, Place: p.Session}, Where: Where{Place: p.Session},
		What: What{Do: DoReview, Review: &team.ReviewRequest{By: team.ReviewBy{Session: "s9"}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.SaveRule(AutoRule{When: When{Kind: WhenDone, Place: p.Session}, Where: Where{Place: p.Session}, What: What{Do: DoReview}}); err == nil {
		t.Fatal("a self review on its own done was taken")
	}
	// The place is gone.
	q, _ := e.SaveRule(AutoRule{When: When{Kind: WhenWebhook}, Where: Where{Place: "nobody"}, What: What{Do: DoReview}})
	if _, err := e.RunRule(q.ID, nil); err == nil {
		t.Fatal("a review of nobody")
	}
	q, _ = e.RuleByID(q.ID)
	if q.LastError != "目标 Agent 已不存在" { // a gone target: never a new agent instead
		t.Fatalf("last error %q", q.LastError)
	}
}

// The rules API: create, read, edit, turn off and on, run now, runs,
// delete; bad rules are refused.
func TestRulesAPI(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	srv := httptest.NewServer(routes(e))
	defer srv.Close()
	call := func(method, path string, body any, out any) int {
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest(method, srv.URL+path, bytes.NewReader(b))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if out != nil {
			json.NewDecoder(res.Body).Decode(out)
		}
		return res.StatusCode
	}
	dir := t.TempDir()
	var r AutoRule
	if code := call("POST", "/v1/workflows/rules", AutoRule{When: When{Kind: WhenSchedule, Cron: "0 9 * * 1-5"}, Where: Where{Dir: dir}, What: What{Text: "standup notes"}}, &r); code != 200 || r.ID == "" || r.NextRun == nil {
		t.Fatalf("create: %d %+v", code, r)
	}
	if r.Name != "standup notes (0 9 * * 1-5)" || r.Where.Workflow != KindSingle || r.What.Do != DoTask {
		t.Fatalf("defaults %+v", r)
	}
	for _, bad := range []AutoRule{
		{When: When{Kind: WhenSchedule, Cron: "bad"}, Where: Where{Dir: dir}, What: What{Text: "x"}},
		{When: When{Kind: "rain"}, Where: Where{Dir: dir}, What: What{Text: "x"}},
		{When: When{Kind: WhenGit}, What: What{Text: "x"}},
		{When: When{Kind: WhenGit}, Where: Where{Dir: dir}},
		{When: When{Kind: WhenGit}, Where: Where{Dir: dir}, What: What{Do: DoHandoff}},
		{When: When{Kind: WhenWatch, Source: WatchPR}, Where: Where{Dir: dir}, What: What{Text: "x"}},
	} {
		if code := call("POST", "/v1/workflows/rules", bad, nil); code != 400 {
			t.Fatalf("bad rule %+v: %d", bad, code)
		}
	}
	r.What.Text = "standup notes, short"
	var got AutoRule
	if code := call("PUT", "/v1/workflows/rules/"+r.ID, r, &got); code != 200 || got.What.Text != "standup notes, short" || got.Created != r.Created {
		t.Fatalf("edit: %d %+v", code, got)
	}
	if code := call("POST", "/v1/workflows/rules/"+r.ID+"/disable", nil, &got); code != 200 || !got.Disabled {
		t.Fatalf("disable: %d %+v", code, got)
	}
	got = AutoRule{}
	if code := call("POST", "/v1/workflows/rules/"+r.ID+"/enable", nil, &got); code != 200 || got.Disabled {
		t.Fatalf("enable: %d %+v", code, got)
	}
	var run Run
	if code := call("POST", "/v1/workflows/rules/"+r.ID+"/run", nil, &run); code != 200 || run.Rule != r.ID {
		t.Fatalf("run now: %d %+v", code, run)
	}
	waitStatus(t, e, run.ID, RunDone, 2*time.Second)
	var runs []Run
	if call("GET", "/v1/workflows/rules/"+r.ID+"/runs", nil, &runs); len(runs) != 1 || runs[0].Vars["manual"] != "true" {
		t.Fatalf("runs %+v", runs)
	}
	var list []AutoRule
	if call("GET", "/v1/workflows/rules", nil, &list); len(list) != 1 || list[0].Runs != 1 || list[0].LastRunID != run.ID {
		t.Fatalf("list %+v", list)
	}
	var b Board
	if call("GET", "/v1/workflows/board", nil, &b); len(b.Rules) != 1 || b.NextRun == nil {
		t.Fatalf("board %+v", b)
	}
	if code := call("DELETE", "/v1/workflows/rules/"+r.ID, nil, nil); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if code := call("GET", "/v1/workflows/rules/"+r.ID, nil, nil); code != 404 {
		t.Fatalf("deleted: %d", code)
	}
	// A watch is a rule's WHEN, not a workflow to start.
	if code := call("POST", "/v1/workflows/start", StartRequest{Dir: dir, Goal: "x", Definition: &Definition{Kind: KindWatch}}, nil); code != 400 {
		t.Fatalf("starting a watch: %d", code)
	}
	// A loop starts a goal: the same for whoever still asks for one.
	if code := call("POST", "/v1/workflows/start", StartRequest{Workflow: KindLoop, Dir: dir, Goal: "make it pass"}, &run); code != 200 || run.Kind != KindGoal {
		t.Fatalf("starting a loop: %d %+v", code, run)
	}
	http.DefaultClient.CloseIdleConnections()
}
