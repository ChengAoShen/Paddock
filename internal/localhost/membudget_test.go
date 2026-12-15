package localhost

import (
	"bufio"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/agentd"
)

// The Hub's memory budget (docs/CODE.md, "Memory"): the Hub the desktop
// app hosts, started on a home with many conversations and two long ones
// (tens of MB of log each), then opening a long one, must keep its live
// Go heap small. 0.0.21 read every log whole at start (a peak of ~390 MB
// on a real home) and held a whole log while an app opened it.
//
// The live heap is runtime/metrics' /gc/heap/live:bytes, what a collection
// found reachable. While the Hub works a sampler forces a collection every
// 5 ms and keeps the highest result, so a log held whole shows; at each
// checkpoint, after a collection, it also notes HeapInuse. Every figure is
// a delta from a base taken after runtime.GC and debug.FreeOSMemory.
//
// The test runs in a process of its own (the test binary run again for this
// test alone) with GODEBUG=gcstoptheworld=1: Hubs that other tests in the
// package started stay out of its heap, and a collection marks with the
// world stopped. A concurrent mark counts as live whatever is allocated
// while it runs, and on a busy machine it runs long: peaks of 16-47 MB
// against ~10 MB idle, from load alone.
const (
	budgetStartPeak = 16 << 20 // starting: the import of every log
	budgetOpenPeak  = 16 << 20 // an app opening a long conversation
	budgetSealPeak  = 16 << 20 // sealing every log into its archive (.zst)
	budgetSettled   = 8 << 20  // after both, collected
	longLogBytes    = 40 << 20 // each long conversation's log
	shortConvs      = 60
)

const memBudgetChild = "PADDOCK_MEMBUDGET_CHILD"

func TestLoadedHubMemoryBudget(t *testing.T) {
	if os.Getenv(memBudgetChild) != "1" {
		args := []string{"-test.run=^TestLoadedHubMemoryBudget$", "-test.count=1", "-test.v"}
		if testing.Short() {
			args = append(args, "-test.short")
		}
		cmd := exec.Command(os.Args[0], args...)
		// gcstoptheworld: each collection marks with the world stopped, so
		// what it finds live is what is reachable, not also what the Hub
		// allocated while a concurrent mark ran (which grows with the
		// machine's load)
		cmd.Env = append(os.Environ(), memBudgetChild+"=1", "GODEBUG=gcstoptheworld=1")
		out, err := cmd.CombinedOutput()
		logged := false
		for _, line := range strings.Split(string(out), "\n") {
			if _, msg, ok := strings.Cut(line, "membudget_test.go:"); ok {
				_, msg, _ = strings.Cut(msg, ": ")
				t.Log(msg)
				logged = true
			}
		}
		switch {
		case err != nil && logged:
			t.Fatalf("over budget (above): %v", err)
		case err != nil:
			t.Fatalf("the measuring process failed: %v\n%s", err, out)
		}
		return
	}
	memBudget(t)
}

func memBudget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	gw, ad := freeAddr(t), freeAddr(t)
	cfg := `{"listen": "` + gw + `", "discover": false, "providers": [{"id":"antigravity","kind":"antigravity","disabled":true},{"id":"gemini-cli","kind":"gemini-cli","disabled":true}]}`
	if err := os.WriteFile(filepath.Join(home, "gateway.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := agentd.NewStore(filepath.Join(home, "sessions"))
	if err != nil {
		t.Fatal(err)
	}
	longs := []string{"long00000001", "long00000002"}
	lastSeq := map[string]int64{}
	for _, id := range longs {
		lastSeq[id] = writeConv(t, st, id, longLogBytes)
	}
	for i := range shortConvs {
		writeConv(t, st, fmt.Sprintf("short%07d", i), 256<<10)
	}

	base := liveHeap()
	baseInuse := heapInuse()
	peak := sampleLive(t)
	checkpoint := func(name string) {
		t.Helper()
		t.Logf("%s: heap in use after a collection %.1f MB over the base", name, float64(int64(heapInuse())-int64(baseInuse))/(1<<20))
	}

	s, err := Start(Options{Agentd: ad})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	waitImported(t, filepath.Join(home, "paddock.db"), longs[1], lastSeq[longs[1]])
	p := peak.take()
	t.Logf("start: live heap peak %.1f MB over the base", float64(p-base)/(1<<20))
	checkpoint("start")
	if p > base+budgetStartPeak {
		t.Errorf("starting on %d conversations (two of %d MB): live heap peaked %d MB over the base, budget %d MB",
			shortConvs+2, longLogBytes>>20, (p-base)>>20, budgetStartPeak>>20)
	}

	// an app opens the first long conversation: the folded stream's
	// backlog patch, the whole window
	res, err := http.Get("http://" + ad + "/v1/sessions/" + longs[0] + "/items?since=0")
	if err != nil {
		t.Fatal(err)
	}
	br := bufio.NewReaderSize(res.Body, 1<<20)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("items: %v", err)
		}
		if strings.HasPrefix(line, "data: ") {
			break // the backlog is in
		}
	}
	res.Body.Close()
	p = peak.take()
	t.Logf("open: live heap peak %.1f MB over the base", float64(p-base)/(1<<20))
	checkpoint("open")
	if p > base+budgetOpenPeak {
		t.Errorf("opening a conversation of %d MB: live heap peaked %d MB over the base, budget %d MB",
			longLogBytes>>20, (p-base)>>20, budgetOpenPeak>>20)
	}
	// every log sealed (logarchive.go: the housekeeping does it to logs
	// quiet for a day), then the long one opened again, from its archive
	if _, err := s.Manager.SealLogs(time.Now().Add(72 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	res, err = http.Get("http://" + ad + "/v1/sessions/" + longs[0] + "/items?since=0")
	if err != nil {
		t.Fatal(err)
	}
	br = bufio.NewReaderSize(res.Body, 1<<20)
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("items from the archive: %v", err)
		}
		if strings.HasPrefix(line, "data: ") {
			break
		}
	}
	res.Body.Close()
	p = peak.take()
	t.Logf("seal and open from the archive: live heap peak %.1f MB over the base", float64(p-base)/(1<<20))
	checkpoint("seal")
	if p > base+budgetSealPeak {
		t.Errorf("sealing %d logs and opening one from its archive: live heap peaked %d MB over the base, budget %d MB",
			shortConvs+2, (p-base)>>20, budgetSealPeak>>20)
	}
	peak.stop()
	l := liveHeap()
	t.Logf("settled: live heap %.1f MB over the base", float64(l-base)/(1<<20))
	checkpoint("settled")
	if l > base+budgetSettled {
		t.Errorf("settled: live heap %d MB over the base, budget %d MB", (l-base)>>20, budgetSettled>>20)
	}
}

