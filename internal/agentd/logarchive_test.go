package agentd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"
)

// smallFrames makes frames of about n bytes of text for a test.
func smallFrames(t *testing.T, n int) {
	old := sealFrameRaw
	sealFrameRaw = n
	t.Cleanup(func() { sealFrameRaw = old })
}

// readsOf is what the readers give for a session: everything, the
// events since its middle, since its last, and LastSeq.
type reads struct {
	all, mid, end []Event
	last          int64
}

func readsOf(t *testing.T, s *Store, id string, mid int64) reads {
	t.Helper()
	var r reads
	var err error
	if r.all, err = s.ReadEvents(id, 0); err != nil {
		t.Fatal(err)
	}
	if r.mid, err = s.ReadEvents(id, mid); err != nil {
		t.Fatal(err)
	}
	if r.last, err = s.LastSeq(id); err != nil {
		t.Fatal(err)
	}
	if r.end, err = s.ReadEvents(id, r.last); err != nil {
		t.Fatal(err)
	}
	return r
}

func sameReads(t *testing.T, what string, got, want reads) {
	t.Helper()
	if got.last != want.last || len(got.end) != 0 {
		t.Fatalf("%s: LastSeq %d (want %d), %d events after it", what, got.last, want.last, len(got.end))
	}
	for _, c := range []struct {
		name string
		g, w []Event
	}{{"all", got.all, want.all}, {"mid", got.mid, want.mid}} {
		if !reflect.DeepEqual(c.g, c.w) {
			gf, gl, gn := seqsOf(c.g)
			wf, wl, wn := seqsOf(c.w)
			t.Fatalf("%s: %s gives %d..%d (%d), want %d..%d (%d)", what, c.name, gf, gl, gn, wf, wl, wn)
		}
	}
}

