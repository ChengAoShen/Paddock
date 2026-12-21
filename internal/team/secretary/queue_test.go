package secretary

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// confirmItems are the proposals waiting in the approval queue, by id.
func confirmItems(e *env) map[string]QueuedProposal {
	out := map[string]QueuedProposal{}
	for _, a := range e.m.HumanApprovals() {
		if a.Type != agentd.ApprovalConfirm {
			continue
		}
		var p QueuedProposal
		_ = json.Unmarshal(a.Proposal, &p)
		out[a.ID] = p
	}
	return out
}

// The three lists of before move into the one queue once, and wait there
// as confirm items carrying the whole proposal.
func TestProposalsMigrateOnce(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	put := func(key string, v any) {
		b, _ := json.Marshal(v)
		if err := e.h.Store().PutKV(key, string(b)); err != nil {
			t.Fatal(err)
		}
	}
	_ = e.h.Store().DeleteKV(proposalsMigratedKey)
	_ = e.h.Store().DeleteKV(proposalsKey)
	put(legacyRuleProposals, []ApprovalRuleProposal{{ID: "rp_old", Decision: "allow", Pattern: "go test *", Created: now}})
	put(legacyPlanProposals, []PlanProposal{{ID: "pp_old", Op: PlanCreate, Kind: PlanEvent, Title: "Slides", Created: now}})
	put(legacyWorkProposals, []WorkProposal{{ID: "wp_old", Kind: WorkRetry, Steps: []WorkStep{{Action: StepRetry, Session: "s", Target: "w"}}, Created: now}})
	e.sec.migrateProposals()
	e.sec.syncProposals()
	all := e.sec.allProposals()
	if len(all) != 3 {
		t.Fatalf("migrated: %+v", all)
	}
	for _, k := range []string{legacyRuleProposals, legacyPlanProposals, legacyWorkProposals} {
		if _, err := e.h.Store().GetKV(k); err == nil {
			t.Errorf("%s left behind", k)
		}
	}
	items := confirmItems(e)
	for _, id := range []string{"proposal-rule-rp_old", "proposal-plan-pp_old", "proposal-work-wp_old"} {
		p, ok := items[id]
		if !ok || p.WhoApproves != WhoApprovesPerson || p.ProposedBy != ProposedBySecretary {
			t.Errorf("%s in the queue: %+v", id, p)
		}
	}
	// Once: an old list written again later is not read again.
	put(legacyRuleProposals, []ApprovalRuleProposal{{ID: "rp_late", Decision: "allow", Pattern: "make", Created: now}})
	e.sec.migrateProposals()
	if len(e.sec.allProposals()) != 3 {
		t.Fatal("migrated twice")
	}
	// The views over the one list still read as before (older Apps).
	if st := e.sec.Secretary(); len(st.Proposals) != 1 || len(st.PlanProposals) != 1 || len(st.WorkProposals) != 1 {
		t.Fatalf("state: %+v", st)
	}
}

