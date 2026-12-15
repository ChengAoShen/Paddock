package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const testHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
const otherHash = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"

// packCases are messages of every kind, small and large.
func packCases() [][]Block {
	long := strings.Repeat("line of output 输出 ", 400) // ~9 KB
	script := `{"command":"cd /work && ` + strings.Repeat("echo step; ", 300) + `","description":"run it"}`
	return [][]Block{
		text("a small message 小的"),
		{{Type: "text", Text: "large text kept whole " + long}},
		{
			{Type: "thinking", Thinking: "let me think", Signature: strings.Repeat("s", 3000)},
			{Type: "text", Text: "I'll run the build. 构建"},
			{Type: "tool_use", ID: "toolu_1", Name: "Bash", Input: json.RawMessage(script), Kind: "execute", Status: "completed", Paths: []string{"/work/a.go"}},
		},
		{{Type: "tool_result", ToolUseID: "toolu_1", Content: long, IsError: true}},
		{
			{Type: "text", Text: "look at this picture"},
			{Type: "image", Source: &Source{Type: "attachment", MediaType: "image/png", Hash: testHash}},
			{Type: "image", Source: &Source{Type: "base64", MediaType: "image/png", Data: strings.Repeat("QUJD", 2000)}},
			{Type: "tool_result", ToolUseID: "t2", Content: long},
		},
		{
			{Type: "redacted_thinking", Data: strings.Repeat("r", 4000)},
			{Type: "reasoning", Text: "summary", EncryptedContent: strings.Repeat("e", 4000)},
			{Type: "resource", Name: "file:///x", Text: "resource text"},
		},
		// a hash the attachment cleanup must see, past the stub's cut
		{{Type: "tool_result", ToolUseID: "t3", Content: long + " the hash is " + otherHash}},
	}
}

func rawRow(t *testing.T, s *Store, id string) (string, []byte) {
	t.Helper()
	var content string
	var body []byte
	if err := s.db.QueryRow(`SELECT content, body FROM messages WHERE id=?`, id).Scan(&content, &body); err != nil {
		t.Fatal(err)
	}
	return content, body
}

func sameBlocks(t *testing.T, where string, got, want []Block) {
	t.Helper()
	if g, w := mustJSON(got), mustJSON(want); g != w {
		t.Fatalf("%s: content changed\n got %.300s\nwant %.300s", where, g, w)
	}
}