// onceEach fails unless evs are seqs 1..n, each once, in order.
func onceEach(t *testing.T, what string, evs []Event, n int) {
	t.Helper()
	if len(evs) != n {
		f, l, c := seqsOf(evs)
		t.Fatalf("%s: %d..%d (%d events), want 1..%d", what, f, l, c, n)
	}
	for i, e := range evs {
		if e.Seq != int64(i+1) {
			t.Fatalf("%s: event %d has seq %d", what, i, e.Seq)
		}
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// A sealed log reads as it did before: all of it, since its middle,
// since its end, its last seq; with a tail after the seal, and after a
// second seal.
func TestSealThenRead(t *testing.T) {
	smallFrames(t, 8<<10)
	s, _ := NewStore(t.TempDir())
	writeLog(t, s, "s1", 1, 1000, 200, false) // ~250 KB: ~30 frames
	before := readsOf(t, s, "s1", 500)
	onceEach(t, "before", before.all, 1000)
	if _, err := s.seal("s1"); err != nil {
		t.Fatal(err)
	}
	dir := s.Dir("s1")
	if exists(filepath.Join(dir, logTail)) || exists(filepath.Join(dir, logSealing)) || !exists(filepath.Join(dir, logArchive)) {
		t.Fatal("after a seal the archive alone is left")
	}
	if fi, _ := os.Stat(filepath.Join(dir, logArchive)); fi.Size() > 250<<10/3 {
		t.Fatalf("archive is %d bytes: not compressed", fi.Size())
	}
	if x := s.arcs["s1"]; x != nil && len(x.frames) < 10 {
		t.Fatalf("%d frames", len(x.frames))
	}
	// a fresh Store (a restart) reads the same, LastSeq from the headers
	s2, _ := NewStore(s.root)
	sameReads(t, "sealed", readsOf(t, s2, "s1", 500), before)
	sameReads(t, "sealed, same store", readsOf(t, s, "s1", 500), before)

	// a tail after the seal (a session that ran again)
	writeLog(t, s, "s1", 1001, 300, 200, true)
	withTail := readsOf(t, s, "s1", 500)
	onceEach(t, "with tail", withTail.all, 1300)
	if withTail.last != 1300 {
		t.Fatalf("LastSeq %d", withTail.last)
	}
	if evs, _ := s.ReadEvents("s1", 1100); len(evs) != 200 || evs[0].Seq != 1101 {
		t.Fatalf("since 1100 in the tail: %d events", len(evs))
	}
	// the second seal adds frames
	if _, err := s.seal("s1"); err != nil {
		t.Fatal(err)
	}
	sameReads(t, "two seals", readsOf(t, s, "s1", 500), withTail)
	sameReads(t, "two seals, new store", readsOf(t, s2, "s1", 500), withTail)
	// and appends after it continue from the archive's last seq
	l, last, err := s.openLog("s1")
	if err != nil || last != 1300 {
		t.Fatalf("openLog after seals: last %d %v", last, err)
	}
	l.Close()
}

// The common read, the events since the last one the app has, does not
// decode the archive.
func TestSealedReadSinceLastSkipsArchive(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	writeLog(t, s, "s1", 1, 100, 100, false)
	s.seal("s1")
	writeLog(t, s, "s1", 101, 5, 100, true)
	// spoil the frames' data (not the headers): a read that decodes them fails
	p := filepath.Join(s.Dir("s1"), logArchive)
	b, _ := os.ReadFile(p)
	x := walkArchive(bytes.NewReader(b), int64(len(b)))
	for _, fr := range x.frames {
		for i := fr.off + 4; i < fr.off+fr.Len; i++ {
			b[i] = 0
		}
	}
	os.WriteFile(p, b, 0o600)
	evs, err := s.ReadEvents("s1", 100)
	if err != nil || len(evs) != 5 {
		t.Fatalf("since the archive's last: %d events, %v", len(evs), err)
	}
	if n, err := s.LastSeq("s1"); err != nil || n != 105 {
		t.Fatalf("LastSeq %d %v", n, err)
	}
	if _, err := s.ReadEvents("s1", 0); err == nil {
		t.Fatal("the spoiled archive was not read for since 0")
	}
}

// A .sealing file left by a crash, before the archive took its lines
// and after: readers give each event once, and the next pass finishes
// the seal without losing any.
func TestSealCrashLeftovers(t *testing.T) {
	smallFrames(t, 4<<10)
	t.Run("before the archive", func(t *testing.T) {
		s, _ := NewStore(t.TempDir())
		writeLog(t, s, "s1", 1, 200, 100, false)
		s.seal("s1")
		writeLog(t, s, "s1", 201, 100, 100, true)
		dir := s.Dir("s1")
		// crash right after step 1: the tail renamed, nothing archived
		os.Rename(filepath.Join(dir, logTail), filepath.Join(dir, logSealing))
		writeLog(t, s, "s1", 301, 50, 100, true) // the new tail
		os.WriteFile(filepath.Join(dir, sealTempPrefix+"cut"), []byte("half an archive"), 0o600)
		onceEach(t, "left .sealing", readsOf(t, s, "s1", 0).all, 350)
		if n, _ := s.LastSeq("s1"); n != 350 {
			t.Fatalf("LastSeq %d", n)
		}
		if evs, _ := s.ReadEvents("s1", 250); len(evs) != 100 || evs[0].Seq != 251 {
			t.Fatalf("since 250: %d", len(evs))
		}
		if _, err := s.seal("s1"); err != nil { // finishes the left one first
			t.Fatal(err)
		}
		if !exists(filepath.Join(dir, logTail)) {
			t.Fatal("the new tail was taken while a left seal was finished")
		}
		if exists(filepath.Join(dir, logSealing)) || exists(filepath.Join(dir, sealTempPrefix+"cut")) {
			t.Fatal("leftovers stay")
		}
		onceEach(t, "after the pass", readsOf(t, s, "s1", 0).all, 350)
		s.seal("s1")
		onceEach(t, "after the next", readsOf(t, s, "s1", 0).all, 350)
	})
	t.Run("after the archive", func(t *testing.T) {
		s, _ := NewStore(t.TempDir())
		writeLog(t, s, "s1", 1, 200, 100, false)
		s.seal("s1")
		writeLog(t, s, "s1", 201, 100, 100, true)
		dir := s.Dir("s1")
		tail, _ := os.ReadFile(filepath.Join(dir, logTail))
		s.seal("s1")
		// crash before the .sealing file was removed: the archive holds
		// its lines already, and a writer added two more to it
		os.WriteFile(filepath.Join(dir, logSealing), tail, 0o600)
		writeLog(t, s, "s1", 301, 2, 100, true)
		os.Rename(filepath.Join(dir, logTail), filepath.Join(dir, "x"))
		b, _ := os.ReadFile(filepath.Join(dir, "x"))
		f, _ := os.OpenFile(filepath.Join(dir, logSealing), os.O_APPEND|os.O_WRONLY, 0)
		f.Write(b)
		f.Close()
		os.Remove(filepath.Join(dir, "x"))
		writeLog(t, s, "s1", 303, 10, 100, true)
		onceEach(t, "left .sealing", readsOf(t, s, "s1", 0).all, 312)
		if n, _ := s.LastSeq("s1"); n != 312 {
			t.Fatalf("LastSeq %d", n)
		}
		if evs, _ := s.ReadEvents("s1", 250); len(evs) != 62 || evs[0].Seq != 251 {
			t.Fatalf("since 250: %d", len(evs))
		}
		s.seal("s1")
		onceEach(t, "after the pass", readsOf(t, s, "s1", 0).all, 312)
		s.seal("s1")
		onceEach(t, "after the next", readsOf(t, s, "s1", 0).all, 312)
		if exists(filepath.Join(dir, logSealing)) || exists(filepath.Join(dir, logTail)) {
			t.Fatal("leftovers stay")
		}
	})
	t.Run("archive cut short", func(t *testing.T) {
		s, _ := NewStore(t.TempDir())
		writeLog(t, s, "s1", 1, 200, 100, false)
		s.seal("s1")
		// a write cut in the middle of a frame at the archive's end
		f, _ := os.OpenFile(filepath.Join(s.Dir("s1"), logArchive), os.O_APPEND|os.O_WRONLY, 0)
		f.Write([]byte{0x5E, 0x2A, 0x4D, 0x18, 200, 0, 0, 0, '{'})
		f.Close()
		onceEach(t, "cut archive", readsOf(t, s, "s1", 0).all, 200)
		writeLog(t, s, "s1", 201, 10, 100, true)
		s.seal("s1")
		onceEach(t, "after a seal", readsOf(t, s, "s1", 0).all, 210)
		b, _ := os.ReadFile(filepath.Join(s.Dir("s1"), logArchive))
		if x := walkArchive(bytes.NewReader(b), int64(len(b))); x.end != int64(len(b)) {
			t.Fatal("the cut bytes stay in the archive")
		}
	})
}

// A 0.0.21 log (the tail alone) reads as before, and a pass leaves a
// log that is small or recent alone.
func TestPlainLogReadsAndSealChoice(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	writeLog(t, s, "old", 1, 50, 2000, false) // ~100 KB
	writeLog(t, s, "small", 1, 3, 10, false)
	writeLog(t, s, "busy", 1, 50, 2000, false)
	writeLog(t, s, "open", 1, 50, 2000, false)
	writeLog(t, s, "recent", 1, 50, 2000, false)
	for _, m := range []Meta{{ID: "old", Status: StatusStopped}, {ID: "small", Status: StatusStopped},
		{ID: "busy", Status: StatusRunning}, {ID: "open", Status: StatusIdle}, {ID: "recent", Status: StatusExited}} {
		s.Save(m)
	}
	r := readsOf(t, s, "old", 25)
	onceEach(t, "plain", r.all, 50)
	if r.last != 50 || len(r.mid) != 25 {
		t.Fatalf("plain: last %d, since 25 %d", r.last, len(r.mid))
	}
	now := time.Now()
	past := now.Add(-2 * time.Hour)
	for _, id := range []string{"old", "small", "busy", "open"} {
		os.Chtimes(filepath.Join(s.Dir(id), logTail), past, past)
	}
	l, _, _ := s.openLog("open")
	res, err := s.SealIdle(now, SealOptions{}, nil)
	if err != nil || res.Sessions != 1 || res.Saved <= 0 {
		t.Fatalf("pass: %+v %v", res, err)
	}
	if !exists(filepath.Join(s.Dir("old"), logArchive)) {
		t.Fatal("the quiet log was not sealed")
	}
	for _, id := range []string{"small", "busy", "open", "recent"} {
		if exists(filepath.Join(s.Dir(id), logArchive)) {
			t.Fatalf("%s was sealed", id)
		}
	}
	sameReads(t, "sealed by the pass", readsOf(t, s, "old", 25), r)
	l.Close()
	// closed now: the next pass takes it; skip leaves one out
	writeLog(t, s, "busy", 51, 1, 10, true)
	os.Chtimes(filepath.Join(s.Dir("open"), logTail), past, past)
	res, _ = s.SealIdle(now, SealOptions{}, func(id string) bool { return id == "open" })
	if res.Sessions != 0 {
		t.Fatalf("skipped: %+v", res)
	}
	res, _ = s.SealIdle(now, SealOptions{}, nil)
	if res.Sessions != 1 || !exists(filepath.Join(s.Dir("open"), logArchive)) {
		t.Fatalf("closed log: %+v", res)
	}
}

// Appends while seals run (a Hub copying another machine's session)
// lose nothing and repeat nothing.
func TestSealDuringAppends(t *testing.T) {
	smallFrames(t, 2<<10)
	s, _ := NewStore(t.TempDir())
	const n = 1500
	data, _ := json.Marshal(map[string]string{"text": "some words of a reply"})
	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(done)
		for i := 1; i <= n; i++ {
			if err := s.Append("s1", Event{Seq: int64(i), Session: "s1", Kind: EventUpdate, Data: data}); err != nil {
				t.Error(err)
				return
			}
		}
	}()
	wg.Add(1)
	go func() { // a reader all along: never a missing or repeated event
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
			}
			evs, err := s.ReadEvents("s1", 0)
			if err != nil {
				t.Error(err)
				return
			}
			for i, e := range evs {
				if e.Seq != int64(i+1) {
					t.Errorf("a read during seals: event %d has seq %d", i, e.Seq)
					return
				}
			}
		}
	}()
	seals := 0
	for {
		select {
		case <-done:
		default:
			if _, err := s.seal("s1"); err == nil {
				seals++
			}
			runtime.Gosched()
			continue
		}
		break
	}
	wg.Wait()
	s.seal("s1")
	onceEach(t, "after appends and seals", readsOf(t, s, "s1", 0).all, n)
	if seals < 2 {
		t.Fatalf("only %d seals ran during the appends", seals)
	}
	t.Logf("%d seals during %d appends", seals, n)
}

