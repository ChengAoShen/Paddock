package secretary

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"paddock/internal/team"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/store"
)

// enableSecretary turns the secretary on with the fake agent and waits for
// its session.
func (e *env) enableSecretary(t *testing.T, s SecretarySettings) SecretaryState {
	t.Helper()
	s.Enabled = true
	if s.Agent == "" {
		s.Agent = "fake"
	}
	var st SecretaryState
	if code := e.putJSON(t, "/v1/secretary/settings", s, &st); code != 200 || st.Session == "" {
		t.Fatalf("enable: %d %+v", code, st)
	}
	waitFor(t, "the secretary ready", 30*time.Second, func() bool {
		m, err := e.m.Session(st.Session)
		return err == nil && m.Status == agentd.StatusIdle
	})
	return st
}

func TestSecretaryLifecycle(t *testing.T) {
	e := newEnv(t)
	var st SecretaryState
	e.get(t, "/v1/secretary", &st)
	if st.Enabled || st.Session != "" || st.Act != SecretaryAdvise || !st.Brief || st.HourlyCap != 20 {
		t.Fatalf("defaults: %+v", st)
	}
	// Off: opening it does nothing (no quota before the person chooses).
	res, _ := http.Post(e.api.URL+"/v1/secretary/open", "application/json", nil)
	res.Body.Close()
	if res.StatusCode == 200 {
		t.Fatal("opened while off")
	}
	if all, _ := e.m.Sessions(); len(all) != 0 {
		t.Fatalf("sessions while off: %d", len(all))
	}

	st = e.enableSecretary(t, SecretarySettings{Lang: "zh"})
	id := st.Session
	meta, _ := e.m.Session(id)
	if meta.Role != agentd.RoleSecretary || meta.Dir != e.sec.SecretaryDir() || meta.Title != team.SecretaryName {
		t.Fatalf("meta %+v", meta)
	}
	if meta.Settings == nil || !strings.Contains(meta.Settings.Instructions, "NOTES.md") || !strings.Contains(meta.Settings.Instructions, "简体中文") {
		t.Fatalf("instructions: %+v", meta.Settings)
	}
	if _, err := os.Stat(st.Notes); err != nil {
		t.Fatal("no NOTES.md:", err)
	}
	// In no list: agentd's, the store's.
	var list []agentd.Meta
	e.get(t, "/v1/sessions", &list)
	for _, m := range list {
		if m.ID == id {
			t.Fatal("the secretary is listed")
		}
	}
	e.get(t, "/v1/sessions?secretary=1", &list)
	if len(list) != 1 || list[0].ID != id {
		t.Fatalf("secretary=1: %+v", list)
	}
	e.h.Flush()
	row, _ := e.h.Store().Session(id)
	if row.Kind != store.KindSecretary || row.Team != "" {
		t.Fatalf("row %+v", row)
	}
	page, err := e.h.Store().ListConversations(store.ConvFilter{Kind: "all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range page.Conversations {
		if c.ID == id {
			t.Fatal("the secretary is among the conversations")
		}
	}

	// Its own paddock server offers the secretary's tools: overview through
	// the real MCP server.
	w := e.worker(t)
	if err := e.m.Prompt(context.Background(), id, agentd.PromptRequest{Text: `mcp [{"tool":"overview"}]`}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, id, 1)
	last, _, unread := e.sec.secLast(id, time.Time{})
	if !strings.Contains(last, "overview:") || !strings.Contains(last, w.ID) || unread == 0 {
		t.Fatalf("overview through the bus: %q (unread %d)", last, unread)
	}
	if st, _ = e.sec.SecretarySeen(); st.Unread != 0 || st.Last == "" {
		t.Fatalf("seen: %+v", st)
	}

	// Its own requests ask no one: an edit in its folder goes ahead.
	if err := e.m.Prompt(context.Background(), id, agentd.PromptRequest{Text: `mcp [{"perm":{"title":"Write NOTES.md","kind":"edit","paths":["` + st.Notes + `"]}}]`}); err != nil {
		t.Fatal(err)
	}
	e.idle(t, id, 2)
	for _, a := range e.m.Approvals() {
		if a.Session == id {
			t.Fatal("the secretary's request waits for the person")
		}
	}

	// Reset: a new conversation, the notes kept.
	os.WriteFile(st.Notes, []byte("# Notes\n- prefers short answers\n"), 0o644)
	var r SecretaryState
	e.post(t, "/v1/secretary/reset", nil, &r)
	if r.Session == "" || r.Session == id {
		t.Fatalf("reset: %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(e.sec.SecretaryDir(), "NOTES.md")); !strings.Contains(string(b), "short answers") {
		t.Fatal("notes lost on reset")
	}
	if rec := e.sec.secRecord(); len(rec.Earlier) != 1 || rec.Earlier[0] != id {
		t.Fatalf("earlier: %+v", rec.Earlier)
	}
	// Off again: it stops, and stays.
	s := r.SecretarySettings
	s.Enabled = false
	e.putJSON(t, "/v1/secretary/settings", s, &r)
	waitFor(t, "the secretary stopped", 10*time.Second, func() bool {
		m, err := e.m.Session(r.Session)
		return err == nil && !agents.ProcessAlive(m.Status)
	})
}

func TestSecretaryTools(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session

	// overview
	ov := e.call(t, sec, "overview", nil)
	if !strings.Contains(ov.Content[0].Text, w.ID) || strings.Contains(ov.Content[0].Text, `"session": "`+sec) {
		t.Fatalf("overview: %s", ov.Content[0].Text)
	}
	// send_message: to the agent, as the secretary; never to "you".
	if r := e.call(t, sec, "send_message", map[string]string{"to": "you", "text": "hi"}); !r.IsError {
		t.Fatal("sent to the person")
	}
	if r := e.call(t, sec, "send_message", map[string]string{"to": w.ID, "text": "status please"}); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	waitFor(t, "the worker got it", 30*time.Second, func() bool {
		for _, ev := range e.h.ReadLog(w.ID) {
			if ev.Kind == agentd.EventPrompt && strings.Contains(string(ev.Data), "message from Secretary Bot") && strings.Contains(string(ev.Data), "status please") {
				return true
			}
		}
		return false
	})
	e.idle(t, w.ID, 1)
	// The agent's answer to "Secretary" reaches the person.
	row := e.h.EnsureRow(w.ID)
	if r, _ := e.h.SendFromAgent(row, "Secretary Bot", "all good", nil, "message"); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	rm := e.call(t, sec, "attention", nil)
	if !strings.Contains(rm.Content[0].Text, "all good") || !strings.Contains(rm.Content[0].Text, "unread_by_person") {
		t.Fatalf("attention's messages: %s", rm.Content[0].Text)
	}
	if inbox, _ := e.h.Store().Inbox(store.ToHuman, true); len(inbox) != 1 {
		t.Fatalf("reading marked the person's messages read: %d", len(inbox))
	}
	// session_summary
	ss := e.call(t, sec, "session_summary", map[string]string{"session": w.ID})
	if ss.IsError || !strings.Contains(ss.Content[0].Text, "status please") {
		t.Fatalf("summary: %+v", ss)
	}

	// An approval: listed, suggested on, not answered while advising.
	if err := e.m.Prompt(context.Background(), w.ID, agentd.PromptRequest{Text: "wait"}); err != nil {
		t.Fatal(err)
	}
	ap := e.pending(t, w.ID)
	la := e.call(t, sec, "attention", nil)
	if !strings.Contains(la.Content[0].Text, ap.ID) {
		t.Fatalf("attention's approvals: %s", la.Content[0].Text)
	}
	if r := e.call(t, sec, "suggest", map[string]string{"approval_id": ap.ID, "decision": "allow", "reason": "routine"}); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	var st SecretaryState
	e.get(t, "/v1/secretary", &st)
	if len(st.Suggestions) != 1 || st.Suggestions[0].Approval != ap.ID || st.Suggestions[0].Decision != "allow" {
		t.Fatalf("suggestions: %+v", st.Suggestions)
	}
	if r := e.call(t, sec, "answer_approval", map[string]string{"approval_id": ap.ID, "decision": "allow"}); !r.IsError || !strings.Contains(r.Content[0].Text, "advise only") {
		t.Fatalf("answered while advising: %+v", r)
	}
	if r := e.call(t, sec, "stop_session", map[string]string{"session": w.ID, "reason": "x"}); !r.IsError {
		t.Fatal("stopped without leave")
	}
	// Allowed to answer: answered once, by the secretary.
	s := st.SecretarySettings
	s.Act, s.Control = SecretaryAnswer, true
	e.putJSON(t, "/v1/secretary/settings", s, &st)
	if r := e.call(t, sec, "answer_approval", map[string]string{"approval_id": ap.ID, "decision": "allow", "reason": "routine"}); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	waitFor(t, "resolved by the secretary", 10*time.Second, func() bool {
		for _, ev := range e.h.ReadLog(w.ID) {
			if ev.Kind == agentd.EventResolved && strings.Contains(string(ev.Data), `"by":"secretary"`) {
				return true
			}
		}
		return false
	})
	if rules, _ := e.h.Store().ApprovalRules(); len(rules) != 0 {
		t.Fatalf("an answer made a rule: %+v", rules)
	}
	// stop / resume, now allowed; never itself.
	if r := e.call(t, sec, "stop_session", map[string]string{"session": sec}); !r.IsError {
		t.Fatal("stopped itself")
	}
	if r := e.call(t, sec, "stop_session", map[string]string{"session": w.ID, "reason": "done"}); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	waitFor(t, "worker stopped", 10*time.Second, func() bool { m, _ := e.m.Session(w.ID); return !agents.ProcessAlive(m.Status) })
	if r := e.call(t, sec, "resume_session", map[string]string{"session": w.ID, "reason": "go on"}); r.IsError {
		t.Fatal(r.Content[0].Text)
	}

	// propose_rule: a card, a rule only once the person confirms.
	if r := e.call(t, sec, "propose_rule", map[string]string{"decision": "allow", "pattern": "go test *", "reason": "tests are routine"}); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	e.get(t, "/v1/secretary", &st)
	if len(st.Proposals) != 1 {
		t.Fatalf("proposals: %+v", st.Proposals)
	}
	if rules, _ := e.h.Store().ApprovalRules(); len(rules) != 0 {
		t.Fatal("a proposal is a rule before it is confirmed")
	}
	// It waits in the one queue too, for the person to confirm there.
	var item agentd.Approval
	for _, x := range e.m.HumanApprovals() {
		if x.Type == agentd.ApprovalConfirm {
			item = x
		}
	}
	if item.ID != (QueuedProposal{ID: st.Proposals[0].ID, Type: ProposalRule}).ItemID() {
		t.Fatalf("proposal not in the queue: %+v", e.m.HumanApprovals())
	}
	if err := e.m.AnswerAs(context.Background(), item.ID, sec, agentd.AnswerRequest{Decision: "allow", By: agentd.RoleSecretary}); err == nil {
		t.Fatal("the secretary confirmed its own proposal")
	}
	if err := e.m.AnswerWith(context.Background(), item.ID, agentd.AnswerRequest{Decision: "allow"}); err != nil {
		t.Fatal(err)
	}
	e.get(t, "/v1/secretary", &st)
	rules, _ := e.h.Store().ApprovalRules()
	if len(st.Proposals) != 0 || len(rules) != 1 || rules[0].Command != "go test *" || rules[0].Source != "secretary" {
		t.Fatalf("confirmed: %+v %+v", st.Proposals, rules)
	}
	for _, x := range e.m.Approvals() {
		if x.Type == agentd.ApprovalConfirm {
			t.Fatalf("a confirmed proposal still waits: %+v", x)
		}
	}
	// An ordinary agent has no secretary tools.
	if r := e.call(t, w.ID, "overview", nil); !r.IsError {
		t.Fatal("a worker has overview")
	}
}

func TestSecretaryMayAnswer(t *testing.T) {
	ok := agentd.Approval{Type: agentd.ApprovalPermission}
	if err := secretaryMayAnswer(ok); err != nil {
		t.Fatal(err)
	}
	q := agentd.Approval{Type: agentd.ApprovalQuestion}
	if err := secretaryMayAnswer(q); err != nil {
		t.Fatal(err)
	}
	for name, a := range map[string]agentd.Approval{
		"dangerous": {Type: agentd.ApprovalPermission, Danger: []agentd.GuardHit{{Check: "rm-rf", Message: "rm -rf"}}},
		"mode":      {Type: agentd.ApprovalMode, Mode: &agentd.ModeRequest{Mode: agentd.ModeBypass}},
		"workflow":  {Type: "workflow_limit"},
	} {
		if err := secretaryMayAnswer(a); err == nil {
			t.Errorf("%s: answered", name)
		}
	}
}

func TestSecretaryBrief(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{HourlyCap: 2, Brief: true}).Session
	briefs := func() int {
		n := 0
		for _, ev := range e.h.ReadLog(sec) {
			if ev.Kind == agentd.EventPrompt && strings.Contains(string(ev.Data), "[Paddock brief]") {
				n++
			}
		}
		return n
	}
	now := time.Now()
	if e.sec.briefOnce(now) { // the first look only learns what is there
		t.Fatal("briefed on the first look")
	}
	if e.sec.briefOnce(now) {
		t.Fatal("briefed with nothing new")
	}
	// Its own message to the person is no news to it.
	e.h.Send(store.BusMessage{From: sec, FromName: team.SecretaryName, To: store.ToHuman, Kind: "message", Text: "mine"}, []string{store.ToHuman})
	if e.sec.briefOnce(now.Add(time.Minute)) {
		t.Fatal("briefed on its own message")
	}
	// A new message to the person is progress: it never briefs alone
	// (the Inbox lists it); it goes with the next thing to act on.
	row := e.h.EnsureRow(w.ID)
	e.h.SendFromAgent(row, "you", "need a decision on the API", nil, "message")
	if e.sec.briefOnce(now.Add(2*time.Minute)) || e.sec.briefOnce(now.Add(5*time.Hour)) {
		t.Fatal("briefed on progress alone")
	}
	// From here progress briefs, to see the debounce and the cap.
	progressBriefs = true
	defer func() { progressBriefs = false }()
	now = now.Add(5 * time.Hour)
	if !e.sec.briefOnce(now) {
		t.Fatal("the waiting message was not briefed")
	}
	e.idle(t, sec, 1)
	if briefs() != 1 {
		t.Fatalf("briefs %d", briefs())
	}
	// Debounced: within a minute of the last, it waits.
	e.h.SendFromAgent(row, "you", "second", nil, "message")
	if e.sec.briefOnce(now.Add(10 * time.Second)) {
		t.Fatal("not debounced")
	}
	if !e.sec.briefOnce(now.Add(time.Minute + 10*time.Second)) {
		t.Fatal("the waiting news was not briefed")
	}
	e.idle(t, sec, 2)
	// The hourly cap (2) holds.
	e.h.SendFromAgent(row, "you", "third", nil, "message")
	if e.sec.briefOnce(now.Add(10 * time.Minute)) {
		t.Fatal("over the hourly cap")
	}
	if st := e.sec.Secretary(); st.Briefs != 2 {
		t.Fatalf("briefs this hour %d", st.Briefs)
	}
	// "Brief me" off: nothing.
	rec := e.sec.secRecord()
	rec.Brief, rec.HourlyCap = false, 20
	e.sec.putSecRecord(rec)
	e.h.SendFromAgent(row, "you", "fourth", nil, "message")
	if e.sec.briefOnce(now.Add(2 * time.Hour)) {
		t.Fatal("briefed with Brief me off")
	}
	if briefs() != 2 {
		t.Fatalf("briefs %d", briefs())
	}
}

// A setting changed while the secretary runs reaches its conversation: not
// as a turn of its own, but with its next message; and its system prompt
// does not state the permission as a rule.
func TestSecretarySettingsChangeReachesConversation(t *testing.T) {
	e := newEnv(t)
	st := e.enableSecretary(t, SecretarySettings{Act: SecretaryAdvise, Brief: true})
	if strings.Contains(secretaryBrief(SecretarySettings{Act: SecretaryAdvise}), "You advise only") {
		t.Fatal("the prompt hard-codes advise as a rule")
	}
	before, _ := e.m.Session(st.Session)
	if code := e.putJSON(t, "/v1/secretary/settings", SecretarySettings{Enabled: true, Agent: "fake", Act: SecretaryAnswer, Brief: true}, nil); code != 200 {
		t.Fatal(code)
	}
	after, _ := e.m.Session(st.Session)
	if after.Status != agentd.StatusIdle || after.Updated != before.Updated {
		t.Fatalf("the change started a turn: %+v", after)
	}
	got := e.sec.withSecretaryNote(st.Session, "[Paddock brief] New:\n- x")
	if !strings.HasPrefix(got, "[Paddock brief] The person changed your settings.") || !strings.Contains(got, "Act: answer") || !strings.HasSuffix(got, "- x") {
		t.Fatalf("brief: %q", got)
	}
	if again := e.sec.withSecretaryNote(st.Session, "hello"); again != "hello" {
		t.Fatalf("the note was sent twice: %q", again)
	}
}

func TestSecretarySuggestAction(t *testing.T) {
	e := newEnv(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	worker := e.worker(t)
	if err := e.m.Prompt(context.Background(), worker.ID, agentd.PromptRequest{Text: "wait"}); err != nil {
		t.Fatal(err)
	}
	ap := e.pending(t, worker.ID)
	args := map[string]any{"action": "approval", "approval_ids": []string{ap.ID, ap.ID}, "decision": "allow", "reason": "Routine permission"}
	if r := e.call(t, sec, "suggest", args); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	var st SecretaryState
	e.get(t, "/v1/secretary", &st)
	if len(st.Actions) != 1 || len(st.Actions[0].ApprovalIDs) != 1 || st.Actions[0].ApprovalIDs[0] != ap.ID {
		t.Fatalf("actions: %+v", st.Actions)
	}
	// One call: the buttons under the reply, and the advice beside it.
	if len(st.Suggestions) != 1 || st.Suggestions[0].Approval != ap.ID {
		t.Fatalf("suggestions: %+v", st.Suggestions)
	}
	path := "/v1/secretary/actions/" + st.Actions[0].ID + "/complete"
	e.post(t, path, map[string]string{"outcome": "allow"}, nil)
	e.post(t, path, map[string]string{"outcome": "reject"}, nil)
	e.get(t, "/v1/secretary", &st)
	if st.Actions[0].Outcome != "allow" {
		t.Fatalf("first outcome was not retained: %+v", st.Actions)
	}
	if got := e.pending(t, worker.ID); got.ID != ap.ID {
		t.Fatalf("approval changed: %+v", got)
	}
	if r := e.call(t, sec, "suggest", map[string]string{"action": "message", "session": worker.ID, "reason": "Retry"}); !r.IsError {
		t.Fatal("accepted a message without text")
	}
	if r := e.call(t, sec, "suggest", map[string]string{"action": "open", "session": worker.ID, "reason": "Look"}); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
}

// A member's report goes to whoever gave it the task; the copy kept in the
// person's inbox is not news for the person, a blocked or failed one too.
func TestReportCopyNotForPerson(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{HourlyCap: 5, Brief: true}).Session
	has := func(text string) bool {
		for _, it := range e.sec.attention(sec) {
			if strings.Contains(it.line, text) {
				return true
			}
		}
		return false
	}
	copyOf := func(text string) {
		e.h.Send(store.BusMessage{From: w.ID, FromName: "w", To: "lead-session", Kind: "report", Text: text}, []string{store.ToHuman})
	}
	copyOf("Report (done): merged the parser")
	copyOf("Report (working): halfway")
	copyOf("Report (blocked): need a token")
	e.h.Send(store.BusMessage{From: w.ID, FromName: "w", To: store.ToHuman, Kind: "report", Text: "Report (done): the whole task"}, []string{store.ToHuman})
	// A teammate's report goes to its lead, a blocked one too (0.0.23).
	if has("merged the parser") || has("halfway") || has("need a token") {
		t.Fatal("a report to the lead reached the person's brief")
	}
	if !has("the whole task") {
		t.Fatal("a report to the person is missing from the brief")
	}
	if ov := e.sec.overview(sec); ov.Unread != 1 {
		t.Fatalf("unread for the person: %d, want 1", ov.Unread)
	}
	rm := e.call(t, sec, "attention", nil).Content[0].Text
	if strings.Contains(rm, "merged the parser") || strings.Contains(rm, "need a token") || !strings.Contains(rm, "the whole task") {
		t.Fatalf("attention's messages: %s", rm)
	}
	var unread []store.BusMessage
	e.get(t, "/v1/inbox?unread=1", &unread)
	if len(unread) != 1 {
		t.Fatalf("GET /v1/inbox?unread=1: %d messages, want 1: %+v", len(unread), unread)
	}
}

// docs/SPEC-界面.md §8: the Secretary Bot is off by default and is turned
// on only while the quota pool has a subscription account; once on, it
// stays on when every account is removed.
func TestSecretaryNeedsSubscription(t *testing.T) {
	e := newEnv(t)
	t.Cleanup(func() { noSubscription.Store(false) })
	noSubscription.Store(true)
	var st SecretaryState
	e.get(t, "/v1/secretary", &st)
	if st.Enabled || subOf(st) {
		t.Fatalf("no subscription: enabled %v subscription %v, want both false", st.Enabled, subOf(st))
	}
	if code := e.putJSON(t, "/v1/secretary/settings", SecretarySettings{Enabled: true, Agent: "fake"}, nil); code != http.StatusConflict {
		t.Fatalf("turning on without a subscription: %d, want 409", code)
	}
	if _, err := e.sec.SetSecretary(context.Background(), SecretarySettings{Enabled: true, Agent: "fake"}); !errors.Is(err, ErrNoSubscription) {
		t.Fatalf("SetSecretary without a subscription: %v", err)
	}
	if e.get(t, "/v1/secretary", &st); st.Enabled || st.Session != "" {
		t.Fatalf("refused but %+v", st)
	}
	// turning it off, or changing settings while off, is never refused
	if code := e.putJSON(t, "/v1/secretary/settings", SecretarySettings{Agent: "fake", Brief: true}, nil); code != 200 {
		t.Fatalf("settings while off: %d", code)
	}

	noSubscription.Store(false)
	signalPoolChange(t, e.h)
	waitSubscription(t, e.sec, true)
	on := e.enableSecretary(t, SecretarySettings{})

	// every account removed: it stays on, and its settings still change
	noSubscription.Store(true)
	signalPoolChange(t, e.h)
	waitSubscription(t, e.sec, false)
	if code := e.putJSON(t, "/v1/secretary/settings", SecretarySettings{Enabled: true, Agent: "fake", Brief: true}, &st); code != 200 {
		t.Fatalf("settings while on without a subscription: %d", code)
	}
	if e.get(t, "/v1/secretary", &st); !st.Enabled || subOf(st) || st.Session != on.Session {
		t.Fatalf("after the accounts went: %+v", st)
	}
}

func subOf(st SecretaryState) bool { return st.Subscription != nil && *st.Subscription }

// With API keys only the Secretary Bot turns on too (billed per token:
// the App says what it costs); the state says so (Billing key).
func TestSecretaryKeyOnly(t *testing.T) {
	e := newEnv(t)
	t.Cleanup(func() { keyOnly.Store(false) })
	keyOnly.Store(true)
	if _, err := e.sec.SetSecretary(context.Background(), SecretarySettings{Enabled: true, Agent: "fake"}); err != nil {
		t.Fatalf("API keys only: %v", err)
	}
	st := e.sec.Secretary()
	if !st.Enabled || st.Billing != BillingKey || !subOf(st) {
		t.Fatalf("key only: enabled %v billing %q subscription %v", st.Enabled, st.Billing, st.Subscription)
	}
}

func signalPoolChange(t *testing.T, h *team.Hub) {
	t.Helper()
	path := filepath.Join(h.Options().Home, "pool.changed")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func waitSubscription(t *testing.T, svc *Svc, want bool) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if st := svc.Secretary(); st.Subscription != nil && *st.Subscription == want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("subscription did not become %v", want)
}

func TestSecretarySubscriptionCache(t *testing.T) {
	e := newEnv(t)
	var requests atomic.Int32
	var down atomic.Bool
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if down.Load() {
			http.Error(w, "gateway offline", http.StatusServiceUnavailable)
			return
		}
		io.WriteString(w, `{"providers":[{"billing_kind":"plan","healthy_accounts":1}]}`)
	}))
	defer gateway.Close()
	e.sec.gatewayURL = gateway.URL
	waitSubscription(t, e.sec, true)
	for range 5 {
		e.sec.Secretary()
	}
	if got := requests.Load(); got != 1 {
		t.Fatalf("requests = %d, want one", got)
	}
	down.Store(true)
	if _, err := e.sec.SetSecretary(t.Context(), SecretarySettings{Enabled: true}); err == nil || !strings.Contains(err.Error(), "gateway subscription check failed") {
		t.Fatalf("enable while gateway down: %v", err)
	}
	if e.sec.Secretary().Enabled {
		t.Fatal("secretary was enabled")
	}
}