// TestPackRoundTrip appends messages of every kind and reads them back
// through every reader: small rows stay whole, large ones are packed, and
// every reader gets the content exactly as written.
func TestPackRoundTrip(t *testing.T) {
	s := open(t)
	putRow(s, Session{ID: "a", Agent: "claude"})
	putRow(s, Session{ID: "fork", Agent: "claude"})
	cases := packCases()
	var ids []string
	for _, c := range cases {
		m, err := s.Append(Message{Session: "a", Role: "assistant", Content: c})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, m.ID)
	}
	for i, id := range ids {
		content, body := rawRow(t, s, id)
		full := mustJSON(cases[i])
		switch {
		case i == 0:
			if body != nil || content != full {
				t.Fatalf("small message %d was packed", i)
			}
		case i == 1:
			if body != nil {
				t.Fatalf("text-only message %d was packed (its stub is itself)", i)
			}
		case i == len(cases)-1:
			if body != nil {
				t.Fatalf("message %d lost a hash to its stub", i)
			}
		default:
			if body == nil || len(content) >= len(full) {
				t.Fatalf("large message %d not packed: content %d of %d", i, len(content), len(full))
			}
		}
		m, err := s.Message(id)
		if err != nil {
			t.Fatal(err)
		}
		sameBlocks(t, fmt.Sprintf("Message %d", i), m.Content, cases[i])
	}
	// the stub keeps image hashes and drops vendor blobs
	if content, _ := rawRow(t, s, ids[4]); !strings.Contains(content, testHash) || strings.Contains(content, "QUJDQUJD") {
		t.Fatalf("image stub: %.400s", content)
	}
	if content, _ := rawRow(t, s, ids[5]); strings.Contains(content, "rrrr") || strings.Contains(content, "eeee") {
		t.Fatalf("vendor blobs in the stub: %.400s", content)
	}

	all, err := s.Messages("a")
	if err != nil || len(all) != len(cases) {
		t.Fatalf("Messages: %d %v", len(all), err)
	}
	for i := range all {
		sameBlocks(t, fmt.Sprintf("Messages %d", i), all[i].Content, cases[i])
	}
	chain, err := s.History("a")
	if err != nil || len(chain) != len(cases) {
		t.Fatalf("History: %d %v", len(chain), err)
	}
	for i := range chain {
		sameBlocks(t, fmt.Sprintf("Chain %d", i), chain[i].Content, cases[i])
	}
	copies, err := s.CopyChain(ids[len(ids)-1], "fork", false)
	if err != nil || len(copies) != len(cases) {
		t.Fatalf("CopyChain: %d %v", len(copies), err)
	}
	forked, _ := s.History("fork")
	for i := range forked {
		sameBlocks(t, fmt.Sprintf("CopyChain %d", i), forked[i].Content, cases[i])
	}
	stripped, err := s.CopyChain(ids[len(ids)-1], "stripped", true)
	if err != nil {
		t.Fatal(err)
	}
	back, _ := s.Message(stripped[2].ID)
	sameBlocks(t, "CopyChain strip", back.Content, StripVendor(cases[2]))

	// AppendMessages and PutConversation write through the same path
	more, err := s.AppendMessages("a", []Message{{Role: "user", Content: cases[3]}})
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := s.Message(more[0].ID); mustJSON(m.Content) != mustJSON(cases[3]) {
		t.Fatal("AppendMessages content changed")
	}
	var msgs []Message
	for i, c := range cases {
		msgs = append(msgs, Message{ID: fmt.Sprintf("imp%d", i), Role: "user", Content: c})
	}
	if err := s.PutConversation(Session{ID: "imp", Agent: "claude"}, msgs, ImportSource{Source: "test", ID: "x"}, "", false); err != nil {
		t.Fatal(err)
	}
	imported, _ := s.Messages("imp")
	for i := range imported {
		sameBlocks(t, fmt.Sprintf("import %d", i), imported[i].Content, cases[i])
	}

	// the cleanup still sees both hashes; search and snippets still work
	named, err := s.ReferencedHashes()
	if err != nil || !named[testHash] || !named[otherHash] {
		t.Fatalf("ReferencedHashes: %v %v", named, err)
	}
	found := func(q string) []string {
		t.Helper()
		pg, err := s.ListConversations(ConvFilter{Query: q})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range pg.Conversations {
			ids = append(ids, r.ID)
			if !strings.Contains(r.Snippet, q) {
				t.Errorf("search %q: snippet %q", q, r.Snippet)
			}
		}
		slices.Sort(ids)
		return ids
	}
	want := "a,fork,imp,stripped"
	if got := strings.Join(found("构建"), ","); got != want {
		t.Errorf("short CJK search: %s", got)
	}
	if got := strings.Join(found("run the build"), ","); got != want {
		t.Errorf("long search: %s", got)
	}
}

// oldIndexText is IndexText as 0.0.21 had it: tool input capped at 1024
// bytes, tool names whole.
func oldIndexText(blocks []Block) string {
	var b strings.Builder
	for _, c := range blocks {
		switch c.Type {
		case "text":
			b.WriteString(c.Text)
			b.WriteByte('\n')
		case "tool_use":
			b.WriteString(c.Name)
			if len(c.Input) > 0 && string(c.Input) != "null" && string(c.Input) != "{}" {
				b.WriteByte(' ')
				b.WriteString(truncUTF8(string(c.Input), 1024))
			}
			b.WriteByte('\n')
		}
	}
	return strings.TrimSpace(b.String())
}

// openAt makes a database at path with the first n migrations, as a
// Paddock of that schema made it.
func openAt(t *testing.T, path string, n int) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?"+Pragmas)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	for i := 0; i < n; i++ {
		tx, _ := db.Begin()
		if _, err := tx.Exec(migrations[i]); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
		if fn := afterMigration[i+1]; fn != nil {
			if err := fn(tx); err != nil {
				t.Fatal(err)
			}
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, n)); err != nil {
		t.Fatal(err)
	}
	return db
}

