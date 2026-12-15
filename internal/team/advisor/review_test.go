package advisor

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"paddock/internal/team"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// soloTeam starts a single-agent team of the fake program in a new repo,
// with req's review rule, and waits for its lead.
func (e *env) soloTeam(t *testing.T, review *team.ReviewRuleSpec) team.TeamStatus {
	t.Helper()
	var ts team.TeamStatus
	e.post(t, "/v1/teams", team.CreateTeamRequest{Title: "Add", Dir: gitRepo(t), Template: team.TemplateSingle, Lead: team.MemberSpec{Agent: "fake"}, Review: review}, &ts)
	waitFor(t, "lead ready", 30*time.Second, func() bool {
		m, err := e.m.Session(ts.Lead)
		return err == nil && m.Status == agentd.StatusIdle
	})
	return ts
}

// reviewCards are the review cards in a conversation, last state of each.
func (e *env) reviewCards(id string) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, ev := range e.h.ReadLog(id) {
		if ev.Kind != agentd.EventNotice {
			continue
		}
		var n struct {
			Review map[string]any `json:"review"`
		}
		if json.Unmarshal(ev.Data, &n) == nil && n.Review != nil {
			out[n.Review["id"].(string)] = n.Review
		}
	}
	return out
}

// Another agent reviews: a new reviewer of another program is started in
// the author's folder, read-only, and gets the diff with the brief; its
// findings are a card in the author's conversation; Send back gives them
// to the author as its next message, and the card says so.
func TestReviewByAnotherAgentAndSendBack(t *testing.T) {
	e := newEnv(t)
	ts := e.soloTeam(t, nil)
	lead, _ := e.m.Session(ts.Lead)
	if err := os.WriteFile(filepath.Join(lead.Dir, "add.go"), []byte("package add\n\nfunc Add(a, b int) int { return a - b }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var st team.ReviewStarted
	e.post(t, "/v1/sessions/"+ts.Lead+"/review", map[string]any{"what": "uncommitted", "by": map[string]string{"agent": "fake2"}}, &st)
	if st.ID == "" || st.Reviewer == "" || st.Reviewer == ts.Lead {
		t.Fatalf("started %+v", st)
	}
	rv, _ := e.m.Session(st.Reviewer)
	row, _ := e.h.Store().Session(st.Reviewer)
	if rv.Agent != "fake2" || rv.Dir != lead.Dir || rv.PermissionMode != agentd.ModePlan || row.Team != ts.ID || row.Role != "reviewer" {
		t.Fatalf("reviewer %+v / %+v", rv, row)
	}
	var card map[string]any
	waitFor(t, "the review card", 30*time.Second, func() bool {
		card = e.reviewCards(ts.Lead)[st.ID]
		return card != nil && card["status"] == "done"
	})
	// The fake echoes what it is given: the brief, the marker, the diff.
	text, _ := card["text"].(string)
	if !strings.Contains(text, team.ReviewMarker) || !strings.Contains(text, "add.go") || !strings.Contains(text, "a - b") || card["by"] != "Reviewer" {
		t.Fatalf("card %+v", card)
	}
	if card["sent"] == true {
		t.Fatal("sent before Send back")
	}
	e.post(t, "/v1/sessions/"+ts.Lead+"/review/"+st.ID+"/send", map[string]any{}, nil)
	waitFor(t, "the findings in the author's conversation", 30*time.Second, func() bool {
		e.h.Flush()
		hist, _ := e.h.Store().History(ts.Lead)
		for _, m := range hist {
			if m.Role == "user" && strings.HasPrefix(m.Text(), team.ReviewMarker+" Findings of Reviewer's review of the uncommitted changes") {
				return true
			}
		}
		return false
	})
	if e.reviewCards(ts.Lead)[st.ID]["sent"] != true {
		t.Fatal("the card does not say it was sent")
	}
	// Someone else's review id is not this conversation's.
	if code, _ := e.postStatus(t, "/v1/sessions/"+st.Reviewer+"/review/"+st.ID+"/send", nil); code != http.StatusNotFound {
		t.Fatalf("send back from another conversation: %d", code)
	}
}

// A reviewer's turn that failed (an upstream error, out of allowance) or
// whose whole reply is an upstream error is no answer: the review says it
// did not finish, never shows that text as findings; Retry asks the same
// reviewer again on the same card.
func TestReviewTurnFailedIsNoFindings(t *testing.T) {
	e := newEnv(t)
	ts := e.soloTeam(t, nil)
	turn := 90
	answer := func(token, text, stop string) (string, error) {
		turn++
		user := store.Message{Session: ts.Lead, Role: "user", Turn: turn, Content: []store.Block{{Type: "text", Text: team.ReviewMarker + " " + token + " — review"}}}
		bot := store.Message{Session: ts.Lead, Role: "assistant", Turn: turn, StopReason: stop, Content: []store.Block{{Type: "text", Text: text}}}
		for _, m := range []store.Message{user, bot} {
			if _, err := e.h.Store().Append(m); err != nil {
				t.Fatal(err)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return e.adv.awaitAnswer(ctx, ts.Lead, token)
	}
	if text, err := answer("tok1", "1. add.go:3 looks", "error: upstream 529 overloaded"); err == nil || !strings.Contains(err.Error(), "529") || text != "" {
		t.Fatalf("a failed turn: %q %v", text, err)
	}
	if text, err := answer("tok2", `API Error: 529 {"type":"error","error":{"type":"overloaded_error"}}`, "end_turn"); err == nil || text != "" {
		t.Fatalf("an upstream error as the reply: %q %v", text, err)
	}
	if text, err := answer("tok3", "1. add.go:3 subtracts.\n\nVERDICT: revise", "end_turn"); err != nil || !strings.HasPrefix(text, "1. add.go:3") {
		t.Fatalf("findings: %q %v", text, err)
	}

	// The card of a review that did not finish, and Retry.
	lead, _ := e.m.Session(ts.Lead)
	_ = os.WriteFile(filepath.Join(lead.Dir, "add.go"), []byte("package add\n"), 0o644)
	rec := reviewRecord{ID: "rv-failed", Author: ts.Lead, Reviewer: ts.Lead, Name: "Lead", Target: "the uncommitted changes", Status: "failed",
		Error: "upstream 529 overloaded", Time: time.Now().UTC(), Req: &team.ReviewRequest{What: team.ReviewUncommitted}}
	e.adv.putReview(rec)
	if code, _ := e.postStatus(t, "/v1/sessions/"+ts.Lead+"/review/rv-failed/retry", nil); code != http.StatusOK {
		t.Fatalf("retry: %d", code)
	}
	var card map[string]any
	waitFor(t, "the retried review", 30*time.Second, func() bool {
		card = e.reviewCards(ts.Lead)["rv-failed"]
		return card != nil && card["status"] == "done"
	})
	if card["error"] != "" || !strings.Contains(card["text"].(string), "add.go") {
		t.Fatalf("card %+v", card)
	}
	// Only a review that did not finish is tried again.
	if code, _ := e.postStatus(t, "/v1/sessions/"+ts.Lead+"/review/rv-failed/retry", nil); code != http.StatusConflict {
		t.Fatalf("retry of a finished review: %d", code)
	}
}

// The API: what must be one of three, a commit needs its id, nothing to
// review is said, and the agent itself with no review command of its
// program gets Paddock's brief.
func TestReviewAPI(t *testing.T) {
	e := newEnv(t)
	ts := e.soloTeam(t, nil)
	for _, body := range []map[string]any{
		{"what": "everything", "by": "self"},
		{"what": "commit", "by": "self"},
		{"what": "uncommitted", "by": map[string]string{"agent": "fake2"}}, // no changes
		{"what": "uncommitted"},                                            // by whom?
	} {
		if code, _ := e.postStatus(t, "/v1/sessions/"+ts.Lead+"/review", body); code != http.StatusBadRequest {
			t.Errorf("%v: %d", body, code)
		}
	}
	lead, _ := e.m.Session(ts.Lead)
	_ = os.WriteFile(filepath.Join(lead.Dir, "x.txt"), []byte("x\n"), 0o644)
	var st team.ReviewStarted
	e.post(t, "/v1/sessions/"+ts.Lead+"/review", map[string]any{"by": "self"}, &st)
	if st.Reviewer != ts.Lead || st.Command != "" || st.ID != "" {
		t.Fatalf("self %+v", st)
	}
	waitFor(t, "the brief to itself", 30*time.Second, func() bool {
		e.h.Flush()
		hist, _ := e.h.Store().History(ts.Lead)
		for _, m := range hist {
			if m.Role == "user" && strings.HasPrefix(m.Text(), team.ReviewMarker) && strings.Contains(m.Text(), "x.txt") {
				return true
			}
		}
		return false
	})
}

// The program's own command: Codex's whether listed or not (Paddock's
// driver takes it), Claude Code's only where it lists it.
func TestOwnReviewCommand(t *testing.T) {
	codex := agentd.Meta{Agent: "codex"}
	claude := agentd.Meta{Agent: "claude"}
	for _, c := range []struct {
		meta agentd.Meta
		cmds []string
		req  team.ReviewRequest
		want string
	}{
		{codex, nil, team.ReviewRequest{What: team.ReviewUncommitted}, "/review"},
		{codex, nil, team.ReviewRequest{What: team.ReviewBranch, Base: "dev"}, "/review-branch dev"},
		{codex, nil, team.ReviewRequest{What: team.ReviewCommit, Commit: "abc"}, "/review-commit abc"},
		{codex, []string{"review"}, team.ReviewRequest{What: team.ReviewUncommitted}, "/review"},
		{claude, nil, team.ReviewRequest{What: team.ReviewUncommitted}, ""},
		{claude, []string{"compact", "code-review"}, team.ReviewRequest{What: team.ReviewUncommitted}, "/code-review"},
		{claude, []string{"code-review"}, team.ReviewRequest{What: team.ReviewBranch, Base: "main"}, "/code-review main"},
		{claude, []string{"code-review"}, team.ReviewRequest{What: team.ReviewCommit, Commit: "abc"}, ""},
	} {
		if got := ownReviewCommand(c.meta, c.cmds, c.req); got != c.want {
			t.Errorf("%s %v %+v: %q, want %q", c.meta.Agent, c.cmds, c.req, got, c.want)
		}
	}
}

// The rule "when done, X reviews, at most N rounds": the reviewer named
// by program is started at the first review; revise holds the report and
// the findings go back by themselves; at the Nth revise the reviews stop,
// the report goes through marked, and the conversation says so.
func TestReviewRuleStopsAtN(t *testing.T) {
	e := newEnv(t)
	ts := e.soloTeam(t, &team.ReviewRuleSpec{By: team.ReviewBy{Agent: "fake2"}, Rounds: 2})
	if len(ts.Reviews) != 1 || ts.Reviews[0].Rounds != 2 || ts.Reviews[0].Agent != "fake2" {
		t.Fatalf("rules %+v", ts.Reviews)
	}
	me := e.lead(t, ts)
	revise := "added Add\nVERDICT: revise" // the fake reviewer echoes it
	res := e.call(t, me.ID, "report", map[string]string{"status": "done", "summary": revise})
	if !strings.HasPrefix(res.Joined(), team.ReviewMarker+" Held") || !strings.Contains(res.Joined(), "review 1 of 2") {
		t.Fatalf("held: %s", res.Joined())
	}
	if x, _ := e.h.Store().Session(me.ID); x.ReportStatus == "done" {
		t.Fatal("reported while held")
	}
	rules := e.h.ReviewRules(ts.ID)
	if len(rules) != 1 || rules[0].By == "" {
		t.Fatalf("the reviewer was not kept on the rule: %+v", rules)
	}
	reviewer := rules[0].By
	res = e.call(t, me.ID, "report", map[string]string{"status": "done", "summary": revise})
	if !strings.Contains(res.Joined(), "Reported done") || !strings.Contains(res.Joined(), "the most the rule allows") {
		t.Fatalf("not stopped at 2: %s", res.Joined())
	}
	if x, _ := e.h.Store().Session(me.ID); x.ReportStatus != "done" {
		t.Fatal("not reported after the last round")
	}
	msgs, _ := e.h.Store().TeamMessages(ts.ID, 0)
	if len(msgs) == 0 || !strings.Contains(msgs[len(msgs)-1].Text, overruledReviewMark) {
		t.Fatalf("report not marked: %+v", msgs)
	}
	if !hasMessage(e, me.ID, "The reviews stopped after 2 rounds") {
		t.Fatal("the conversation does not say the reviews stopped")
	}
	cards := e.reviewCards(me.ID)
	if len(cards) != 2 {
		t.Fatalf("cards %d", len(cards))
	}
	for _, c := range cards {
		if c["auto"] != true || c["session"] != reviewer {
			t.Fatalf("card %+v", c)
		}
	}
	// The same reviewer both times, no third agent.
	if ms, _ := e.h.Members(ts.ID); len(ms) != 2 {
		t.Fatalf("members %d", len(ms))
	}
	// Approve goes through at once; the rule taken off reviews nothing.
	_, _ = e.h.Store().UpdateSession(me.ID, func(x *store.Session) { x.ReportStatus = "working" })
	if res := e.call(t, me.ID, "report", map[string]string{"status": "done", "summary": "fine"}); !strings.Contains(res.Joined(), "approve") {
		t.Fatalf("approve: %s", res.Joined())
	}
	if err := e.h.DropRule(ts.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.adv.ruleFor(me); ok {
		t.Fatal("rule still on")
	}
}

func hasMessage(e *env, id, text string) bool {
	for _, ev := range e.h.ReadLog(id) {
		if ev.Kind == agentd.EventNotice && strings.Contains(string(ev.Data), text) {
			return true
		}
	}
	return false
}

// The rule on one agent, through the API, beats the team's; the reviewer
// must be another agent.
func TestReviewRuleOnAnAgent(t *testing.T) {
	e := newEnv(t)
	ts := e.soloTeam(t, nil)
	req, _ := http.NewRequest(http.MethodPut, e.api.URL+"/v1/sessions/"+ts.Lead+"/review-rule", strings.NewReader(`{"by":"self"}`))
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != http.StatusBadRequest {
		t.Fatalf("self as reviewer: %v %v", res, err)
	}
	req, _ = http.NewRequest(http.MethodPut, e.api.URL+"/v1/sessions/"+ts.Lead+"/review-rule", strings.NewReader(`{"by":{"agent":"fake2"},"rounds":3}`))
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != 200 {
		t.Fatalf("put: %v %v", res, err)
	}
	res.Body.Close()
	me := e.lead(t, ts)
	if r, ok := e.adv.ruleFor(me); !ok || r.Of != me.ID || r.Rounds != 3 {
		t.Fatalf("rule %+v %v", r, ok)
	}
	var rules []team.ReviewRule
	e.get(t, "/v1/teams/"+ts.ID+"/reviews", &rules)
	if len(rules) != 1 {
		t.Fatalf("rules %+v", rules)
	}
	req, _ = http.NewRequest(http.MethodDelete, e.api.URL+"/v1/sessions/"+ts.Lead+"/review-rule", nil)
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 200 {
		t.Fatalf("delete: %v %v", res, err)
	}
	if _, ok := e.adv.ruleFor(me); ok {
		t.Fatal("rule still on")
	}
}

// A team made by an older Hub with the advisor's "Review the work before it
// is reported done" on gets the rule by the advisor, once, however often
// it is read; the switch still reads on, and turning it off takes the rule
// away.
func TestAdvisorReviewMigration(t *testing.T) {
	e := newEnv(t)
	ts := e.advisedTeam(t, team.AdvisorSpec{Rounds: 3})
	// As an older Hub kept it: the switch on, no rule.
	_ = e.h.UpdateSettings(ts.ID, func(m map[string]json.RawMessage) {
		var a team.AdvisorConfig
		_ = json.Unmarshal(m["advisor"], &a)
		a.ReviewDone = true
		m["advisor"], _ = json.Marshal(a)
		delete(m, "reviews")
	})
	for range 3 {
		e.h.MigrateReviews(ts.ID)
	}
	set := e.h.Settings(ts.ID)
	if len(set.Reviews) != 1 || set.Reviews[0].By != team.ByAdvisor || set.Reviews[0].Of != "" || set.Reviews[0].Rounds != 3 {
		t.Fatalf("rules %+v", set.Reviews)
	}
	if set.Advisor.ReviewDone {
		t.Fatal("the switch is still kept on its own")
	}
	if c, _ := e.h.AdvisorOf(ts.ID); !c.ReviewDone {
		t.Fatal("the switch no longer reads on")
	}
	now, _ := e.h.TeamStatus(ts.ID)
	if now.Advisor == nil || !now.Advisor.ReviewDone || len(now.Reviews) != 1 {
		t.Fatalf("status %+v %+v", now.Advisor, now.Reviews)
	}
	// The advisor does not review its own reports.
	adv, _ := e.h.Store().Session(ts.Advisor.Session)
	if _, ok := e.adv.ruleFor(adv); ok {
		t.Fatal("a rule on the advisor itself")
	}
	off := false
	e.patch(t, "/v1/teams/"+ts.ID+"/advisor", team.AdvisorSpec{ReviewDone: &off}, nil)
	if rs := e.h.ReviewRules(ts.ID); len(rs) != 0 {
		t.Fatalf("rules after the switch went off %+v", rs)
	}
}
