package store

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "paddock.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestMigrateReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	sec, _ := s.Secret()
	s.Close()
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.Version() != len(migrations) {
		t.Errorf("version %d", s.Version())
	}
	sec2, _ := s.Secret()
	if string(sec) != string(sec2) || len(sec) != 32 {
		t.Error("secret not kept")
	}
}

func TestConceptModel(t *testing.T) {
	s := open(t)
	p, err := s.ProjectFor("/repo/x")
	if err != nil || p.Name != "x" || p.Workspace != DefaultWorkspace {
		t.Fatalf("%+v %v", p, err)
	}
	p2, _ := s.ProjectFor("/repo/x")
	if p2.ID != p.ID {
		t.Error("project not reused")
	}
	team, err := s.CreateTeam(Team{Project: p.ID, Title: "do it", Template: "lead_workers"})
	if err != nil {
		t.Fatal(err)
	}
	if err := putRow(s, Session{ID: "lead", Team: team.ID, Role: "lead"}); err != nil {
		t.Fatal(err)
	}
	if err := putRow(s, Session{ID: "sub", Team: team.ID, Parent: "lead", Kind: KindSubagent}); err != nil {
		t.Fatal(err)
	}
	team, _ = s.UpdateTeam(team.ID, func(t *Team) { t.Lead = "lead" })
	if team.Lead != "lead" {
		t.Error("lead")
	}
	kids, _ := s.Children("lead")
	if len(kids) != 1 || kids[0].Kind != KindSubagent {
		t.Errorf("children %+v", kids)
	}
	all, _ := s.TeamSessions(team.ID)
	if len(all) != 2 {
		t.Errorf("team sessions %d", len(all))
	}
}

func TestTreeForkRewind(t *testing.T) {
	s := open(t)
	u1, _ := s.Append(Message{Session: "a", Role: "user", Content: []Block{{Type: "text", Text: "one"}}, Checkpoint: 1})
	a1, _ := s.Append(Message{Session: "a", Role: "assistant", Content: []Block{
		{Type: "thinking", Thinking: "hmm", Signature: "sig"}, {Type: "redacted_thinking", Data: "xx"},
		{Type: "reasoning", EncryptedContent: "enc"}, {Type: "text", Text: "ok"}}})
	u2, _ := s.Append(Message{Session: "a", Role: "user", Content: []Block{{Type: "text", Text: "two"}}, Checkpoint: 2})
	if u2.Parent != a1.ID || a1.Parent != u1.ID || u1.Parent != "" {
		t.Fatal("parents")
	}
	h, _ := s.History("a")
	if len(h) != 3 {
		t.Fatalf("history %d", len(h))
	}
	// Rewind to a1: u2 stays as an abandoned branch.
	if err := s.SetHead("a", a1.ID); err != nil {
		t.Fatal(err)
	}
	b2, _ := s.Append(Message{Session: "a", Role: "user", Content: []Block{{Type: "text", Text: "two again"}}})
	if b2.Parent != a1.ID {
		t.Error("new branch parent")
	}
	all, _ := s.Messages("a")
	if len(all) != 4 {
		t.Errorf("all messages %d", len(all))
	}
	h, _ = s.History("a")
	if len(h) != 3 || h[2].Text() != "two again" {
		t.Errorf("history after rewind %+v", h)
	}
	// Fork a1 into b, stripping vendor state.
	cp, err := s.CopyChain(a1.ID, "b", true)
	if err != nil || len(cp) != 2 || cp[0].Parent != "" || cp[1].Parent != cp[0].ID || cp[1].Origin != a1.ID {
		t.Fatalf("copy %+v %v", cp, err)
	}
	hb, _ := s.History("b")
	blocks := hb[1].Content
	if len(blocks) != 2 || blocks[0].Signature != "" || blocks[0].Thinking != "hmm" || blocks[1].Text != "ok" {
		t.Errorf("stripped %+v", blocks)
	}
	if err := s.SetHead("b", u1.ID); err == nil {
		t.Error("head set to another session's message")
	}
}

func TestBusAndDeliverables(t *testing.T) {
	s := open(t)
	m, err := s.Send(BusMessage{Team: "t", From: "a", To: ToAll, Text: "hi"}, []string{"b", "c"})
	if err != nil || m.ID == 0 {
		t.Fatal(err)
	}
	in, _ := s.Inbox("b", true)
	if len(in) != 1 || in[0].Text != "hi" {
		t.Fatalf("inbox %+v", in)
	}
	_ = s.MarkRead("b", []int64{m.ID})
	in, _ = s.Inbox("b", true)
	if len(in) != 0 {
		t.Error("still unread")
	}
	in, _ = s.Inbox("c", true)
	if len(in) != 1 {
		t.Error("c lost its copy")
	}
	e, _ := s.AddTeamEvent("t", "message", m)
	evs, _ := s.TeamEvents("t", 0)
	if len(evs) != 1 || evs[0].Seq != e.Seq {
		t.Errorf("events %+v", evs)
	}
	var back BusMessage
	_ = json.Unmarshal(evs[0].Data, &back)
	if back.Text != "hi" {
		t.Error("event data")
	}

	d, added, err := s.AddDeliverable(Deliverable{Team: "t", Session: "a", Path: "/w/shot.png", Kind: "image"}, Version{Hash: "h1", Source: "auto"})
	if err != nil || !added || d.Latest != 1 {
		t.Fatalf("%+v %v %v", d, added, err)
	}
	_, added, _ = s.AddDeliverable(Deliverable{Team: "t", Session: "a", Path: "/w/shot.png", Kind: "image"}, Version{Hash: "h1"})
	if added {
		t.Error("same hash added a version")
	}
	d, added, _ = s.AddDeliverable(Deliverable{Team: "t", Session: "a", Path: "/w/shot.png", Title: "Shot"}, Version{Hash: "h2", Source: "present"})
	if !added || d.Latest != 2 || d.Title != "Shot" || len(d.Versions) != 2 {
		t.Errorf("v2 %+v", d)
	}
	list, _ := s.Deliverables("t", "")
	if len(list) != 1 {
		t.Errorf("list %d", len(list))
	}
}

// Migration 18 gives an older message to another team's agent its
// sender's team, so both teams list it; a message inside a team, or to
// the person, is left as it was.
func TestBusFromTeamMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DROP INDEX bus_from_team`, `ALTER TABLE bus_messages DROP COLUMN from_team`, `PRAGMA user_version = 17`,
		`INSERT INTO sessions(id, team_id, kind, created, updated) VALUES('a', 't_a', 'agent', 'x', 'x'), ('a2', 't_a', 'agent', 'x', 'x'), ('b', 't_b', 'agent', 'x', 'x')`,
		`INSERT INTO bus_messages(team_id, from_id, to_id, text, created) VALUES('t_b', 'a', 'b', 'across', '2026-12-01T00:00:00Z'),
			('t_a', 'a', 'a2', 'inside', '2026-12-01T00:00:00Z'), ('t_a', 'a', 'you', 'to you', '2026-12-01T00:00:00Z')`,
	} {
		if _, err := s.db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	s.Close()
	if s, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	texts := func(team string) []string {
		ms, err := s.TeamMessages(team, 0)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range ms {
			out = append(out, m.Text)
		}
		return out
	}
	if got := texts("t_a"); len(got) != 3 {
		t.Errorf("sender's team lists %q, want all three", got)
	}
	if got := texts("t_b"); len(got) != 1 || got[0] != "across" {
		t.Errorf("recipient's team lists %q, want the one across", got)
	}
}