// A gateway that does not answer: describing the Bot does not wait on it
// and greys nothing (Subscription unknown); turning it on fails with a
// reason to try again, and does once the gateway answers.
func TestSecretaryGatewayDown(t *testing.T) {
	e := newEnv(t)
	release := make(chan struct{})
	var up atomic.Bool
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !up.Load() {
			select { // hangs past the check's timeout
			case <-release:
			case <-r.Context().Done():
			}
			return
		}
		io.WriteString(w, `{"providers":[{"billing_kind":"plan","healthy_accounts":1}]}`)
	}))
	defer gateway.Close()
	defer close(release)
	e.sec.gatewayURL = gateway.URL
	start := time.Now()
	st := e.sec.Secretary()
	if d := time.Since(start); d > time.Second {
		t.Fatalf("describing the Bot waited %s on the gateway", d)
	}
	if st.Subscription != nil {
		t.Fatalf("subscription %v before the gateway answered, want unknown", *st.Subscription)
	}
	var out map[string]any
	if code := e.putJSON(t, "/v1/secretary/settings", SecretarySettings{Enabled: true, Agent: "fake"}, &out); code != http.StatusServiceUnavailable {
		t.Fatalf("turning on with the gateway down: %d, want 503", code)
	}
	if e.sec.Secretary().Enabled {
		t.Fatal("turned on without the check")
	}
	up.Store(true)
	on := e.enableSecretary(t, SecretarySettings{})
	if !subOf(on) {
		t.Fatalf("after a good check: %+v", on.Subscription)
	}
}
