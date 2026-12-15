package store

import (
	"database/sql"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"paddock/internal/agents"
)

// An agentd session's status is agentd's (docs/DESIGN-代码结构.md 六): the
// row keeps none, ConvFilter.Live gives it. Filtering by
// agents.ProcessesOf(state) lists exactly the rows StateOf reads as that
// state, whatever the row would have said itself.
func TestConvFilterStateMatchesAgents(t *testing.T) {
	s := open(t)
	ids := map[string]string{} // raw status → session id
	live := map[string]string{}
	for i, raw := range agents.Processes() {
		id := "s" + string(rune('a'+i))
		ids[raw] = id
		// what an install before migration 13 would have tried to keep: a
		// stale "running" never reaches the row
		if err := putRow(s, Session{ID: id, Agent: "fake", Title: id, Status: agents.ProcRunning}); err != nil {
			t.Fatal(err)
		}
		if raw == agents.ProcHandedOff {
			_, _ = s.UpdateSession(id, func(x *Session) { x.Status = StatusHandedOff })
		}
		live[id] = raw
	}
	list := func(states []string) []string {
		t.Helper()
		pg, err := s.ListConversations(ConvFilter{State: states, Status: "all", Live: live, Absent: agents.ProcExited})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range pg.Conversations {
			out = append(out, r.ID)
		}
		sort.Strings(out)
		return out
	}
	for raw, id := range ids {
		if raw == "" {
			continue // an empty filter value is dropped: no filter
		}
		if got := list([]string{raw}); strings.Join(got, ",") != id {
			t.Errorf("State=[%q] lists %v, want %s", raw, got, id)
		}
	}
	for _, st := range []agents.State{agents.Starting, agents.Running, agents.NeedsYou, agents.Idle, agents.Done, agents.Error, agents.Stopped} {
		var want, filter []string
		for _, raw := range agents.ProcessesOf(st) {
			if raw == "" {
				continue
			}
			filter = append(filter, raw)
			want = append(want, ids[raw])
		}
		if len(filter) == 0 {
			continue
		}
		sort.Strings(want)
		if got := list(filter); strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("%s: State=%v lists %v, want %v", st, filter, got, want)
		}
	}
	// the rows show agentd's status, never a stored one
	pg, err := s.ListConversations(ConvFilter{Status: "all", Live: live, Absent: agents.ProcExited})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range pg.Conversations {
		if r.Status != live[r.ID] {
			t.Errorf("%s shows %q, agentd says %q", r.ID, r.Status, live[r.ID])
		}
	}
}

// A session agentd does not know (its files gone) is Absent, and a
// sub-agent keeps its own status whatever agentd says.
func TestConvLiveAbsentAndOwn(t *testing.T) {
	s := open(t)
	_ = putRow(s, Session{ID: "gone", Agent: "fake"})
	_ = putRow(s, Session{ID: "p", Agent: "fake"})
	_ = putRow(s, Session{ID: "p:t1", Kind: KindSubagent, Parent: "p", Status: "done"})
	live := map[string]string{"p": agents.ProcRunning, "p:t1": agents.ProcRunning}
	got := map[string]string{}
	pg, err := s.ListConversations(ConvFilter{Status: "all", Kind: "all", Live: live, Absent: agents.ProcExited})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range pg.Conversations {
		got[r.ID] = r.Status
	}
	if got["gone"] != "exited" || got["p"] != "running" || got["p:t1"] != "done" {
		t.Fatalf("%v", got)
	}
	ids := func(states ...string) string {
		pg, _ := s.ListConversations(ConvFilter{Status: "all", Kind: "all", State: states, Live: live, Absent: agents.ProcExited})
		var out []string
		for _, r := range pg.Conversations {
			out = append(out, r.ID)
		}
		sort.Strings(out)
		return strings.Join(out, ",")
	}
	if g := ids("exited"); g != "gone" {
		t.Errorf("exited: %s", g)
	}
	if g := ids("running"); g != "p" {
		t.Errorf("running: %s", g)
	}
	if g := ids("done", "exited"); g != "gone,p:t1" {
		t.Errorf("done,exited: %s", g)
	}
	// no agentd known at all: every agentd row is absent
	pg, _ = s.ListConversations(ConvFilter{Status: "all", State: []string{"exited"}, Live: map[string]string{}, Absent: agents.ProcExited})
	if len(pg.Conversations) != 2 {
		t.Errorf("absent with nothing known: %+v", pg.Conversations)
	}
}

// Migration 13 drops the program statuses an install stored for agentd
// sessions (the shapes of a real 0.0.21 database: agents stopped, error,
// idle, running; handed-off members; sub-agents done, error, stopped,
// running; an advisor, a secretary, a side thread; an import) and keeps
// those the team layer owns.
func TestMigrationDropsAgentdStatus(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		if _, err := db.Exec(migrations[i]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`PRAGMA user_version = 12`); err != nil {
		t.Fatal(err)
	}
	rows := []struct{ id, kind, status, want string }{
		{"a1", "agent", "stopped", ""},
		{"a2", "agent", "error", ""},
		{"a3", "agent", "idle", ""},
		{"a4", "agent", "running", ""},
		{"a5", "agent", "exited", ""},
		{"a6", "agent", "handed_off", "handed_off"},
		{"a7", "agent", "imported", "imported"},
		{"a8", "agent", "", ""},
		{"s1", "subagent", "done", "done"},
		{"s2", "subagent", "error", "error"},
		{"s3", "subagent", "stopped", "stopped"},
		{"s4", "subagent", "running", "running"},
		{"v1", "advisor", "stopped", ""},
		{"c1", "secretary", "running", ""},
		{"d1", "side", "idle", ""},
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO sessions(id, kind, status, title, created, updated) VALUES(?, ?, ?, 'kept', '2026-01-01T00:00:00Z', '2026-01-02T00:00:00Z')`, r.id, r.kind, r.status); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Version() != len(migrations) {
		t.Fatalf("version %d", s.Version())
	}
	for _, r := range rows {
		x, err := s.Session(r.id)
		if err != nil {
			t.Fatal(err)
		}
		if x.Status != r.want {
			t.Errorf("%s %s %q → %q, want %q", r.id, r.kind, r.status, x.Status, r.want)
		}
		if x.Title != "kept" || x.Updated.Format("2006-01-02") != "2026-01-02" {
			t.Errorf("%s: other fields changed: %+v", r.id, x)
		}
	}
}