// TestMigratePack opens a database made by the 0.0.21 schema (16
// migrations) with messages in it: migration 17 packs the large ones, the
// content reads back exactly, search finds the same conversations, the
// attachment cleanup sees the same hashes, and auto_vacuum is on.
func TestMigratePack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db := openAt(t, path, 16)
	cases := packCases()
	const at = "2026-11-01T00:00:00Z"
	for i, c := range cases {
		sid := fmt.Sprintf("s%d", i)
		if _, err := db.Exec(`INSERT INTO sessions(id, agent, created, updated) VALUES(?, 'claude', ?, ?)`, sid, at, at); err != nil {
			t.Fatal(err)
		}
		res, err := db.Exec(`INSERT INTO messages(id, session_id, role, content, created) VALUES(?,?,'assistant',?,?)`,
			fmt.Sprintf("m%d", i), sid, mustJSON(c), at)
		if err != nil {
			t.Fatal(err)
		}
		if text := oldIndexText(c); text != "" {
			rowid, _ := res.LastInsertId()
			if _, err := db.Exec(`INSERT INTO message_fts(rowid, text) VALUES(?,?)`, rowid, text); err != nil {
				t.Fatal(err)
			}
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
	var packed int
	s.db.QueryRow(`SELECT count(*) FROM messages WHERE body IS NOT NULL`).Scan(&packed)
	if packed != len(cases)-3 { // the small one, the text-only one and the one with a hash past the cut stay whole
		t.Fatalf("%d rows packed", packed)
	}
	for i, c := range cases {
		m, err := s.Message(fmt.Sprintf("m%d", i))
		if err != nil {
			t.Fatal(err)
		}
		sameBlocks(t, fmt.Sprintf("migrated %d", i), m.Content, c)
	}

	search := func(q string) []string {
		t.Helper()
		pg, err := s.ListConversations(ConvFilter{Query: q})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range pg.Conversations {
			ids = append(ids, r.ID)
		}
		slices.Sort(ids)
		return ids
	}
	for q, want := range map[string]string{
		"小的":          "s0",          // short CJK, LIKE on content
		"构建":          "s2",          // short CJK in a packed row
		"large text":  "s1",          // trigram index
		"echo step":   "s2",          // the start of a tool's input
		"run the":     "s2",          // trigram index, packed row
		"输出":          "s1,s3,s4,s6", // short CJK: text whole, tool results' starts, a row kept whole
		"look at":     "s4",
		"resource":    "s5", // what a person sees: found by the scan (searchscan.go)
		"picture 小的":  "",
		"hash is":     "s6", // a tool's output: found by the scan
		"description": "",   // past the index's cut
	} {
		if got := strings.Join(search(q), ","); got != want {
			t.Errorf("search %q: got %q, want %q", q, got, want)
		}
	}
	named, err := s.ReferencedHashes()
	if err != nil || !named[testHash] || !named[otherHash] {
		t.Fatalf("ReferencedHashes: %v %v", named, err)
	}
	var mode int
	s.db.QueryRow(`PRAGMA auto_vacuum`).Scan(&mode)
	if mode != 2 {
		t.Fatalf("auto_vacuum %d", mode)
	}
}

// TestReclaim purges a conversation and gives its pages back to the disk.
func TestReclaim(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	putRow(s, Session{ID: "big", Agent: "claude"})
	for i := 0; i < 60; i++ {
		// incompressible-ish text, kept whole (text only)
		s.Append(Message{Session: "big", Role: "user", Content: text(fmt.Sprintf("%d %s", i, strings.Repeat(NewID("x")+" ", 2000)))})
	}
	s.db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	before, _ := os.Stat(path)
	if _, err := s.Purge([]string{"big"}); err != nil {
		t.Fatal(err)
	}
	var free int
	s.db.QueryRow(`PRAGMA freelist_count`).Scan(&free)
	if free == 0 {
		t.Fatal("purge freed no pages")
	}
	n, err := s.Reclaim()
	if err != nil || n == 0 {
		t.Fatalf("Reclaim: %d %v", n, err)
	}
	s.db.QueryRow(`PRAGMA freelist_count`).Scan(&free)
	if free != 0 {
		t.Fatalf("%d pages still free", free)
	}
	after, _ := os.Stat(path)
	if after.Size() >= before.Size() {
		t.Fatalf("file %d -> %d", before.Size(), after.Size())
	}
	if n, err := s.Reclaim(); err != nil || n != 0 {
		t.Fatalf("second Reclaim: %d %v", n, err)
	}
}
