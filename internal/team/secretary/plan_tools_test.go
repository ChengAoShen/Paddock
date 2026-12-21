package secretary

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/store"
)

// memRules is an in-memory AutoRules (the workflow engine's, in tests).
type memRules struct {
	mu    sync.Mutex
	n     int
	rules map[string]map[string]any
}

func (m *memRules) Rules() ([]json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []json.RawMessage
	for _, r := range m.rules {
		b, _ := json.Marshal(r)
		out = append(out, b)
	}
	return out, nil
}

func (m *memRules) Rule(id string) (json.RawMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.rules[id]
	if !ok {
		return nil, store.ErrNotFound
	}
	return json.Marshal(r)
}

func (m *memRules) CheckRule(raw json.RawMessage) error {
	var r ruleView
	if err := json.Unmarshal(raw, &r); err != nil {
		return err
	}
	if r.When.Kind == "schedule" && strings.TrimSpace(r.When.Cron) == "" {
		return errors.New("give a cron expression")
	}
	if strings.TrimSpace(r.What.Text) == "" {
		return errors.New("say what to do")
	}
	return nil
}

func (m *memRules) SaveRule(raw json.RawMessage) (json.RawMessage, error) {
	if err := m.CheckRule(raw); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var r map[string]any
	_ = json.Unmarshal(raw, &r)
	if r["id"] == nil || r["id"] == "" {
		m.n++
		r["id"] = fmt.Sprintf("rul_%d", m.n)
	}
	m.rules[r["id"].(string)] = r
	return json.Marshal(r)
}

func (m *memRules) DeleteRule(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rules, id)
	return nil
}

func (m *memRules) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.rules)
}

func TestTimeZoneSetting(t *testing.T) {
	e := newEnv(t)
	var got struct {
		TZ string `json:"tz"`
	}
	if code := e.putJSON(t, "/v1/settings/timezone", map[string]any{"tz": ""}, nil); code != 400 {
		t.Fatalf("empty zone saved: %d", code)
	}
	if code := e.putJSON(t, "/v1/settings/timezone", map[string]any{"tz": "Mars/Base"}, nil); code != 400 {
		t.Fatalf("unknown zone saved: %d", code)
	}
	// Two devices in different zones: the first sets it, the second gets
	// the same 我的时区.
	e.putJSON(t, "/v1/settings/timezone", map[string]any{"tz": "Asia/Shanghai", "if_unset": true}, &got)
	if got.TZ != "Asia/Shanghai" {
		t.Fatalf("first device: %q", got.TZ)
	}
	e.putJSON(t, "/v1/settings/timezone", map[string]any{"tz": "America/New_York", "if_unset": true}, &got)
	if got.TZ != "Asia/Shanghai" {
		t.Fatalf("second device changed it: %q", got.TZ)
	}
	// Settings changes it.
	e.putJSON(t, "/v1/settings/timezone", map[string]any{"tz": "Europe/Berlin"}, &got)
	e.get(t, "/v1/settings/timezone", &got)
	if got.TZ != "Europe/Berlin" {
		t.Fatalf("after Settings: %q", got.TZ)
	}
}

