package team

import (
	"testing"

	"paddock/internal/store"
)

// After a hand-off everything that kept the old agent's id finds the new
// one through its seat: a report to whoever gave the task (rec.By, the
// parent), the merge target, a review rule on it or by it, the Graph's
// rules on it.
func TestSeatFollowsHandoff(t *testing.T) {
	e := newEnv(t)
	db := e.h.db
	tm, err := db.CreateTeam(store.Team{Lead: "lead1"})
	if err != nil {
		t.Fatal(err)
	}
	put := func(x store.Session) store.Session {
		t.Helper()
		y, err := db.UpdateSession(x.ID, func(y *store.Session) { *y = x })
		if err != nil {
			t.Fatal(err)
		}
		return y
	}
	lead1 := put(store.Session{ID: "lead1", Team: tm.ID, Role: "lead", Kind: store.KindAgent})
	w := put(store.Session{ID: "w", Team: tm.ID, Parent: "lead1", Role: "worker", Kind: store.KindAgent, DelegatedBy: "lead1", Origin: "delegate"})
	rev := put(store.Session{ID: "rev1", Team: tm.ID, Parent: "lead1", Role: "reviewer", Kind: store.KindAgent})
	if err := e.h.PutRule(tm.ID, ReviewRule{Of: w.ID, By: rev.ID, Rounds: 2}); err != nil {
		t.Fatal(err)
	}
	e.h.putSeatSettings(lead1.ID, seatSettings{Reclaim: ReclaimKeep, NoDelegate: true})

	// the lead and the reviewer are handed off
	put(store.Session{ID: "lead2", Team: tm.ID, Role: "lead", Kind: store.KindAgent, Origin: "handoff"})
	e.h.succeed(lead1, "lead2")
	put(store.Session{ID: "rev2", Team: tm.ID, Parent: "lead2", Role: "reviewer", Kind: store.KindAgent, Origin: "handoff"})
	rev, _ = db.Session("rev1")
	e.h.succeed(rev, "rev2")

	if got := e.h.Current("lead1"); got != "lead2" {
		t.Errorf("Current(lead1) = %s", got)
	}
	w, _ = db.Session("w")
	if got := e.h.reportTo(w, &store.Delegation{By: "lead1"}); got != "lead2" {
		t.Errorf("report goes to %s, want the lead there now", got)
	}
	if got := e.h.Above(w); got != "lead2" {
		t.Errorf("Above(w) = %s", got)
	}
	if err := e.h.Closed("lead1"); err == nil {
		t.Error("the old lead is not closed")
	}
	rules := e.h.ReviewRules(tm.ID)
	if len(rules) != 1 || rules[0].Of != "w" || rules[0].By != "rev2" {
		t.Errorf("rules %+v", rules)
	}
	if r := e.h.seatSettingsOf("lead2"); r.Reclaim != ReclaimKeep || !r.NoDelegate {
		t.Errorf("the Graph's rules did not stay with the seat: %+v", r)
	}
	if tm, _ := db.Team(tm.ID); tm.Lead != "lead2" {
		t.Errorf("team lead %s", tm.Lead)
	}
}

func TestSeatRoutes(t *testing.T) {
	e := newEnv(t)
	tm, _ := e.h.db.CreateTeam(store.Team{})
	x, err := e.h.db.UpdateSession("a", func(y *store.Session) { y.Team, y.Role, y.Name = tm.ID, "lead", "Ann" })
	if err != nil || x.Seat == "" {
		t.Fatalf("%+v %v", x, err)
	}
	var seats []store.Seat
	e.get(t, "/v1/teams/"+tm.ID+"/seats", &seats)
	if len(seats) != 1 || seats[0].ID != x.Seat || seats[0].Current != "a" || seats[0].Name != "Ann" || seats[0].Role != "lead" {
		t.Errorf("seats %+v", seats)
	}
	var one store.Seat
	e.get(t, "/v1/seats/a", &one)
	if one.ID != x.Seat {
		t.Errorf("seat of a %+v", one)
	}
}