// An open log is not sealed; ReadLogText gives the whole text.
func TestSealOpenLogAndText(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	writeLog(t, s, "s1", 1, 10, 10, false)
	l, _, _ := s.openLog("s1")
	if _, err := s.seal("s1"); err != errLogOpen {
		t.Fatalf("open log sealed: %v", err)
	}
	l.Close()
	s.seal("s1")
	writeLog(t, s, "s1", 11, 5, 10, true)
	var all bytes.Buffer
	if err := ReadLogText(s.Dir("s1"), func(r io.Reader) error { _, err := io.Copy(&all, r); return err }); err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(all.Bytes(), []byte("\n")); n != 15 {
		t.Fatalf("text has %d lines", n)
	}
}

// TestSealMeasure seals a real log and reports sizes and times. It runs
// only with PADDOCK_SEAL_LOG set to the log's path (it is copied first).
func TestSealMeasure(t *testing.T) {
	src := os.Getenv("PADDOCK_SEAL_LOG")
	if src == "" {
		t.Skip("PADDOCK_SEAL_LOG not set")
	}
	s, _ := NewStore(t.TempDir())
	os.MkdirAll(s.Dir("big"), 0o700)
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := os.Create(filepath.Join(s.Dir("big"), logTail))
	io.Copy(out, in)
	in.Close()
	out.Close()
	timed := func(what string, f func()) time.Duration {
		runtime.GC()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		peak := uint64(0)
		stop := make(chan struct{})
		var wg sync.WaitGroup
		wg.Add(1)
		go func() {
			defer wg.Done()
			var m runtime.MemStats
			for {
				select {
				case <-stop:
					return
				case <-time.After(5 * time.Millisecond):
					runtime.ReadMemStats(&m)
					peak = max(peak, m.HeapInuse)
				}
			}
		}()
		t0 := time.Now()
		f()
		d := time.Since(t0)
		close(stop)
		wg.Wait()
		runtime.ReadMemStats(&m1)
		t.Logf("%-28s %8v  heap peak %4d MB (from %d MB), allocated %d MB", what, d.Round(time.Millisecond),
			peak>>20, m0.HeapInuse>>20, (m1.TotalAlloc-m0.TotalAlloc)>>20)
		return d
	}
	var last int64
	var n int
	scan := func(since int64) func() {
		return func() {
			n = 0
			s.scanEvents("big", since, func([]byte) { n++ })
		}
	}
	timed("LastSeq, plain", func() { last, _ = s.LastSeq("big") })
	timed("scan all lines, plain", scan(0))
	all := n
	timed("ReadEvents(0), plain", func() { evs, _ := s.ReadEvents("big", 0); n = len(evs) })
	timed("ReadEvents(last-10), plain", func() { evs, _ := s.ReadEvents("big", last-10); n = len(evs) })
	timed("ReadEvents(last), plain", func() { evs, _ := s.ReadEvents("big", last); n = len(evs) })
	s0, _ := NewStore(s.root) // nothing cached
	timed("ReadEvents(last), plain, new", func() { evs, _ := s0.ReadEvents("big", last); n = len(evs) })
	before := logBytes(s.Dir("big"))
	timed("seal", func() {
		if _, err := s.seal("big"); err != nil {
			t.Fatal(err)
		}
	})
	after := logBytes(s.Dir("big"))
	ab, _ := os.ReadFile(filepath.Join(s.Dir("big"), logArchive))
	t.Logf("size %.1f MB -> %.1f MB (%.1fx), %d frames, %d lines, last seq %d", float64(before)/(1<<20), float64(after)/(1<<20),
		float64(before)/float64(after), len(walkArchive(bytes.NewReader(ab), int64(len(ab))).frames), all, last)
	ab = nil
	s2, _ := NewStore(s.root) // nothing cached
	timed("LastSeq, sealed, new store", func() {
		if l, _ := s2.LastSeq("big"); l != last {
			t.Fatalf("LastSeq %d, want %d", l, last)
		}
	})
	timed("scan all lines, sealed", func() {
		c := 0
		s2.scanEvents("big", 0, func([]byte) { c++ })
		if c != all {
			t.Fatalf("%d lines, want %d", c, all)
		}
	})
	timed("ReadEvents(0), sealed", func() { evs, _ := s2.ReadEvents("big", 0); n = len(evs) })
	timed("ReadEvents(last-10), sealed", func() { evs, _ := s2.ReadEvents("big", last-10); n = len(evs) })
	timed("ReadEvents(last), sealed", func() { evs, _ := s2.ReadEvents("big", last); n = len(evs) })
	s3, _ := NewStore(s.root)
	timed("ReadEvents(last), sealed, new", func() { evs, _ := s3.ReadEvents("big", last); n = len(evs) })
}