func TestSecretaryPlanProposals(t *testing.T) {
	e := newEnv(t)
	rules := &memRules{rules: map[string]map[string]any{}}
	e.sec.SetAutoRules(rules)
	if _, err := e.h.SetTimeZone("Asia/Shanghai", false); err != nil {
		t.Fatal(err)
	}
	st := e.enableSecretary(t, SecretarySettings{})
	sec := st.Session
	w := e.worker(t)
	mustCall := func(tool string, args any) {
		t.Helper()
		if r := e.call(t, sec, tool, args); r.IsError {
			t.Fatalf("%s: %s", tool, r.Content[0].Text)
		}
	}
	events := func() []store.Deadline {
		list, _ := e.h.Store().Deadlines(store.DeadlineFilter{})
		return list
	}
	decide := func(id string, accept bool) int {
		code, _ := e.postStatus(t, "/v1/secretary/plan-proposals/"+id, map[string]bool{"accept": accept})
		return code
	}

	// A proposal writes nothing; its time is in 我的时区.
	mustCall("propose_plan", map[string]any{"op": "create", "kind": "event", "title": "Weekly slides", "deadline": "2026-12-20 18:00", "agent": w.ID, "reason": "asked"})
	e.get(t, "/v1/secretary", &st)
	if len(st.PlanProposals) != 1 || len(events()) != 0 {
		t.Fatalf("proposals %+v, events %+v", st.PlanProposals, events())
	}
	p := st.PlanProposals[0]
	if p.TZ != "Asia/Shanghai" || !p.At.Equal(time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)) || p.AgentID != w.ID {
		t.Fatalf("card: %+v", p)
	}
	// Cancel drops it.
	if code := decide(p.ID, false); code != 200 {
		t.Fatalf("cancel: %d", code)
	}
	e.get(t, "/v1/secretary", &st)
	if len(st.PlanProposals) != 0 || len(events()) != 0 {
		t.Fatal("cancel wrote or kept the card")
	}

	// Confirm writes it, with the target agent.
	mustCall("propose_plan", map[string]any{"op": "create", "kind": "event", "title": "Weekly slides", "deadline": "2026-12-20 18:00", "agent": w.ID, "reason": "asked"})
	e.get(t, "/v1/secretary", &st)
	if code := decide(st.PlanProposals[0].ID, true); code != 200 {
		t.Fatalf("confirm: %d", code)
	}
	evs := events()
	if len(evs) != 1 || evs[0].SessionID != w.ID || evs[0].Title != "Weekly slides" {
		t.Fatalf("confirmed: %+v", evs)
	}
	ev := evs[0]

	// A change proposed, then the plan edited by the person: the confirm
	// is refused and the card stays, marked stale.
	mustCall("propose_plan", map[string]any{"op": "change", "kind": "event", "id": ev.ID, "title": "Monthly slides", "reason": "monthly now"})
	e.get(t, "/v1/secretary", &st)
	if len(st.PlanProposals) != 1 || len(st.PlanProposals[0].Changes) == 0 {
		t.Fatalf("change card: %+v", st.PlanProposals)
	}
	if _, err := e.h.Store().UpdateDeadline(ev.ID, func(x *store.Deadline) { x.Description = "edited by hand" }); err != nil {
		t.Fatal(err)
	}
	if code := decide(st.PlanProposals[0].ID, true); code != 409 {
		t.Fatalf("stale confirm: %d", code)
	}
	e.get(t, "/v1/secretary", &st)
	if got, _ := e.h.Store().Deadline(ev.ID); got.Title != "Weekly slides" || len(st.PlanProposals) != 1 || !st.PlanProposals[0].Stale {
		t.Fatalf("stale confirm wrote %+v / card %+v", got, st.PlanProposals)
	}
	decide(st.PlanProposals[0].ID, false)

	// Delete only on confirm.
	mustCall("propose_plan", map[string]any{"op": "delete", "kind": "event", "id": ev.ID, "reason": "done"})
	if len(events()) != 1 {
		t.Fatal("deleted before the confirm")
	}
	e.get(t, "/v1/secretary", &st)
	decide(st.PlanProposals[0].ID, true)
	if len(events()) != 0 {
		t.Fatal("not deleted on confirm")
	}

	// A rule: 我的时区 by default, written only on confirm.
	mustCall("propose_plan", map[string]any{"op": "create", "kind": "rule", "text": "Check CI", "cron": "0 9 * * 1-5", "agent": w.ID, "reason": "daily"})
	e.get(t, "/v1/secretary", &st)
	if rules.count() != 0 || st.PlanProposals[0].TZ != "Asia/Shanghai" || st.PlanProposals[0].Cron != "0 9 * * 1-5" {
		t.Fatalf("rule card %+v, rules %d", st.PlanProposals, rules.count())
	}
	decide(st.PlanProposals[0].ID, true)
	if rules.count() != 1 {
		t.Fatal("rule not saved on confirm")
	}
	// 我的时区 changes: the rule keeps its zone.
	_, _ = e.h.SetTimeZone("Europe/Berlin", false)
	raws, _ := rules.Rules()
	var r ruleView
	_ = json.Unmarshal(raws[0], &r)
	if r.When.TZ != "Asia/Shanghai" || r.Where.Place != w.ID {
		t.Fatalf("rule: %+v", r)
	}

	// The target agent deleted after the proposal: the confirm is refused.
	mustCall("propose_plan", map[string]any{"op": "create", "kind": "event", "title": "Late", "deadline": "2026-12-21 18:00", "agent": w.ID, "reason": "x"})
	if _, err := e.h.Delete(context.Background(), w.ID, false); err != nil {
		t.Fatal(err)
	}
	e.get(t, "/v1/secretary", &st)
	if code := decide(st.PlanProposals[0].ID, true); code != 409 || len(events()) != 0 {
		t.Fatalf("gone target confirmed: %d %+v", code, events())
	}
	e.get(t, "/v1/secretary", &st)
	if !strings.Contains(st.PlanProposals[0].Error, "目标 Agent 已不存在") {
		t.Fatalf("card error: %+v", st.PlanProposals[0])
	}
}
