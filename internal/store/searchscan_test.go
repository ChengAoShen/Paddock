package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// A word anywhere a person sees it finds the conversation: deep in a
// packed row's tool output (past the stub and the index), in a small
// row's tool output, deep in a tool's input; short (2-character Chinese)
// and long terms, and ASCII case aside. A word only in a vendor blob or
// an id does not.
func TestSearchFindsWhatThePersonSees(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pad := strings.Repeat("输出 output line ", 400) // past stubCut and the index cap
	add := func(session string, blocks ...Block) {
		t.Helper()
		if _, err := s.Append(Message{Session: session, Role: "assistant", Content: blocks}); err != nil {
			t.Fatal(err)
		}
	}
	input, _ := json.Marshal(map[string]string{"command": strings.Repeat("x ", 400) + "deploy-staging-now"})
	add("deep-output", Block{Type: "text", Text: "ran it"},
		Block{Type: "tool_use", ID: "t1", Name: "Bash", Input: json.RawMessage(`{"command":"go test ./..."}`)},
		Block{Type: "tool_result", ToolUseID: "t1", Content: pad + "测试通过 FlakyWidgetTest passed"})
	add("small-output", Block{Type: "tool_result", ToolUseID: "t2", Content: "SmallResultMarker 合并好了"})
	add("deep-input", Block{Type: "tool_use", ID: "t3", Name: "Bash", Input: input}, Block{Type: "tool_result", ToolUseID: "t3", Content: pad})
	add("blob-only", Block{Type: "thinking", Thinking: "x", Signature: "SecretSigWordZz" + pad}, Block{Type: "text", Text: pad})

	var packed int
	s.db.QueryRow(`SELECT count(*) FROM messages WHERE body IS NOT NULL`).Scan(&packed)
	if packed < 3 {
		t.Fatalf("the test wants packed rows: %d", packed)
	}
	found := func(q string) string {
		t.Helper()
		pg, err := s.ListConversations(ConvFilter{Query: q})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range pg.Conversations {
			ids = append(ids, r.ID)
			if r.Snippet == "" {
				t.Errorf("search %q: %s has no snippet", q, r.ID)
			}
		}
		slices.Sort(ids)
		return strings.Join(ids, ",")
	}
	for q, want := range map[string]string{
		"测试":                 "deep-output",
		"flakywidgettest":    "deep-output",
		"测试通过 FlakyWidget":   "deep-output",
		"smallresultmarker":  "small-output",
		"合并":                 "small-output",
		"deploy-staging-now": "deep-input",
		"SecretSigWordZz":    "",
		"测试 SmallResult":     "", // not in one message
	} {
		if got := found(q); got != want {
			t.Errorf("search %q: %q, want %q", q, got, want)
		}
	}
}

// Paging through a search whose hits are only in packed rows gives each
// hit once, newest first, mixed in order with those the index finds; the
// scan stops when the page is full; an ended context stops it.
func TestSearchPagesPackedHits(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	pad := strings.Repeat("输出 output line ", 400)
	var want []string
	for i := range 12 {
		id := fmt.Sprintf("c%02d", i)
		var b Block
		switch i % 3 {
		case 0: // deep in a packed row's output
			b = Block{Type: "tool_result", ToolUseID: "t", Content: pad + "needlezz"}
		case 1: // in the text (the index)
			b = Block{Type: "text", Text: "needlezz here"}
		default: // not at all
			b = Block{Type: "tool_result", ToolUseID: "t", Content: pad}
		}
		if _, err := s.Append(Message{Session: id, Role: "assistant", Content: []Block{b}}); err != nil {
			t.Fatal(err)
		}
		if i%3 != 2 {
			want = append([]string{id}, want...)
		}
		time.Sleep(2 * time.Millisecond)
	}
	var got []string
	f := ConvFilter{Query: "needlezz", Limit: 3}
	for range 10 {
		pg, err := s.ListConversations(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range pg.Conversations {
			got = append(got, r.ID)
		}
		if pg.Next == "" {
			break
		}
		f.Cursor = pg.Next
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("pages: %v, want %v", got, want)
	}

	// the scan stops once the page is full
	m := newMatcher([]string{"needlezz"})
	asked := 0
	hits, err := s.packedHits(context.Background(), m, []string{"c09", "c06", "c03", "c00"}, func(i, n int) bool {
		asked = i
		return n >= 2
	})
	if err != nil || len(hits) != 2 || asked != 2 {
		t.Errorf("early stop: %d hits, asked %d, %v", len(hits), asked, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.ListConversationsCtx(ctx, ConvFilter{Query: "needlezz"}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled search: %v", err)
	}
}
