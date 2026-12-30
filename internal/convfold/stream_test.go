package convfold

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fixtures are the recorded conversations (testdata/convs, real shaped:
// TestRecordConversations in internal/agentd, and a hand-made one of
// every kind of event) and one longer than the window.
func fixtures(t *testing.T) map[string][]AgentdEvent {
	t.Helper()
	out := map[string][]AgentdEvent{"long": longLog()}
	files, _ := filepath.Glob("testdata/convs/*.jsonl")
	if len(files) == 0 {
		t.Fatal("no recorded conversations")
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var evs []AgentdEvent
		sc := bufio.NewScanner(bytes.NewReader(b))
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			var e AgentdEvent
			if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
				t.Fatal(err)
			}
			evs = append(evs, e)
		}
		out[strings.TrimSuffix(filepath.Base(f), ".jsonl")] = evs
	}
	return out
}

func longLog() []AgentdEvent {
	var out []AgentdEvent
	at := time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)
	add := func(kind string, data any) {
		b, _ := json.Marshal(data)
		out = append(out, AgentdEvent{Seq: int64(len(out) + 1), Time: at.Add(time.Duration(len(out)) * time.Second), Kind: kind, Data: b})
	}
	for i := range 300 {
		add("prompt", map[string]any{"text": fmt.Sprint("step ", i)})
		for j := range 3 {
			add("update", map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": fmt.Sprint("word ", j, " ")}}})
		}
		id := fmt.Sprint("tc", i)
		add("update", map[string]any{"update": map[string]any{"sessionUpdate": "tool_call", "toolCallId": id, "title": "Edit f.go", "kind": "edit", "status": "in_progress"}})
		if i%3 != 0 {
			add("update", map[string]any{"update": map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": "completed"}})
		}
		add("turn_end", map[string]any{"stop_reason": "end_turn"})
	}
	return out
}

func viewJSON(t *testing.T, v View) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// over sends a patch as the wire does.
func over(t *testing.T, p Patch) Patch {
	t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	var q Patch
	if err := json.Unmarshal(b, &q); err != nil {
		t.Fatal(err)
	}
	return q
}

// A mirror kept by patches reads exactly as the fold it mirrors, after
// every patch, however the events fall into patches, in both languages,
// across a stream begun again from the mirror's place.
func TestMirrorEqualsFold(t *testing.T) {
	everys := []int{1, 2, 7, 0} // 0: at random
	if testing.Short() {
		everys = []int{1, 0} // after each event, and at random
	}
	for name, events := range fixtures(t) {
		for _, lang := range []string{"en", "zh"} {
			for _, every := range everys {
				rng := rand.New(rand.NewPCG(uint64(len(events)), uint64(every)))
				c := New(Translator(lang))
				var d Differ
				m := NewMirror(lang, nil)
				first := true
				n := 0
				for i, e := range events {
					c.Apply(e, noURL)
					n++
					last := i == len(events)-1
					if every == 0 && rng.IntN(5) != 0 && !last || every > 0 && n < every && !last {
						continue
					}
					n = 0
					m.Apply(over(t, d.Patch(c, first)))
					first = false
					if got, want := viewJSON(t, m.View()), viewJSON(t, c.View()); got != want {
						t.Fatalf("%s %s every %d, after seq %d: the mirror differs\n got %.600s\nwant %.600s", name, lang, every, e.Seq, got, want)
					}
					if every == 0 && rng.IntN(4) == 0 {
						// the stream ends; a new one folds anew and goes on
						// from the mirror's place
						c = New(Translator(lang))
						for _, e2 := range events[:i+1] {
							c.Apply(e2, noURL)
						}
						d = Differ{}
						d.Mark(c)
					}
				}
			}
		}
	}
}

// A reply streaming in is sent as its new text, not as the whole item.
func TestPatchAppendsText(t *testing.T) {
	c := New(nil)
	var d Differ
	ev := func(seq int64, text string) {
		b, _ := json.Marshal(map[string]any{"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": text}}})
		c.Apply(AgentdEvent{Seq: seq, Kind: "update", Data: b}, noURL)
	}
	ev(1, strings.Repeat("long text ", 1000))
	d.Patch(c, true)
	ev(2, "and more")
	p := d.Patch(c, false)
	if len(p.Items) != 0 || len(p.Appends) != 1 || p.Appends[0].Text != "and more" || p.State != nil {
		t.Fatalf("patch %+v", p)
	}
	if p := d.Patch(c, false); !p.Empty() {
		t.Fatalf("nothing new: %+v", p)
	}
}

// readPatches reads a folded stream's patches into a mirror until stop.
func readPatches(t *testing.T, body *bufio.Scanner, m *Mirror, stop func(Patch) bool) {
	t.Helper()
	var data bytes.Buffer
	for body.Scan() {
		line := body.Bytes()
		switch {
		case len(line) == 0 && data.Len() > 0:
			var p Patch
			if err := json.Unmarshal(data.Bytes(), &p); err != nil {
				t.Fatal(err)
			}
			data.Reset()
			m.Apply(p)
			if stop(p) {
				return
			}
		case bytes.HasPrefix(line, []byte("data: ")):
			data.Write(line[6:])
		}
	}
	t.Fatal("the stream ended")
}

