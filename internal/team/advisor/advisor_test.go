package advisor

import (
	"context"
	"paddock/internal/team"

	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/store"
)

// advisedTeam starts an executor_advisor team with an idle executor (no
// task sent: the tests call its tools themselves) and the fake2 program
// as its advisor, and waits for both.
func (e *env) advisedTeam(t *testing.T, spec team.AdvisorSpec) team.TeamStatus {
	t.Helper()
	if spec.Agent == "" {
		spec.Agent = "fake2"
	}
	var ts team.TeamStatus
	e.post(t, "/v1/teams", team.CreateTeamRequest{Title: "Add", Dir: gitRepo(t), Template: team.TemplateAdvised, Lead: team.MemberSpec{Agent: "fake"}, Advisor: &spec}, &ts)
	if ts.Advisor == nil || ts.Advisor.Session == "" {
		t.Fatalf("no advisor: %+v", ts)
	}
	for _, id := range []string{ts.Lead, ts.Advisor.Session} {
		waitFor(t, "session ready", 30*time.Second, func() bool {
			m, err := e.m.Session(id)
			if m.Status == agentd.StatusError || m.Status == agentd.StatusStopped || m.Status == agentd.StatusExited {
				t.Fatalf("%s did not start: %s %s", id, m.Status, m.Error)
			}
			return err == nil && m.Status == agentd.StatusIdle
		})
	}
	// The status as it is now both are ready, not as the create call saw it
	// (a slow machine answered while a member was still starting).
	waitFor(t, "team idle", 30*time.Second, func() bool {
		now, err := e.h.TeamStatus(ts.ID)
		if err == nil && now.State == "idle" && now.Advisor != nil {
			ts = now
			return true
		}
		return false
	})
	return ts
}

