package agentd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeLog writes a session's log of events from seq to seq+n-1, each
// with pad bytes of data.
func writeLog(t *testing.T, s *Store, id string, from, n, pad int, appendTo bool) {
	t.Helper()
	var b bytes.Buffer
	for i := range n {
		data, _ := json.Marshal(map[string]string{"text": strings.Repeat("x", pad)})
		line, _ := json.Marshal(Event{Seq: int64(from + i), Time: time.Unix(0, 0).UTC(), Session: id, Kind: EventPrompt, Data: data})
		b.Write(append(line, '\n'))
	}
	os.MkdirAll(s.Dir(id), 0o700)
	flag := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if appendTo {
		flag = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(filepath.Join(s.Dir(id), "events.jsonl"), flag, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f.Write(b.Bytes())
	f.Close()
}

func seqsOf(evs []Event) (first, last int64, n int) {
	if len(evs) == 0 {
		return 0, 0, 0
	}
	return evs[0].Seq, evs[len(evs)-1].Seq, len(evs)
}

// Reading the events since a seq starts near it: the index learns where
// the seqs are as the log is read, and keeps up as it grows.
func TestReadEventsSinceUsesIndex(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	writeLog(t, s, "s1", 1, 2000, 1000, false) // ~2 MB
	evs, err := s.ReadEvents("s1", 0)
	if f, l, n := seqsOf(evs); err != nil || f != 1 || l != 2000 || n != 2000 {
		t.Fatalf("all: %d..%d (%d) %v", f, l, n, err)
	}
	x := s.seqs["s1"]
	if x == nil || len(x.marks) < 4 || x.last != 2000 {
		t.Fatalf("index not built: %+v", x)
	}
	if off := x.start(1990); off < 1<<20 {
		t.Fatalf("since 1990 starts at %d: near the top", off)
	}
	for _, since := range []int64{1, 500, 1999, 2000, 5000} {
		evs, _ := s.ReadEvents("s1", since)
		want := max(0, 2000-int(min(since, 2000)))
		if _, _, n := seqsOf(evs); n != want || (n > 0 && evs[0].Seq != since+1) {
			t.Fatalf("since %d: %d events from %d, want %d", since, n, evs[0].Seq, want)
		}
	}
	// it grows: the new lines are read, the index goes on
	writeLog(t, s, "s1", 2001, 10, 10, true)
	if evs, _ := s.ReadEvents("s1", 1995); len(evs) != 15 || evs[14].Seq != 2010 {
		t.Fatalf("after growing: %d events", len(evs))
	}
	if last, _ := s.LastSeq("s1"); last != 2010 {
		t.Fatalf("LastSeq %d, want 2010", last)
	}
	// replaced by another file (a rewind writes it anew): read anew
	writeLog(t, s, "s1", 1, 30, 10, false)
	if evs, _ := s.ReadEvents("s1", 20); len(evs) != 10 || evs[0].Seq != 21 {
		t.Fatalf("after replacing: %d events", len(evs))
	}
	if last, _ := s.LastSeq("s1"); last != 30 {
		t.Fatalf("LastSeq %d after replacing, want 30", last)
	}
}

// A line still being written (no newline yet) is read but not indexed:
// once whole, it is read again in full.
func TestReadEventsHalfLine(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	writeLog(t, s, "s1", 1, 5, 10, false)
	p := filepath.Join(s.Dir("s1"), "events.jsonl")
	f, _ := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`{"seq":6,"time":"1970-01-01T00:00:00Z","session":"s1","kind":"prompt","da`)
	f.Close()
	if evs, _ := s.ReadEvents("s1", 0); len(evs) != 5 {
		t.Fatalf("%d events with a half line", len(evs))
	}
	f, _ = os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0o600)
	f.WriteString(`ta":{"text":"y"}}` + "\n")
	f.Close()
	if evs, _ := s.ReadEvents("s1", 5); len(evs) != 1 || evs[0].Seq != 6 {
		t.Fatalf("the whole line: %v", evs)
	}
}

