package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func text(s string) []Block { return []Block{{Type: "text", Text: s}} }

func TestConversationSearchAndFilters(t *testing.T) {
	s := open(t)
	p, _ := s.ProjectFor("/repo/alpha")
	q, _ := s.ProjectFor("/repo/beta")
	task, _ := s.CreateTask(Task{Project: p.ID, Title: "ship the parser"})
	team, _ := s.CreateTeam(Team{Task: task.ID})
	s.PutSession(Session{ID: "a", Team: team.ID, Agent: "claude", Model: "opus", Title: "lead work"})
	s.PutSession(Session{ID: "b", Agent: "codex", Repo: "/repo/beta", Device: "box", Title: "other"})
	s.PutSession(Session{ID: "sub", Parent: "a", Kind: KindSubagent, Agent: "claude"})
	s.Append(Message{Session: "a", Role: "user", Content: text("现在软件已经被收录了，帮我宣传一下")})
	s.Append(Message{Session: "a", Role: "assistant", Content: []Block{{Type: "tool_use", Name: "Bash", Input: []byte(`{"command":"grep -rn needle ."}`)}}})
	s.Append(Message{Session: "b", Role: "user", Content: text("Fix the Login bug in auth.go")})

	list := func(f ConvFilter) []string {
		t.Helper()
		pg, err := s.ListConversations(f)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range pg.Conversations {
			ids = append(ids, r.ID)
		}
		return ids
	}
	eq := func(got []string, want ...string) {
		t.Helper()
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	eq(list(ConvFilter{Query: "软件已经"}), "a")
	eq(list(ConvFilter{Query: "宣传"}), "a") // two characters: LIKE fallback
	eq(list(ConvFilter{Query: "login BUG"}), "b")
	eq(list(ConvFilter{Query: "needle"}), "a") // tool input
	eq(list(ConvFilter{Query: "parser"}), "a") // task title
	eq(list(ConvFilter{Query: "login needle"}))
	eq(list(ConvFilter{Projects: []string{p.ID}}), "a")
	eq(list(ConvFilter{Projects: []string{q.ID}}), "b")
	eq(list(ConvFilter{Agents: []string{"codex"}}), "b")
	eq(list(ConvFilter{Devices: []string{"box"}}), "b")
	eq(list(ConvFilter{Kind: "all", Agents: []string{"claude"}}), "a", "sub")
	eq(list(ConvFilter{Since: time.Now().Add(time.Hour)}))

	pg, _ := s.ListConversations(ConvFilter{Query: "收录"})
	if len(pg.Conversations) != 1 || !strings.Contains(pg.Conversations[0].Snippet, "收录") || pg.Conversations[0].ProjectName != "alpha" ||
		pg.Conversations[0].Messages != 2 || pg.Conversations[0].Children != 1 || pg.Conversations[0].TaskTitle != "ship the parser" {
		t.Fatalf("%+v", pg.Conversations)
	}

	// Archive, soft delete, purge.
	hidden := func(want ...string) {
		t.Helper()
		ids, err := s.Hidden()
		if err != nil {
			t.Fatal(err)
		}
		eq(ids, want...)
	}
	hidden()
	s.SetArchived([]string{"a"}, true)
	hidden("a")
	eq(list(ConvFilter{}), "b")
	eq(list(ConvFilter{Status: "archived", Query: "软件"}), "a")
	eq(list(ConvFilter{Status: "all"}), "b", "a")
	s.SetArchived([]string{"a"}, false)
	s.SoftDelete([]string{"b"})
	hidden("b")
	eq(list(ConvFilter{}), "a")
	eq(list(ConvFilter{Status: "deleted"}), "b")
	if r, _ := s.Conversation("b"); r.PurgeAt.Sub(r.DeletedAt) != PurgeAfter {
		t.Fatalf("%+v", r)
	}
	if ids, _ := s.Expired(time.Now().Add(time.Second)); len(ids) != 1 || ids[0] != "b" {
		t.Fatalf("expired %v", ids)
	}
	if ids, _ := s.Expired(time.Now().Add(-time.Hour)); len(ids) != 0 {
		t.Fatalf("expired %v", ids)
	}
	if _, err := s.Purge([]string{"b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session("b"); err == nil {
		t.Fatal("purged session still there")
	}
	hidden()
	eq(list(ConvFilter{Query: "login", Status: "deleted"}))
	var n int
	s.db.QueryRow(`SELECT count(*) FROM message_fts WHERE message_fts MATCH '"login"'`).Scan(&n)
	if n != 0 {
		t.Fatal("search entries of purged messages left")
	}
}

func TestConversationPaging(t *testing.T) {
	s := open(t)
	for i := 0; i < 7; i++ {
		id := string(rune('a' + i))
		if err := s.PutConversation(Session{ID: id, Agent: "claude", Created: time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)},
			[]Message{{ID: "m" + id, Role: "user", Content: text("hello number " + id)}}, ImportSource{}, "", false); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	cursor := ""
	for pages := 0; ; pages++ {
		pg, err := s.ListConversations(ConvFilter{Limit: 3, Cursor: cursor, Query: "hello"})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range pg.Conversations {
			got = append(got, r.ID)
		}
		if pg.Next == "" {
			break
		}
		cursor = pg.Next
		if pages > 5 {
			t.Fatal("no end")
		}
	}
	if strings.Join(got, "") != "gfedcba" {
		t.Fatalf("pages %v", got)
	}
	if _, err := s.ListConversations(ConvFilter{Cursor: "%%%"}); err == nil {
		t.Fatal("bad cursor accepted")
	}
}

func TestDetachAttachProject(t *testing.T) {
	s := open(t)
	p, _ := s.ProjectFor("/repo/alpha")
	q, _ := s.ProjectFor("/repo/beta")
	task, _ := s.CreateTask(Task{Project: p.ID, Title: "t"})
	team, _ := s.CreateTeam(Team{Task: task.ID})
	s.PutSession(Session{ID: "lead", Team: team.ID})
	s.PutSession(Session{ID: "w", Team: team.ID, Parent: "lead"})
	s.PutSession(Session{ID: "w2", Team: team.ID, Parent: "w"})
	if err := s.Detach("w", ""); err != nil {
		t.Fatal(err)
	}
	w, _ := s.Conversation("w")
	w2, _ := s.Conversation("w2")
	lead, _ := s.Conversation("lead")
	if w.Parent != "" || w.Team != "" || w.Project != p.ID || w.Detached != "lead" || w2.Team != "" || w2.Project != p.ID || w2.Parent != "w" {
		t.Fatalf("w %+v w2 %+v", w, w2)
	}
	if len(lead.DetachedTo) != 1 || lead.DetachedTo[0] != "w" {
		t.Fatalf("lead %+v", lead)
	}
	sub, _ := s.Subtree("w")
	s.SetProject(sub, q.ID)
	if w2, _ = s.Conversation("w2"); w2.Project != q.ID {
		t.Fatalf("moved %+v", w2)
	}
	if err := s.AttachTo("w", "w2"); err == nil {
		t.Fatal("attached below its own subtree")
	}
	if err := s.AttachTo("w", "lead"); err != nil {
		t.Fatal(err)
	}
	if w2, _ = s.Conversation("w2"); w2.Team != team.ID || w2.Project != p.ID {
		t.Fatalf("attached %+v", w2)
	}
}

func TestPutConversationReplace(t *testing.T) {
	s := open(t)
	src := ImportSource{Source: "claude", ID: "x1", Hash: "h1"}
	msgs := []Message{{ID: "m1", Role: "user", Content: text("first question")}, {ID: "m2", Parent: "m1", Role: "assistant", Content: text("an answer")}}
	if err := s.PutConversation(Session{ID: "imp", Agent: "claude"}, msgs, src, "", false); err != nil {
		t.Fatal(err)
	}
	if err := s.PutConversation(Session{ID: "imp"}, msgs, src, "", false); err == nil {
		t.Fatal("duplicate accepted")
	}
	if id, h, err := s.FindImport("claude", "x1"); err != nil || id != "imp" || h != "h1" {
		t.Fatalf("%s %s %v", id, h, err)
	}
	msgs = append(msgs, Message{ID: "m3", Parent: "m2", Role: "user", Content: text("follow up zebra")})
	src.Hash = "h2"
	if err := s.PutConversation(Session{ID: "imp", Agent: "claude"}, msgs, src, "", true); err != nil {
		t.Fatal(err)
	}
	hist, _ := s.History("imp")
	if len(hist) != 3 || hist[2].ID != "m3" {
		t.Fatalf("history %+v", hist)
	}
	pg, _ := s.ListConversations(ConvFilter{Query: "first question"})
	if len(pg.Conversations) != 1 {
		t.Fatal("replaced conversation not searchable")
	}
	var n int
	s.db.QueryRow(`SELECT count(*) FROM message_fts`).Scan(&n)
	if n != 3 {
		t.Fatalf("%d search entries, want 3", n)
	}
	out, err := s.AppendMessages("imp", []Message{{Role: "user", Content: text("typed in the terminal")}, {Role: "assistant", Content: text("ok")}})
	if err != nil || len(out) != 2 || out[0].Parent != "m3" || out[1].Parent != out[0].ID {
		t.Fatalf("%+v %v", out, err)
	}
	if x, _ := s.Session("imp"); x.Head != out[1].ID {
		t.Fatalf("head %s", x.Head)
	}
}

// TestFTSBackfill opens a database made before migration 5 and checks its
// messages get indexed.
func TestFTSBackfill(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, err := db.Exec(migrations[i]); err != nil {
			t.Fatal(err)
		}
	}
	db.Exec(`PRAGMA user_version = 4`)
	db.Exec(`INSERT INTO sessions(id, created, updated) VALUES('old', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	db.Exec(`INSERT INTO messages(id, session_id, role, content, created) VALUES('m', 'old', 'user', '[{"type":"text","text":"an archaeological question"}]', '2026-01-01T00:00:00Z')`)
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pg, err := s.ListConversations(ConvFilter{Query: "archaeolog"})
	if err != nil || len(pg.Conversations) != 1 {
		t.Fatalf("%+v %v", pg, err)
	}
}

func TestSnippetAndTerms(t *testing.T) {
	if got := searchTerms(`foo "bar baz"  qux`); strings.Join(got, "|") != "foo|bar baz|qux" {
		t.Fatal(got)
	}
	long := strings.Repeat("a", 300) + " needle " + strings.Repeat("b", 300)
	sn := Snippet(long, []string{"NEEDLE"}, 60)
	if !strings.Contains(sn, "needle") || !strings.HasPrefix(sn, "…") || !strings.HasSuffix(sn, "…") {
		t.Fatal(sn)
	}
}
