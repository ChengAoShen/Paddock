package store

import (
	"database/sql"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// oldSuccessor is how the team layer found who took a handed-off
// session's work over before seats (internal/team successor, followed by
// ops.go, workflow Place, the delegated-approval walk): its parent once it
// is history, else a child that began as its hand-off.
func oldCurrent(t *testing.T, db *sql.DB, id string) string {
	t.Helper()
	seen := map[string]bool{}
	for !seen[id] {
		seen[id] = true
		var role, status, parent string
		if err := db.QueryRow(`SELECT role, status, parent_id FROM sessions WHERE id=?`, id).Scan(&role, &status, &parent); err != nil {
			return id
		}
		if status != StatusHandedOff && role != RoleHistory {
			return id
		}
		next := ""
		if role == RoleHistory && parent != "" {
			next = parent
		} else {
			_ = db.QueryRow(`SELECT id FROM sessions WHERE parent_id=? AND origin='handoff' ORDER BY created LIMIT 1`, id).Scan(&next)
		}
		if next == "" {
			return id
		}
		id = next
	}
	return id
}

func seedSessions(t *testing.T, s *Store, rows []Session) {
	t.Helper()
	for _, x := range rows {
		if _, err := s.UpdateSession(x.ID, func(y *Session) { *y = x }); err != nil {
			t.Fatal(err)
		}
	}
}

// rerun empties the seats and runs migration 15's backfill again, as on a
// database written before seats.
func rerun(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.db.Exec(`DELETE FROM seats; UPDATE sessions SET seat_id='';`); err != nil {
		t.Fatal(err)
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := backfillSeats(tx); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

// The backfill makes one seat of each hand-off chain, with the chain's end
// as its current: Current gives what the old successor walk gave, for
// every session. The Graph's rules, a once-only delegate's sleep and a
// review rule on one agent move onto the seat, its parent is its current's
// parent's seat (a stale parent pointing at history resolves).
func TestBackfillSeats(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	team, _ := s.CreateTeam(Team{ID: "t1", Settings: json.RawMessage(`{"roster":[{"agent":"codex"}],"reviews":[{"by":"advisor","rounds":2},{"of":"w1","by":"lead1","rounds":3}]}`)})
	seedSessions(t, s, []Session{
		// lead1 → lead2 → lead3 (history hangs below the one that took over)
		{ID: "lead1", Team: team.ID, Role: RoleHistory, Status: StatusHandedOff, Parent: "lead2", Origin: "team"},
		{ID: "lead2", Team: team.ID, Role: RoleHistory, Status: StatusHandedOff, Parent: "lead3", Origin: "handoff"},
		{ID: "lead3", Team: team.ID, Role: "lead", Origin: "handoff"},
		// a worker delegated once, handed off; its parent is the old lead
		{ID: "w1", Team: team.ID, Role: RoleHistory, Status: StatusHandedOff, Parent: "w2", Origin: "delegate_once", DelegatedBy: "lead1"},
		{ID: "w2", Team: team.ID, Role: "worker", Parent: "lead1", Origin: "handoff", DelegatedBy: "lead1"},
		// before 0.0.7: the old one kept its role, the new one is its child
		{ID: "old", Role: "lead", Status: StatusHandedOff, Origin: "team"},
		{ID: "new", Role: "lead", Parent: "old", Origin: "handoff"},
		// not handed off: a child that began as a hand-off is not followed
		{ID: "p", Role: "lead"},
		{ID: "c", Role: "lead", Parent: "p", Origin: "handoff"},
		{ID: "sub", Team: team.ID, Kind: KindSubagent, Parent: "w2", Status: "done"},
	})
	_ = s.PutKV("node/lead1", `{"reclaim":"keep","no_delegate":true}`)
	_ = s.PutKV("node/w2", `{"reclaim":"idle"}`)
	rerun(t, s)

	ids := []string{"lead1", "lead2", "lead3", "w1", "w2", "old", "new", "p", "c"}
	for _, id := range ids {
		if got, want := s.Current(id), oldCurrent(t, s.db, id); got != want {
			t.Errorf("Current(%s) = %s, the old walk %s", id, got, want)
		}
	}
	if s.Current("sub") != "sub" {
		t.Errorf("a sub-agent is its own current: %s", s.Current("sub"))
	}
	lead, _ := s.SeatOf("lead1")
	if x, _ := s.SeatOf("lead3"); x.ID != lead.ID || lead.Current != "lead3" || lead.Name != "" || lead.Role != "lead" {
		t.Errorf("lead seat %+v / %+v", lead, x)
	}
	if lead.Sleep != SleepKeep || !lead.NoDelegate {
		t.Errorf("the Graph's rules did not move onto the seat: %+v", lead)
	}
	w, _ := s.SeatOf("w2")
	if w.Parent != lead.ID {
		t.Errorf("worker's parent seat %s, want the lead's %s", w.Parent, lead.ID)
	}
	if w.Sleep != SleepIdle {
		t.Errorf("the current's Graph rule wins over the origin: %+v", w)
	}
	if w.Review == nil || w.Review.By != lead.ID || w.Review.Rounds != 3 {
		t.Errorf("review %+v", w.Review)
	}
	if v, err := s.GetKV("node/lead1"); err == nil {
		t.Errorf("kv node/ kept: %s", v)
	}
	tm, _ := s.Team(team.ID)
	var set map[string]json.RawMessage
	_ = json.Unmarshal(tm.Settings, &set)
	if string(set["reviews"]) != `[{"by":"advisor","rounds":2}]` || len(set["roster"]) == 0 {
		t.Errorf("team settings %s", tm.Settings)
	}
	if x, _ := s.Session("sub"); x.Seat != "" {
		t.Errorf("a sub-agent sits in no seat: %+v", x)
	}
}

// A hand-off puts the new session in the old one's seat: anything that
// held the old one's id finds the new one.
func TestSucceed(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "p.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	seedSessions(t, s, []Session{{ID: "a", Team: "t", Role: "lead"}, {ID: "w", Team: "t", Parent: "a", Role: "worker", DelegatedBy: "a"}})
	sa, _ := s.SeatOf("a")
	sw, _ := s.SeatOf("w")
	if sw.Parent != sa.ID {
		t.Fatalf("parent seat %+v", sw)
	}
	seedSessions(t, s, []Session{{ID: "b", Team: "t", Role: "lead", Origin: "handoff"}})
	if err := s.Succeed("a", "b"); err != nil {
		t.Fatal(err)
	}
	if s.Current("a") != "b" || s.Current("b") != "b" {
		t.Errorf("current %s %s", s.Current("a"), s.Current("b"))
	}
	seedSessions(t, s, []Session{{ID: "c", Team: "t", Role: "lead", Origin: "handoff"}})
	if err := s.Succeed("b", "c"); err != nil {
		t.Fatal(err)
	}
	if s.Current("a") != "c" {
		t.Errorf("after two hand-offs: %s", s.Current("a"))
	}
	var n int
	_ = s.db.QueryRow(`SELECT count(*) FROM seats`).Scan(&n)
	if n != 2 {
		t.Errorf("%d seats, want 2 (the new sessions' own went)", n)
	}
	x, _ := s.Session("a")
	if x.Status != StatusHandedOff || x.Role != RoleHistory || x.Parent != "b" {
		t.Errorf("old row %+v", x)
	}
	// purging the current sits the latest left
	if _, err := s.Purge([]string{"c"}); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Seat(sa.ID); st.Current != "b" {
		t.Errorf("after purge %+v", st)
	}
}

// PADDOCK_SEATS_DB=<a copy of a real paddock.db>: migrating it keeps every
// session's current as the old walk found it. The file is copied first.
func TestBackfillSeatsRealDB(t *testing.T) {
	src := os.Getenv("PADDOCK_SEATS_DB")
	if src == "" {
		t.Skip("PADDOCK_SEATS_DB not set")
	}
	path := filepath.Join(t.TempDir(), "p.db")
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := os.Create(path)
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	in.Close()
	out.Close()
	raw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	rows, _ := raw.Query(`SELECT id FROM sessions WHERE kind IN ('agent', 'advisor', '')`)
	var ids []string
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		want[id] = oldCurrent(t, raw, id)
	}
	var nodes int
	_ = raw.QueryRow(`SELECT count(*) FROM kv WHERE key LIKE 'node/%'`).Scan(&nodes)
	raw.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for id, w := range want {
		if got := s.Current(id); got != w {
			t.Errorf("Current(%s) = %s, the old walk %s", id, got, w)
		}
	}
	var seats, unseated, dangling int
	_ = s.db.QueryRow(`SELECT count(*) FROM seats`).Scan(&seats)
	_ = s.db.QueryRow(`SELECT count(*) FROM sessions WHERE kind IN ('agent','advisor') AND seat_id=''`).Scan(&unseated)
	_ = s.db.QueryRow(`SELECT count(*) FROM seats WHERE current NOT IN (SELECT id FROM sessions)`).Scan(&dangling)
	t.Logf("%d sessions, %d seats, %d node rules moved, version %d", len(ids), seats, nodes, s.Version())
	if unseated != 0 || dangling != 0 {
		t.Errorf("unseated %d, dangling %d", unseated, dangling)
	}
}