// Lines of another shape (seq not first) are decoded, not skipped.
func TestReadEventsOtherShape(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	os.MkdirAll(s.Dir("s1"), 0o700)
	os.WriteFile(filepath.Join(s.Dir("s1"), "events.jsonl"), []byte(
		`{"kind":"prompt","seq":1}`+"\n"+`{"kind":"prompt","seq":2}`+"\n"), 0o600)
	if evs, _ := s.ReadEvents("s1", 1); len(evs) != 1 || evs[0].Seq != 2 {
		t.Fatalf("%v", evs)
	}
	if last, _ := s.LastSeq("s1"); last != 2 {
		t.Fatalf("LastSeq %d", last)
	}
}

// The event stream names where its backlog ends, and a lean one leaves
// out Claude Code's copy of a tool's result.
func TestEventsBacklogHeaderAndLean(t *testing.T) {
	home := t.TempDir()
	m, err := New(Options{Home: home, Registry: &Registry{}})
	if err != nil {
		t.Fatal(err)
	}
	id := "abc123def456"
	os.MkdirAll(m.store.Dir(id), 0o700)
	meta, _ := json.Marshal(Meta{ID: id, Status: StatusExited})
	os.WriteFile(filepath.Join(m.store.Dir(id), "meta.json"), meta, 0o600)
	writeLog(t, m.store, id, 1, 3, 5, false)
	up := `{"update":{"sessionUpdate":"tool_call_update","toolCallId":"c1","status":"completed","_meta":{"claudeCode":{"toolName":"Read","toolResponse":{"file":"` + strings.Repeat("z", 5000) + `"}}}}}`
	line, _ := json.Marshal(Event{Seq: 4, Session: id, Kind: EventUpdate, Data: json.RawMessage(up)})
	f, _ := os.OpenFile(filepath.Join(m.store.Dir(id), "events.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	f.Write(append(line, '\n'))
	f.Close()
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	get := func(q string) (string, string) {
		res, err := http.Get(srv.URL + "/v1/sessions/" + id + "/events?" + q)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var b bytes.Buffer
		b.ReadFrom(res.Body)
		return res.Header.Get(BacklogHeader), b.String()
	}
	h, body := get("since=0&lean=1")
	if h != "4" {
		t.Fatalf("backlog header %q, want 4", h)
	}
	if strings.Contains(body, "toolResponse") || !strings.Contains(body, `"toolName":"Read"`) || !strings.Contains(body, `"toolCallId":"c1"`) {
		t.Fatalf("lean stream kept the tool response or lost the call:\n%.300s", body)
	}
	if _, body := get("since=0"); !strings.Contains(body, "toolResponse") {
		t.Fatal("a stream not asked lean must be the log as it is (other machines copy it)")
	}
	if h, _ := get("since=9"); h != "9" {
		t.Fatalf("backlog header %q when nothing is past since, want 9", h)
	}
	_ = fmt.Sprint
}

// The backlog a stream names is what it sends: an event published but
// not logged (a failed write) is not in it, or the app opening the
// conversation would wait for that seq until the next live event.
func TestSubscribeBacklogIsWhatIsSent(t *testing.T) {
	m, err := New(Options{Home: t.TempDir(), Registry: &Registry{}})
	if err != nil {
		t.Fatal(err)
	}
	id := "abc123def456"
	os.MkdirAll(m.store.Dir(id), 0o700)
	writeLog(t, m.store, id, 1, 5, 5, false)
	s := &Session{m: m, meta: Meta{ID: id}, seq: 7, subs: map[chan Event]struct{}{}}
	past, _, last, err := s.subscribe(5)
	if err != nil || len(past) != 0 || last != 5 {
		t.Fatalf("since 5: %d past, backlog %d, %v; want 0 and 5", len(past), last, err)
	}
	past, _, last, _ = s.subscribe(2)
	if len(past) != 3 || last != 5 {
		t.Fatalf("since 2: %d past, backlog %d; want 3 and 5", len(past), last)
	}
}
