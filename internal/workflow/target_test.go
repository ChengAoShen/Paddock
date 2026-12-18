package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/planner"
	"paddock/internal/store"
)

func (f *fakeRT) treeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.trees
}

// An event with an agent that is there goes to that conversation: no new
// team.
func TestDispatchEventToExistingAgent(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	seat, _ := rt.NewTree(context.Background(), TreeSpec{Goal: "first"})
	before := rt.treeCount()
	d, err := e.DispatchEvent(context.Background(), store.Deadline{ID: "ev_1", Title: "Weekly slides", Description: "Make the slides", SessionID: seat.Session})
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the prompt", 3*time.Second, func() bool {
		for _, p := range rt.promptsOf(seat.Session) {
			if strings.Contains(p, "Make the slides") {
				return true
			}
		}
		return false
	})
	if rt.treeCount() != before {
		t.Fatalf("a new team was started: %d trees, want %d", rt.treeCount(), before)
	}
	if r := runStatus(t, e, d.RunID); r.Kind != KindPlace {
		t.Fatalf("run kind %q, want place", r.Kind)
	}
}

// A gone target fails with 「目标 Agent 已不存在」 and starts nothing.
func TestDispatchEventTargetGone(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	_, err := e.DispatchEvent(context.Background(), store.Deadline{ID: "ev_1", Title: "x", SessionID: "s-gone", ProjectID: "p1"})
	if !errors.Is(err, store.ErrTargetGone) {
		t.Fatalf("err = %v, want ErrTargetGone", err)
	}
	if rt.treeCount() != 0 {
		t.Fatal("fell back to a new agent")
	}
}

// A rule whose agent is gone records 「目标 Agent 已不存在」 and starts no
// team.
func TestRuleTargetGone(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	seat, _ := rt.NewTree(context.Background(), TreeSpec{Goal: "first"})
	r, err := e.SaveRule(AutoRule{When: When{Kind: WhenSchedule, Cron: "0 9 * * *"}, Where: Where{Place: seat.Session}, What: What{Text: "Morning check."}})
	if err != nil {
		t.Fatal(err)
	}
	rt.mu.Lock()
	delete(rt.team, seat.Session)
	rt.mu.Unlock()
	if _, err := e.RunRule(r.ID, nil); !errors.Is(err, store.ErrTargetGone) {
		t.Fatalf("err = %v", err)
	}
	got, _ := e.RuleByID(r.ID)
	if got.LastError != "目标 Agent 已不存在" {
		t.Fatalf("last error %q", got.LastError)
	}
	if rt.treeCount() != 1 {
		t.Fatalf("trees = %d, want 1 (only the first)", rt.treeCount())
	}
}

// A rule saved before 0.0.21 (no place) still starts a new team.
func TestOldRuleStillStartsTeam(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	var r AutoRule
	if err := json.Unmarshal([]byte(`{"name":"old","when":{"kind":"schedule","cron":"0 9 * * *","tz":"Asia/Shanghai"},"where":{"workflow":"single","dir":"/tmp"},"what":{"do":"task","text":"Do it"}}`), &r); err != nil {
		t.Fatal(err)
	}
	r, err := e.SaveRule(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.RunRule(r.ID, nil); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "a new team", 3*time.Second, func() bool { return rt.treeCount() == 1 })
}

// The runner fires a due event once, through the engine, to the agent
// that is there; a not-yet-due one waits; a gone target fails it.
func TestRunnerFiresDueEventsOnce(t *testing.T) {
	rt := newFakeRT()
	e := openTest(t, rt, nil)
	defer e.Close()
	s, err := store.Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seat, _ := rt.NewTree(context.Background(), TreeSpec{Goal: "first"})
	now := time.Now().UTC()
	due, _ := s.CreateDeadline(store.Deadline{Title: "Due", Description: "Ship the report", StartPolicy: store.StartNow, SessionID: seat.Session, DeadlineAt: now.Add(time.Hour)})
	later, _ := s.CreateDeadline(store.Deadline{Title: "Later", SessionID: seat.Session, DeadlineAt: now.Add(72 * time.Hour)})
	gone, _ := s.CreateDeadline(store.Deadline{Title: "Gone", StartPolicy: store.StartNow, SessionID: "s-gone", DeadlineAt: now.Add(time.Hour)})

	r := planner.NewRunner(planner.RunnerOptions{Store: s, Dispatch: e.DispatchEvent, RunState: e.EventRunState})
	fired := r.Tick(context.Background())
	if len(fired) != 2 {
		t.Fatalf("fired %v, want the due one and the gone one", fired)
	}
	if again := r.Tick(context.Background()); len(again) != 0 {
		t.Fatalf("fired again: %v", again)
	}
	got, _ := s.Deadline(due.ID)
	if (got.Status != store.DeadlineRunning && got.Status != store.DeadlineDone) || got.RunID == "" || got.FiredAt.IsZero() {
		t.Fatalf("due event: %+v", got)
	}
	if got, _ := s.Deadline(later.ID); got.Status != store.DeadlinePending {
		t.Fatalf("later event fired: %+v", got)
	}
	g, _ := s.Deadline(gone.ID)
	if g.Status != store.DeadlineFailed || g.Error != "目标 Agent 已不存在" {
		t.Fatalf("gone event: %+v", g)
	}
	if rt.treeCount() != 1 {
		t.Fatalf("trees = %d: an event started a new team", rt.treeCount())
	}
	// Its run ends: the event is done (no review stage since 0.0.23).
	waitUntil(t, "the event done", 5*time.Second, func() bool {
		r.Tick(context.Background())
		ev, _ := s.Deadline(due.ID)
		return ev.Status == store.DeadlineDone || ev.Status == store.DeadlineFailed
	})
}