func (e *env) lead(t *testing.T, ts team.TeamStatus) store.Session {
	t.Helper()
	x, err := e.h.Store().Session(ts.Lead)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

// The advisor is a read-only session of the team beside its lead: in the
// lead's folder, never a teammate (not listed, not a message or delegate
// target), shown with the team and in its tree, with the defaults set.
func TestAdvisorSession(t *testing.T) {
	e := newEnv(t)
	ts := e.advisedTeam(t, team.AdvisorSpec{})
	a := ts.Advisor
	if !a.ReviewDone || a.ReviewPlan || a.Cap != team.DefaultConsultCap || a.Rounds != team.DefaultReviewRounds || a.Agent != "fake2" {
		t.Fatalf("defaults %+v", a)
	}
	meta, _ := e.m.Session(a.Session)
	lead, _ := e.m.Session(ts.Lead)
	if meta.Role != agentd.RoleAdvisor || meta.Dir != lead.Dir || meta.Worktree != "" || meta.PermissionMode != agentd.ModePlan || meta.AutoApprove {
		t.Fatalf("advisor meta %+v (lead dir %s)", meta, lead.Dir)
	}
	row, _ := e.h.Store().Session(a.Session)
	if row.Kind != store.KindAdvisor || row.Team != ts.ID || row.Parent != ts.Lead || row.Name != team.AdvisorName {
		t.Fatalf("advisor row %+v", row)
	}
	if len(e.h.MCPServers(meta)) != 0 {
		t.Fatal("the advisor has tools")
	}
	found := false
	for _, m := range ts.Members {
		if m.ID == a.Session {
			found = m.Role == "advisor"
		}
	}
	if !found || ts.State != "idle" {
		t.Fatalf("members %+v state %s", ts.Members, ts.State)
	}
	var tree []*team.Node
	e.get(t, "/v1/teams/"+ts.ID+"/tree", &tree)
	if len(tree) != 1 || len(tree[0].Children) != 1 || tree[0].Children[0].Kind != store.KindAdvisor {
		t.Fatalf("tree %+v", tree)
	}
	me := e.lead(t, ts)
	if res := e.call(t, me.ID, "list_teammates", map[string]any{}); strings.Contains(res.Joined(), a.Session) {
		t.Fatalf("listed as a teammate: %s", res.Joined())
	}
	for _, to := range []string{team.AdvisorName, a.Session} {
		if res := e.call(t, me.ID, "send_message", map[string]any{"to": to, "text": "hi"}); !res.IsError {
			t.Fatalf("message to the advisor: %s", res.Joined())
		}
		if res := e.call(t, me.ID, "delegate", map[string]any{"to": to, "task": "do it"}); !res.IsError {
			t.Fatalf("delegated to the advisor: %s", res.Joined())
		}
	}
	// It has no bus of its own.
	if _, err := e.h.Call(context.Background(), a.Session, "report", args(map[string]string{"status": "done", "summary": "x"})); err == nil {
		t.Fatal("the advisor reported")
	}
	// The executor is told of it with the person's first message.
	if err := e.m.Prompt(context.Background(), ts.Lead, agentd.PromptRequest{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 1)
	hist, _ := e.h.Store().History(ts.Lead)
	if len(hist) == 0 || !strings.Contains(hist[0].Content[0].Text, "consult(question") {
		t.Fatalf("executor not told: %+v", hist)
	}
}

// A consultation through the executor's own `paddock` server: the advisor
// gets the task, who asks and the question last; runs one turn; its answer
// is the tool's result, under its model's name. Its requests ask no one:
// a read inside goes ahead, an edit is refused.
func TestConsultRoundTrip(t *testing.T) {
	e := newEnv(t)
	repo := gitRepo(t)
	inner := acptest.Script(
		acptest.Step{Perm: &acptest.Perm{Title: "Read add.go", Kind: "read", Tool: "Read", Input: args(map[string]string{"file_path": "add.go"})}},
		acptest.Step{Perm: &acptest.Perm{Title: "Edit add.go", Kind: "edit", Tool: "Edit", Input: args(map[string]string{"file_path": "add.go", "new_string": "x"})}},
		acptest.Step{Say: "Use a table test. Do not proceed without one."},
	)
	task := acptest.Script(
		acptest.Step{Write: "add.go", Content: "package add\n"},
		acptest.Step{Tool: "consult", Args: args(map[string]string{"question": inner, "context": "my plan: one test"})},
	)
	var ts team.TeamStatus
	e.post(t, "/v1/teams", team.CreateTeamRequest{Title: "Add", Description: task, Dir: repo, Template: team.TemplateAdvised,
		Lead: team.MemberSpec{Agent: "fake"}, Advisor: &team.AdvisorSpec{Agent: "fake2"}}, &ts)
	e.idle(t, ts.Lead, 1)
	e.idle(t, ts.Advisor.Session, 1)
	// The executor's turn has the answer as the tool result.
	var out strings.Builder
	for _, ev := range e.h.ReadLog(ts.Lead) {
		if ev.Kind == agentd.EventUpdate {
			out.Write(ev.Data)
		}
	}
	s := out.String()
	if !strings.Contains(s, "Advisor (") || !strings.Contains(s, "Use a table test") || !strings.Contains(s, "perm: yes") || !strings.Contains(s, "perm: no") {
		t.Fatalf("consult result: %s", s)
	}
	// The advisor's message: who asks, the task, the work, the question.
	hist, _ := e.h.Store().History(ts.Advisor.Session)
	if len(hist) == 0 {
		t.Fatal("no consultation")
	}
	q := hist[0].Text()
	for _, want := range []string{"[Paddock review] c-", `"lead"`, "## The task", "add.go", "## Context it gives\n\nmy plan: one test", "## Question\n\n" + inner} {
		if !strings.Contains(q, want) {
			t.Errorf("consultation lacks %q:\n%s", want, q)
		}
	}
	// It changed nothing: its edit was refused by Paddock, no one asked.
	for _, ev := range e.h.ReadLog(ts.Advisor.Session) {
		if ev.Kind == agentd.EventResolved && strings.Contains(string(ev.Data), "Edit") && !strings.Contains(string(ev.Data), `"by":"advisor"`) {
			t.Fatalf("resolved by someone else: %s", ev.Data)
		}
	}
	if len(e.m.Approvals()) != 0 {
		t.Fatal("the advisor asked the person")
	}
	// Its folder's files are its lead's: no checkpoints, no "changes" of
	// its own.
	if cps, _ := e.m.Checkpoints(ts.Advisor.Session); len(cps) != 0 {
		t.Fatalf("advisor checkpoints %+v", cps)
	}
	if ds, _ := e.h.Store().Deliverables(ts.ID, ts.Advisor.Session); len(ds) != 0 {
		t.Fatalf("advisor deliverables %+v", ds)
	}
	if strings.Contains(q, "You are \"lead\"") {
		t.Fatal("the team brief is in the consultation")
	}
	// "Do not proceed" shows as a notice in the executor's conversation.
	if !hasNotice(e, ts.Lead, "objected") {
		t.Fatal("no objection notice")
	}
	var st team.TeamStatus
	e.get(t, "/v1/teams/"+ts.ID, &st)
	if st.Advisor.Consults != 1 || st.Advisor.Used[ts.Lead] != 1 {
		t.Fatalf("counts %+v", st.Advisor)
	}
}

func hasNotice(e *env, id, kind string) bool {
	for _, ev := range e.h.ReadLog(id) {
		if ev.Kind == agentd.EventNotice && strings.Contains(string(ev.Data), `"kind":"`+kind+`"`) {
			return true
		}
	}
	return false
}

// What a consultation shows of the work is capped: a large change, a long
// task and long context stay within bounds.
func TestConsultSnapshotCapped(t *testing.T) {
	e := newEnv(t)
	ts := e.advisedTeam(t, team.AdvisorSpec{})
	lead, _ := e.m.Session(ts.Lead)
	big := strings.Repeat("// a line of a large file that the executor wrote\n", 2000)
	if err := e.m.Prompt(context.Background(), ts.Lead, turnScript(acptest.Step{Write: "big.go", Content: big})); err != nil {
		t.Fatal(err)
	}
	e.idle(t, ts.Lead, 1)
	if _, err := os.Stat(filepath.Join(lead.Dir, "big.go")); err != nil {
		t.Fatal(err)
	}
	me := e.lead(t, ts)
	me.TaskText = strings.Repeat("task ", 5000)
	msg := e.adv.consultMessage(consultJob{team: ts.ID, kind: "consult", asker: me, about: me, question: "ok?", context: strings.Repeat("ctx ", 5000)}, "c-x")
	if !strings.Contains(msg, "### Changes so far\n\n1 file(s), +2000 −0") || !strings.Contains(msg, "big.go") {
		t.Fatalf("no stat:\n%s", msg[:min(len(msg), 2000)])
	}
	if !strings.Contains(msg, "more characters]") || len(msg) > consultTaskMax+consultDiffMax+consultTalkMax+consultExtraMax+3000 {
		t.Fatalf("not capped: %d", len(msg))
	}
	if !strings.HasSuffix(msg, "## Question\n\nok?") {
		t.Fatal("the question is not last")
	}
}

// The done gate: no verdict or approve lets the report through; revise
// holds it and gives the agent the review; after the rounds run out the
// report goes through marked.
func TestReviewGate(t *testing.T) {
	e := newEnv(t)
	ts := e.advisedTeam(t, team.AdvisorSpec{})
	me := e.lead(t, ts)

	// The fake advisor echoes: no verdict line, so the report goes through.
	res := e.call(t, me.ID, "report", map[string]string{"status": "done", "summary": "added Add"})
	if res.IsError || !strings.Contains(res.Joined(), "Reported done") || !strings.Contains(res.Joined(), "approve") {
		t.Fatalf("approve: %s", res.Joined())
	}
	if x, _ := e.h.Store().Session(me.ID); x.ReportStatus != "done" {
		t.Fatalf("not reported: %+v", x)
	}

	// A summary whose review ends "VERDICT: revise": held, with the review.
	_, _ = e.h.Store().UpdateSession(me.ID, func(x *store.Session) { x.ReportStatus = "working" })
	revise := "added Add\nVERDICT: revise"
	res = e.call(t, me.ID, "report", map[string]string{"status": "done", "summary": revise})
	if !strings.HasPrefix(res.Joined(), "[Paddock review] Held") || !strings.Contains(res.Joined(), "review 1 of 2") {
		t.Fatalf("held: %s", res.Joined())
	}
	if x, _ := e.h.Store().Session(me.ID); x.ReportStatus != "working" {
		t.Fatalf("reported while held: %+v", x)
	}
	if !hasNotice(e, me.ID, "held") {
		t.Fatal("no held notice")
	}
	// Again revise: the rounds ran out, it goes through, marked.
	res = e.call(t, me.ID, "report", map[string]string{"status": "done", "summary": revise})
	if !strings.Contains(res.Joined(), "Reported done") || !strings.Contains(res.Joined(), "over its objection") {
		t.Fatalf("overruled: %s", res.Joined())
	}
	if !hasNotice(e, me.ID, "overruled") {
		t.Fatal("no overruled notice")
	}
	msgs, _ := e.h.Store().TeamMessages(ts.ID, 0)
	if len(msgs) == 0 || !strings.Contains(msgs[len(msgs)-1].Text, overruledMark) {
		t.Fatalf("report not marked: %+v", msgs)
	}
	if r := e.h.AdvisorRecordOf(ts.ID); r.Rounds[me.ID] != 0 {
		t.Fatalf("rounds kept after the report: %+v", r)
	}

	// The gate off: no review at all.
	off := false
	e.patch(t, "/v1/teams/"+ts.ID+"/advisor", team.AdvisorSpec{ReviewDone: &off}, nil)
	before := len(e.h.ReadLog(ts.Advisor.Session))
	res = e.call(t, me.ID, "report", map[string]string{"status": "done", "summary": revise})
	if !strings.Contains(res.Joined(), "Reported done") || strings.Contains(res.Joined(), "advisor") || len(e.h.ReadLog(ts.Advisor.Session)) != before {
		t.Fatalf("reviewed with the gate off: %s", res.Joined())
	}
}

func (e *env) del(t *testing.T, path string) int {
	t.Helper()
	req, _ := http.NewRequest("DELETE", e.api.URL+path, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

// An answer later than the tool call waits comes as a message; so does a
// late review, whose approval makes the report itself.
func TestConsultLate(t *testing.T) {
	e := newEnv(t)
	ts := e.advisedTeam(t, team.AdvisorSpec{})
	me := e.lead(t, ts)
	e.adv.consultSync = 0
	res := e.call(t, me.ID, "consult", map[string]string{"question": acptest.Script(acptest.Step{Say: "Fine."})})
	if !strings.Contains(res.Joined(), "still thinking") {
		t.Fatalf("not late: %s", res.Joined())
	}
	waitFor(t, "the late answer", 30*time.Second, func() bool {
		e.h.Flush()
		hist, _ := e.h.Store().History(me.ID)
		for _, m := range hist {
			if m.Role == "user" && strings.HasPrefix(m.Text(), "[Paddock review] The advisor's answer") && strings.Contains(m.Text(), "Fine.") {
				return true
			}
		}
		return false
	})
	res = e.call(t, me.ID, "report", map[string]string{"status": "done", "summary": "ok"})
	if !strings.HasPrefix(res.Joined(), "Held while the advisor reviews") {
		t.Fatalf("not held: %s", res.Joined())
	}
	waitFor(t, "the report after the review", 30*time.Second, func() bool {
		x, _ := e.h.Store().Session(me.ID)
		return x.ReportStatus == "done"
	})
}

func TestLateApprovedReviewDoesNotWakeAgent(t *testing.T) {
	e := newEnv(t)
	ts := e.advisedTeam(t, team.AdvisorSpec{})
	me := e.lead(t, ts)
	before := len(e.h.ReadLog(me.ID))
	e.adv.consultSync = 0
	res := e.call(t, me.ID, "report", map[string]string{"status": "done", "summary": "finished"})
	if !strings.HasPrefix(res.Joined(), "Held while the advisor reviews") {
		t.Fatalf("not held: %s", res.Joined())
	}
	waitFor(t, "late approval notice", 30*time.Second, func() bool { return hasNotice(e, me.ID, "approved") })
	events := e.h.ReadLog(me.ID)
	for _, evt := range events[before:] {
		if evt.Kind == agentd.EventPrompt {
			t.Fatal("late approval woke the agent")
		}
	}
	if !hasNotice(e, me.ID, "approved") {
		t.Fatal("late approval must publish a notice")
	}
	meta, err := e.m.Session(me.ID)
	if err != nil || len(meta.Queue) != 0 || meta.Status != agentd.StatusIdle {
		t.Fatalf("late approval left pending work: %+v, %v", meta, err)
	}
}

func TestAddingAdvisorDoesNotPromptMembers(t *testing.T) {
	e := newEnv(t)
	var ts team.TeamStatus
	e.post(t, "/v1/teams", team.CreateTeamRequest{Title: "Add", Dir: gitRepo(t), Lead: team.MemberSpec{Agent: "fake"}}, &ts)
	ts, err := e.adv.AddAdvisor(context.Background(), ts.ID, team.AdvisorSpec{Agent: "fake2"})
	if err != nil || ts.Advisor == nil {
		t.Fatalf("add advisor: %v", err)
	}
	for _, member := range ts.Members {
		for _, evt := range e.h.ReadLog(member.ID) {
			if evt.Kind == agentd.EventPrompt {
				t.Fatalf("adding an advisor prompted %s", member.ID)
			}
		}
		if m, err := e.m.Session(member.ID); err != nil || len(m.Queue) != 0 {
			t.Fatalf("adding an advisor queued work for %s: %+v, %v", member.ID, m.Queue, err)
		}
	}
}

// Caps: an agent's consultations for a task are capped; reaching the cap
// refuses politely; a done report starts the count again.
func TestConsultCap(t *testing.T) {
	e := newEnv(t)
	ts := e.advisedTeam(t, team.AdvisorSpec{Cap: 1})
	me := e.lead(t, ts)
	q := map[string]string{"question": acptest.Script(acptest.Step{Say: "ok"})}
	if res := e.call(t, me.ID, "consult", q); !strings.Contains(res.Joined(), "ok") {
		t.Fatalf("first: %s", res.Joined())
	}
	if res := e.call(t, me.ID, "consult", q); !strings.Contains(res.Joined(), "the team's limit") {
		t.Fatalf("over the cap: %s", res.Joined())
	}
	e.call(t, me.ID, "report", map[string]string{"status": "done", "summary": "ok"})
	if res := e.call(t, me.ID, "consult", q); strings.Contains(res.Joined(), "limit") {
		t.Fatalf("cap kept after done: %s", res.Joined())
	}
}

// The person asks the advisor: the answer is a notice in the conversation
// they asked from.
func TestAskAdvisor(t *testing.T) {
	e := newEnv(t)
	ts := e.advisedTeam(t, team.AdvisorSpec{})
	e.post(t, "/v1/teams/"+ts.ID+"/advisor/ask", map[string]string{"question": acptest.Script(acptest.Step{Say: "Looks fine."}), "session": ts.Lead}, nil)
	waitFor(t, "the answer", 30*time.Second, func() bool { return hasNotice(e, ts.Lead, "answer") })
	for _, ev := range e.h.ReadLog(ts.Lead) {
		if ev.Kind == agentd.EventNotice && strings.Contains(string(ev.Data), "Looks fine.") {
			return
		}
	}
	t.Fatal("answer not in the notice")
}

// Adding, removing and the team's own end keep the advisor consistent.
func TestAdvisorAddRemove(t *testing.T) {
	e := newEnv(t)
	var ts team.TeamStatus
	e.post(t, "/v1/teams", team.CreateTeamRequest{Title: "Plain", Dir: t.TempDir(), Template: team.TemplateSingle, Lead: team.MemberSpec{Agent: "fake"}}, &ts)
	if ts.Advisor != nil {
		t.Fatal("an advisor nobody asked for")
	}
	e.idle(t, ts.Lead, 0)
	me := e.lead(t, ts)
	if res := e.call(t, me.ID, "consult", map[string]string{"question": "x"}); !strings.Contains(res.Joined(), "no advisor") {
		t.Fatalf("consult without one: %s", res.Joined())
	}
	on := true
	e.post(t, "/v1/teams/"+ts.ID+"/advisor", team.AdvisorSpec{Agent: "fake2", ReviewPlan: &on, Cap: 3}, &ts)
	if ts.Advisor == nil || !ts.Advisor.ReviewPlan || ts.Advisor.Cap != 3 {
		t.Fatalf("added %+v", ts.Advisor)
	}
	id := ts.Advisor.Session
	if code := e.del(t, "/v1/teams/"+ts.ID+"/advisor"); code != 200 {
		t.Fatalf("remove: %d", code)
	}
	teamID := ts.ID
	ts = team.TeamStatus{}
	e.get(t, "/v1/teams/"+teamID, &ts)
	if ts.Advisor != nil {
		t.Fatal("still there")
	}
	for _, m := range ts.Members {
		if m.ID == id {
			t.Fatal("removed advisor still a member")
		}
	}
	if m, _ := e.m.Session(id); agents.ProcessAlive(m.Status) {
		t.Fatalf("removed advisor runs: %s", m.Status)
	}

	// Deleting the team's lead takes its advisor along.
	ts2 := e.advisedTeam(t, team.AdvisorSpec{})
	if _, err := e.h.Delete(context.Background(), ts2.Lead, false); err != nil {
		t.Fatal(err)
	}
	if m, _ := e.m.Session(ts2.Advisor.Session); agents.ProcessAlive(m.Status) {
		t.Fatalf("advisor of a deleted team runs: %s", m.Status)
	}

	// A whole team moved into another: its advisor ends with it.
	ts3 := e.advisedTeam(t, team.AdvisorSpec{})
	if _, err := e.h.AttachSession(context.Background(), ts3.Lead, team.AttachRequest{Parent: ts.Lead}); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.h.AdvisorOf(ts3.ID); ok {
		t.Fatal("merged team keeps its advisor")
	}
	if x, _ := e.h.Store().Session(ts3.Advisor.Session); x.Team == ts.ID {
		t.Fatal("the advisor moved with the team")
	}
}