// Serve: the backlog comes as one patch, what comes after as patches,
// and a stream begun from the mirror's place sends only what is new; at
// the relay's pace too (?every=2000: patches gathered, urgent ones at
// once), the mirror still reads as the fold.
func TestServe(t *testing.T) {
	for _, every := range []string{"", "2000"} {
		t.Run("every="+every, func(t *testing.T) { serveCase(t, every) })
	}
}

// A message queued is told at once, at the relay's pace too.
func TestQueueIsUrgent(t *testing.T) {
	if !urgent("queue") || urgent("update") {
		t.Error("the queue waits for the stream's pace")
	}
}

func serveCase(t *testing.T, every string) {
	events := fixtures(t)["team"]
	half := len(events) / 2
	want := New(Translator("zh"))
	for _, e := range events {
		want.Apply(e, noURL)
	}
	url := func(h string) string { return "att:" + h }
	var feed chan AgentdEvent
	var backlog int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var since int64
		fmt.Sscan(r.URL.Query().Get("since"), &since)
		Serve(w, r, feed, backlog, since, r.URL.Query().Get("lang"))
	}))
	defer srv.Close()
	open := func(since int64) (*bufio.Scanner, context.CancelFunc) {
		ctx, cancel := context.WithCancel(context.Background())
		req, _ := http.NewRequestWithContext(ctx, "GET", fmt.Sprintf("%s/?lang=zh&since=%d&every=%s", srv.URL, since, every), nil)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		return sc, func() { cancel(); res.Body.Close() }
	}

	// the first half is the backlog; the rest comes while it streams
	feed, backlog = make(chan AgentdEvent, len(events)), events[half-1].Seq
	for _, e := range events[:half] {
		feed <- e
	}
	m := NewMirror("zh", url)
	sc, stop := open(0)
	readPatches(t, sc, m, func(p Patch) bool { return true })
	if m.Seq() != backlog || len(m.Items()) == 0 {
		t.Fatalf("backlog: seq %d, %d items", m.Seq(), len(m.Items()))
	}
	for _, e := range events[half : half+5] {
		feed <- e
	}
	readPatches(t, sc, m, func(p Patch) bool { return p.Seq >= events[half+4].Seq })
	stop()

	// again, from the mirror's place: only what is new
	feed, backlog = make(chan AgentdEvent, len(events)), events[half+4].Seq
	for _, e := range events[:half+5] {
		feed <- e
	}
	sc, stop = open(m.Seq())
	defer stop()
	var firsts []Patch
	readPatches(t, sc, m, func(p Patch) bool { firsts = append(firsts, p); return true })
	if p := firsts[0]; p.Full || len(p.Items) != 0 || len(p.Appends) != 0 {
		t.Fatalf("a mirror already there was sent %+v", p)
	}
	for _, e := range events[half+5:] {
		feed <- e
	}
	readPatches(t, sc, m, func(p Patch) bool { return p.Seq >= events[len(events)-1].Seq })
	w := want.View()
	for i := range w.Items { // the mirror names where its images load
		FillURLs(&w.Items[i], url)
	}
	if got, exp := viewJSON(t, m.View()), viewJSON(t, w); got != exp {
		t.Fatalf("the mirror differs\n got %.800s\nwant %.800s", got, exp)
	}
}

// At the relay's pace a reply streaming in is one patch every two
// seconds; an approval asked is sent at once, with what came with it.
func TestServePace(t *testing.T) {
	feed := make(chan AgentdEvent, 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Serve(w, r, feed, 0, 0, "en")
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/?every=2000", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got := make(chan Patch, 64)
	go func() {
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 1<<20), 16<<20)
		for sc.Scan() {
			if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				var p Patch
				json.Unmarshal([]byte(d), &p)
				got <- p
			}
		}
	}()
	<-got // the (empty) backlog
	seq := int64(0)
	add := func(kind string, data string) {
		seq++
		feed <- AgentdEvent{Seq: seq, Time: time.Now(), Kind: kind, Data: json.RawMessage(data)}
	}
	start := time.Now()
	for range 10 {
		add("update", `{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"word "}}}`)
		time.Sleep(50 * time.Millisecond)
	}
	select {
	case p := <-got:
		if time.Since(start) < 1500*time.Millisecond {
			t.Fatalf("a patch after %v at a 2 s pace: %+v", time.Since(start), p)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no patch at a 2 s pace")
	}
	add("update", `{"update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"more "}}}`)
	asked := time.Now()
	add("permission", `{"id":"p1","title":"Edit file"}`)
	select {
	case p := <-got:
		if d := time.Since(asked); d > 500*time.Millisecond || !p.Wake || len(p.Appends) == 0 {
			t.Fatalf("an approval came after %v: %+v", d, p)
		}
	case <-time.After(time.Second):
		t.Fatal("an approval waited for the pace")
	}
}
