package client

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var updateFold = flag.Bool("update-fold", false, "rewrite internal/convfold/testdata/convs/*.want.json (and long.sum.json)")

// foldView is everything a session's page reads of its folded
// conversation (Live.Session): what the fold's before/after tests compare.
type foldView struct {
	Seq       int64            `json:"seq"`
	Items     []Item           `json:"items"`
	Plan      []PlanEntry      `json:"plan"`
	Files     []ChangedFile    `json:"files"`
	Commands  []Command        `json:"commands"`
	Models    []ModelOption    `json:"models"`
	Options   []ConfigOption   `json:"options"`
	Modes     []ModeOption     `json:"modes"`
	AgentMode string           `json:"agent_mode"`
	Queue     []QueuedPrompt   `json:"queue"`
	Paused    bool             `json:"paused"`
	Steer     bool             `json:"steer"`
	Tasks     []BackgroundTask `json:"tasks"`
	Goal      *Goal            `json:"goal"`
	SignIn    *SignInHold      `json:"sign_in"`
	Allow     *AllowanceWait   `json:"allow"`
	Busy      bool             `json:"busy"`
}

// readEvents reads a recorded events.jsonl.
func readEvents(t *testing.T, path string) []AgentdEvent {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []AgentdEvent
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var e AgentdEvent
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, e)
	}
	return out
}

// longEvents is a conversation longer than the window: 300 turns of a
// message and a tool call.
func longEvents() []AgentdEvent {
	var out []AgentdEvent
	at := time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)
	add := func(kind string, data any) {
		b, _ := json.Marshal(data)
		out = append(out, AgentdEvent{Seq: int64(len(out) + 1), Time: at.Add(time.Duration(len(out)) * time.Second), Session: "long", Kind: kind, Data: b})
	}
	for i := range 300 {
		add("prompt", map[string]any{"text": fmt.Sprint("step ", i)})
		add("update", map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": fmt.Sprint("on it ", i)}}})
		id := fmt.Sprint("tc", i)
		add("update", map[string]any{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "Edit f.go", "kind": "edit", "status": "in_progress",
			"content": []any{map[string]any{"type": "diff", "path": fmt.Sprintf("/tmp/rec/f%d.go", i%7), "oldText": "a", "newText": fmt.Sprint("b", i)}}}})
		if i%3 != 0 {
			add("update", map[string]any{"update": map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"}})
		}
		add("turn_end", map[string]any{"stop_reason": "end_turn"})
	}
	return out
}

// foldFixtures are the recorded conversations and the long one, by name.
func foldFixtures(t *testing.T) map[string][]AgentdEvent {
	t.Helper()
	out := map[string][]AgentdEvent{"long": longEvents()}
	files, _ := filepath.Glob("../../internal/convfold/testdata/convs/*.jsonl")
	files = append(files, "testdata/subagent-events.jsonl")
	for _, f := range files {
		out[strings.TrimSuffix(filepath.Base(f), ".jsonl")] = readEvents(t, f)
	}
	return out
}

func testAttURL(h string) string { return "att:" + h }

// views folds events and takes the view after every turn's end and at
// the end.
func foldViews(events []AgentdEvent) []foldView {
	c := newConversation()
	var out []foldView
	for i, e := range events {
		c.Apply(e, testAttURL)
		if e.Kind == "turn_end" || i == len(events)-1 {
			out = append(out, foldViewOf(c))
		}
	}
	return out
}

func foldViewOf(c *conversation) foldView {
	v := c.View()
	b, _ := json.Marshal(v) // a copy: the conversation goes on
	var cp foldView
	_ = json.Unmarshal(b, &cp)
	return cp
}

// The fold of recorded conversations, in English and Chinese, is what it
// was when recorded (internal/convfold/testdata/convs/*.want.json, written by the fold
// before it moved to internal/convfold): the before/after test of the
// move and of the Hub's folded stream.
func TestFoldGolden(t *testing.T) {
	defer SetLanguage("en", false)
	for name, events := range foldFixtures(t) {
		got := map[string][]foldView{}
		for _, lang := range []string{"en", "zh"} {
			SetLanguage(lang, false)
			got[lang] = foldViews(events)
		}
		b, _ := json.MarshalIndent(got, "", " ")
		p := filepath.Join("..", "..", "internal", "convfold", "testdata", "convs", name+".want.json")
		if name == "long" {
			// The long fold is 21 MB written out: it is kept as its hash
			// and the views at both ends.
			b, _ = json.MarshalIndent(summarizeFold(b, got), "", " ")
			p = filepath.Join("..", "..", "internal", "convfold", "testdata", "convs", name+".sum.json")
		}
		if *updateFold {
			if err := os.WriteFile(p, append(b, '\n'), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(bytes.TrimSpace(want), bytes.TrimSpace(b)) {
			t.Errorf("%s: the fold changed (go test -run TestFoldGolden -update-fold rewrites it)", name)
			diffLines(t, string(want), string(b))
		}
	}
}

// foldSummary stands for a fold too long to keep whole: the SHA-256 of
// the whole fold as TestFoldGolden writes it, how many views there are,
// and the first view and the end of the last in each language, to read when it changes.
type foldSummary struct {
	SHA256 string              `json:"sha256"`
	Views  int                 `json:"views"`
	First  map[string]foldView `json:"first"`
	Last   map[string]foldView `json:"last"`
}

func summarizeFold(whole []byte, got map[string][]foldView) foldSummary {
	sum := sha256.Sum256(append(bytes.TrimSpace(whole), '\n'))
	s := foldSummary{SHA256: hex.EncodeToString(sum[:]), First: map[string]foldView{}, Last: map[string]foldView{}}
	for lang, views := range got {
		s.Views = len(views)
		s.First[lang] = views[0]
		last := views[len(views)-1]
		// the end of the last view is enough to read; the hash covers the rest
		if len(last.Items) > 6 {
			last.Items = last.Items[len(last.Items)-6:]
		}
		s.Last[lang] = last
	}
	return s
}

// diffLines logs the first lines where two texts differ.
func diffLines(t *testing.T, want, got string) {
	t.Helper()
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	shown := 0
	for i := 0; i < max(len(w), len(g)) && shown < 8; i++ {
		var a, b string
		if i < len(w) {
			a = w[i]
		}
		if i < len(g) {
			b = g[i]
		}
		if a != b {
			t.Logf("line %d:\n  want %s\n  got  %s", i+1, a, b)
			shown++
		}
	}
}