// A work proposal is answered in the queue; a stale confirm keeps the item,
// and the item then says why (its proposal is marked stale).
func TestWorkProposalInQueue(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	sec := e.enableSecretary(t, SecretarySettings{}).Session
	e.call(t, sec, "session_summary", map[string]string{"session": w.ID})
	if r := e.call(t, sec, "propose_work", work("quota", map[string]any{"action": "retry", "session": w.ID, "text": "go on"})); r.IsError {
		t.Fatal(r.Content[0].Text)
	}
	p := e.sec.Secretary().WorkProposals[0]
	id := (QueuedProposal{ID: p.ID, Type: ProposalWork}).ItemID()
	if _, ok := confirmItems(e)[id]; !ok {
		t.Fatalf("not in the queue: %+v", confirmItems(e))
	}
	e.h.Store().UpdateSession(w.ID, func(x *store.Session) { x.ReportStatus = "failed" })
	if err := e.m.AnswerWith(context.Background(), id, agentd.AnswerRequest{Decision: "confirm"}); err == nil {
		t.Fatal("a stale proposal went through")
	}
	q, ok := confirmItems(e)[id]
	if !ok || q.Work == nil || !q.Work.Stale || !strings.Contains(q.Work.Error, "moved on") {
		t.Fatalf("the stale item: %+v", q)
	}
	if err := e.m.AnswerWith(context.Background(), id, agentd.AnswerRequest{Decision: "dismiss"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := confirmItems(e)[id]; ok || len(e.sec.Secretary().WorkProposals) != 0 {
		t.Fatal("dismissed but still waiting")
	}
}

// A proposal 0.0.23 stored, one of its propose_delegate tool, still
// waits in the queue and confirms: propose_work writes the same kinds.
func TestOldWorkProposalConfirms(t *testing.T) {
	e := newEnv(t)
	w := e.worker(t)
	e.enableSecretary(t, SecretarySettings{})
	step := WorkStep{Action: StepDelegate, Session: w.ID, Target: "w", Text: "add the tests"}
	step.Print = e.sec.controlPrint(step)
	old, _ := json.Marshal([]map[string]any{{"id": "wp_old", "type": ProposalWork, "proposed_by": ProposedBySecretary, "who_approves": WhoApprovesPerson,
		"created": time.Now().UTC(), "work": map[string]any{"id": "wp_old", "kind": "delegate", "steps": []WorkStep{step}, "reason": "it knows the code", "created": time.Now().UTC()}}})
	if err := e.h.Store().PutKV(proposalsKey, string(old)); err != nil {
		t.Fatal(err)
	}
	e.sec.syncProposals()
	id := (QueuedProposal{ID: "wp_old", Type: ProposalWork}).ItemID()
	if q, ok := confirmItems(e)[id]; !ok || q.Work == nil || q.Work.Kind != StepDelegate {
		t.Fatalf("the old proposal in the queue: %+v", confirmItems(e))
	}
	if err := e.m.AnswerWith(context.Background(), id, agentd.AnswerRequest{Decision: "confirm"}); err != nil {
		t.Fatal(err)
	}
	if l := e.sec.lastHandled(); l == nil || !strings.Contains(l.Outcome, "done: delegate") {
		t.Fatalf("confirmed: %+v", l)
	}
}

// The person's own quick card is a proposal in the same queue: queued
// alone it waits; with confirm it is applied on the Hub at once.
func TestQuickProposal(t *testing.T) {
	e := newEnv(t)
	at := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Minute)
	payload, _ := json.Marshal(store.Deadline{Title: "Ship the login page", DeadlineAt: at, StartPolicy: "when_quota"})
	plan := &PlanProposal{Op: PlanCreate, Kind: PlanEvent, Title: "Ship the login page", At: at, Payload: payload}
	var out map[string]string
	e.post(t, "/v1/proposals", QuickProposal{Plan: plan}, &out)
	q, ok := confirmItems(e)[out["item"]]
	if !ok || q.ProposedBy != ProposedByPersonQuick || q.Plan == nil {
		t.Fatalf("queued: %v %+v", out, confirmItems(e))
	}
	if evs, _ := e.h.Store().Deadlines(store.DeadlineFilter{}); len(evs) != 0 {
		t.Fatal("written before the confirm")
	}
	if err := e.m.AnswerWith(context.Background(), out["item"], agentd.AnswerRequest{Decision: "confirm"}); err != nil {
		t.Fatal(err)
	}
	if evs, _ := e.h.Store().Deadlines(store.DeadlineFilter{}); len(evs) != 1 || evs[0].Title != "Ship the login page" {
		t.Fatalf("events %+v", evs)
	}
	// With confirm, at once; nothing waits after.
	e.post(t, "/v1/proposals", QuickProposal{Plan: plan, Confirm: true}, &out)
	if evs, _ := e.h.Store().Deadlines(store.DeadlineFilter{}); len(evs) != 2 || len(confirmItems(e)) != 0 {
		t.Fatalf("confirmed at once: %+v", confirmItems(e))
	}
	// The person's own card is no news for the Secretary.
	if l := e.sec.lastHandled(); l != nil {
		t.Fatalf("told the Secretary: %+v", l)
	}
	// Only a create of an event or a rule.
	if code, _ := e.postStatus(t, "/v1/proposals", QuickProposal{Plan: &PlanProposal{Op: PlanDelete, Kind: PlanEvent, Title: "x", Payload: payload}}); code != 400 {
		t.Fatalf("a quick delete: %d", code)
	}
}

// A Hub upgraded with no proposals keeps an empty queue: GET /v1/proposals
// answers [], never null (the first 0.0.22 run stored "null").
func TestProposalsEmptyIsAList(t *testing.T) {
	e := newEnv(t)
	_ = e.h.Store().DeleteKV(proposalsMigratedKey)
	_ = e.h.Store().DeleteKV(proposalsKey)
	e.sec.migrateProposals()
	if v, _ := e.h.Store().GetKV(proposalsKey); v != "[]" {
		t.Fatalf("stored after an empty migration: %q", v)
	}
	if err := e.h.Store().PutKV(proposalsKey, "null"); err != nil {
		t.Fatal(err)
	}
	if got := e.sec.allProposals(); got == nil {
		t.Fatal("a stored null reads as nil, served as null")
	}
	b, _ := json.Marshal(e.sec.allProposals())
	if string(b) != "[]" {
		t.Fatalf("served: %s", b)
	}
}