// writeConv writes a stopped session of an agent at work whose log is
// about size bytes: prompts, reads of files, edits with diffs, commands
// with output, replies. It returns the log's last seq.
func writeConv(t *testing.T, st *agentd.Store, id string, size int) int64 {
	t.Helper()
	now := time.Now().UTC().Add(-time.Hour)
	if err := st.Save(agentd.Meta{ID: id, Agent: "fake", Status: agentd.StatusStopped, Title: id, Created: now, Updated: now}); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(filepath.Join(st.Dir(id), "events.jsonl"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	file := strings.Repeat("func f() { return strings.TrimSpace(x) } // some code here\n", 200) // ~12 KB
	seq, written := int64(0), 0
	put := func(kind string, data any) {
		seq++
		b, _ := json.Marshal(data)
		line, _ := json.Marshal(agentd.Event{Seq: seq, Time: now, Session: id, Kind: kind, Data: b})
		written += len(line) + 1
		w.Write(line)
		w.WriteByte('\n')
	}
	upd := func(v any) { put(agentd.EventUpdate, map[string]any{"update": v}) }
	for i := 0; written < size; i++ {
		tc := fmt.Sprintf("t%d", i)
		switch i % 5 {
		case 0:
			put(agentd.EventPrompt, map[string]any{"text": fmt.Sprintf("step %d: go on", i)})
		case 1:
			upd(map[string]any{"sessionUpdate": "tool_call", "toolCallId": tc, "title": "Read a.go", "kind": "read", "status": "pending",
				"rawInput": map[string]any{"file_path": "/x/a.go"}})
			upd(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": tc, "status": "completed",
				"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": file}}}})
		case 2:
			upd(map[string]any{"sessionUpdate": "tool_call", "toolCallId": tc, "title": "Edit a.go", "kind": "edit", "status": "pending",
				"rawInput": map[string]any{"file_path": "/x/a.go", "old_string": file[:4000], "new_string": file[:4000] + "x"},
				"content":  []any{map[string]any{"type": "diff", "path": "/x/a.go", "oldText": file, "newText": file + "x\n"}}})
			upd(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": tc, "status": "completed"})
		case 3:
			upd(map[string]any{"sessionUpdate": "tool_call", "toolCallId": tc, "title": "go test ./...", "kind": "execute", "status": "pending",
				"rawInput": map[string]any{"command": "go test ./..."}})
			upd(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": tc, "status": "completed",
				"rawOutput": map[string]any{"stdout": file[:6000]}})
		case 4:
			for range 20 {
				upd(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": "done, and on to the next. "}})
			}
			put(agentd.EventTurnEnd, map[string]any{"stopReason": "end_turn"})
		}
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	return seq
}

// waitImported waits until the Hub's store has imported a session's log
// up to seq (the import of every log at start is done: it goes in the
// order of the index, and this is the last long one).
func waitImported(t *testing.T, path, id string, seq int64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		if db, err := sql.Open("sqlite", "file:"+path+"?mode=ro"); err == nil {
			var got int64
			_ = db.QueryRow("SELECT imported_seq FROM sessions WHERE id = ?", id).Scan(&got)
			db.Close()
			if got >= seq {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s not imported up to %d", id, seq)
}

// liveHeap is the live heap after two complete collections, with the
// freed memory given back.
func liveHeap() uint64 {
	runtime.GC()
	runtime.GC()
	debug.FreeOSMemory()
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

// heapInuse is HeapInuse after a complete collection.
func heapInuse() uint64 {
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapInuse
}

// liveSampler keeps the highest live heap seen since its last take.
type liveSampler struct {
	max  atomic.Uint64
	done chan struct{}
	wg   sync.WaitGroup
}

func sampleLive(t *testing.T) *liveSampler {
	p := &liveSampler{done: make(chan struct{})}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
		tick := time.NewTicker(5 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-p.done:
				return
			case <-tick.C:
			}
			// a complete collection, then what it found live: not the
			// runtime's own cycles, whose long marks under load count
			// what is allocated during them
			runtime.GC()
			metrics.Read(s)
			if v := s[0].Value.Uint64(); v > p.max.Load() {
				p.max.Store(v)
			}
		}
	}()
	t.Cleanup(p.stop)
	return p
}

func (p *liveSampler) take() uint64 {
	runtime.GC() // a collection now, for what is live at the end
	s := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	metrics.Read(s)
	return max(p.max.Swap(0), s[0].Value.Uint64())
}

func (p *liveSampler) stop() {
	select {
	case <-p.done:
	default:
		close(p.done)
	}
	p.wg.Wait()
}
