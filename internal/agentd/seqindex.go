package agentd

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// seqIndex says where in a session's events.jsonl the lines of some
// seqs begin, so that reading the events since a seq starts near it
// rather than at the top. An app opening a conversation it already holds
// asks for the events since the last it has; with a log of tens of
// megabytes, decoding the whole of it under the session's lock (subscribe)
// for the few events at its end kept the session waiting and the app's
// conversation empty for a second and more.
//
// The index is built as the log is read and kept for as long as the file
// is the same one, growing: a file replaced or cut (another Store wrote
// it, a test) is read from its start again.
type seqIndex struct {
	file os.FileInfo
	// covered is how far the file has been read into the index (the end
	// of its last whole line), last the seq of that line.
	covered int64
	last    int64
	marks   []seqMark // in file order, one every seqMarkEvery bytes
	// unordered: a seq came that was not more than the one before it, or
	// a line whose seq is not read from its start (lineSeq); the marks
	// cannot be trusted to skip anything then.
	unordered bool
}

type seqMark struct {
	seq int64
	off int64 // where its line begins
}

// seqMarkEvery is how many bytes of the log lie between two marks at
// least: the most read and skipped to reach a seq.
const seqMarkEvery = 256 << 10

// start returns where to start reading for the events after since.
func (x *seqIndex) start(since int64) int64 {
	if x == nil || x.unordered || since <= 0 || len(x.marks) == 0 {
		return 0
	}
	// the last mark at or before since: its line and those up to since
	// are skipped by their seq, without decoding them
	i := sort.Search(len(x.marks), func(i int) bool { return x.marks[i].seq > since })
	if i == 0 {
		return 0
	}
	return x.marks[i-1].off
}

// lineSeq reads the seq of a line the Store wrote ({"seq":N,...}) without
// decoding the rest of it; ok is false for a line of another shape.
func lineSeq(line []byte) (int64, bool) {
	const pre = `{"seq":`
	if !bytes.HasPrefix(line, []byte(pre)) {
		return 0, false
	}
	var n int64
	i := len(pre)
	for ; i < len(line) && line[i] >= '0' && line[i] <= '9'; i++ {
		n = n*10 + int64(line[i]-'0')
	}
	if i == len(pre) || i >= len(line) || (line[i] != ',' && line[i] != '}') {
		return 0, false
	}
	return n, true
}

// scanEvents calls fn with each line of a session's log that may hold an
// event after since, in order: the archive's frames that can hold one
// (logarchive.go), a .sealing file, then the tail, whose lines with a
// seq it can read without decoding and not after since are skipped.
// Lines read twice (a seal ending during the read, or cut short by a
// crash) are dropped by their seq. It reads what waits in the open log
// first.
// It returns the tail's index as it now is (nil when there is no tail).
func (s *Store) scanEvents(id string, since int64, fn func(line []byte)) (*seqIndex, error) {
	s.Flush(id)
	g, err := s.openSegs(id)
	if err != nil {
		return nil, err
	}
	defer g.close()
	var floor int64 // the highest seq of the files before the tail
	if g.arc != nil {
		if err := scanArchive(g.arc, g.ax, since, fn); err != nil {
			return nil, err
		}
		floor = g.ax.last
	}
	if g.sealing != nil {
		f := floor
		if err := eachLine(g.sealing, func(t []byte) {
			seq := anySeq(t)
			floor = max(floor, seq)
			if q, ok := lineSeq(t); ok && (q <= since || q <= f) {
				return
			}
			fn(t)
		}); err != nil {
			return nil, err
		}
	}
	if g.tail == nil {
		return nil, nil
	}
	if floor > 0 {
		inner := fn
		fn = func(t []byte) {
			if seq, ok := lineSeq(t); ok && seq <= floor {
				return // read already, from the archive
			}
			inner(t)
		}
	}
	return s.scanTail(id, g.tail, since, fn)
}

// scanTail is scanEvents for the tail, open as f.
func (s *Store) scanTail(id string, f *os.File, since int64, fn func(line []byte)) (*seqIndex, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	s.seqMu.Lock()
	x := s.seqs[id]
	if x != nil && (!os.SameFile(x.file, fi) || fi.Size() < x.covered) {
		x = nil // another file, or cut: read anew
	}
	if x == nil {
		x = &seqIndex{file: fi}
	}
	off := x.start(since)
	if off > 0 && !markHolds(f, off, x) {
		// written anew in place: the marks are of another log
		x = &seqIndex{file: fi}
		off = 0
	}
	// The index is the caller's copy from here: what it learns is put
	// back at the end, unless another read put back more meanwhile.
	work := *x
	work.file = fi
	work.marks = append([]seqMark(nil), x.marks...)
	s.seqMu.Unlock()

	if off > 0 {
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return nil, err
		}
	}
	br := bufio.NewReaderSize(f, 1<<16)
	var buf []byte // the line being read, reused: fn must not keep it
	pos := off
	lastMark := int64(-seqMarkEvery)
	if n := len(work.marks); n > 0 {
		lastMark = work.marks[n-1].off
	}
	for {
		line, rerr := readLine(br, buf[:0])
		buf = line
		at := pos
		pos += int64(len(line))
		whole := len(line) > 0 && line[len(line)-1] == '\n'
		if t := bytes.TrimSpace(line); len(t) > 0 {
			seq, ok := lineSeq(t)
			if whole && at >= work.covered {
				// a line not in the index yet
				switch {
				case !ok, seq <= work.last && work.covered > 0:
					work.unordered = true
				default:
					if at-lastMark >= seqMarkEvery {
						work.marks = append(work.marks, seqMark{seq: seq, off: at})
						lastMark = at
					}
					work.last = seq
				}
				work.covered = pos
			}
			if !ok || seq > since || work.unordered {
				fn(t)
			}
		} else if whole && at >= work.covered {
			work.covered = pos
		}
		if rerr != nil {
			break
		}
	}
	s.seqMu.Lock()
	if s.seqs == nil {
		s.seqs = map[string]*seqIndex{}
	}
	if cur := s.seqs[id]; cur == nil || !os.SameFile(cur.file, fi) || cur.covered <= work.covered {
		s.seqs[id] = &work
	}
	s.seqMu.Unlock()
	return &work, nil
}

// readLine appends the next line of br (with its '\n', if it has one) to
// buf and returns it: one buffer for every line of a log, where
// ReadBytes made a new one for each (gigabytes of garbage for a Hub
// reading its logs at start).
func readLine(br *bufio.Reader, buf []byte) ([]byte, error) {
	for {
		part, err := br.ReadSlice('\n')
		buf = append(buf, part...)
		if err != bufio.ErrBufferFull {
			if cap(buf) > 4<<20 && len(buf) < 1<<20 {
				buf = bytes.Clone(buf) // let a huge line's buffer go
			}
			return buf, err
		}
	}
}

// markHolds reports whether the line at off still begins with the seq
// the index marked there.
func markHolds(f *os.File, off int64, x *seqIndex) bool {
	var want int64 = -1
	for _, m := range x.marks {
		if m.off == off {
			want = m.seq
		}
	}
	var b [40]byte
	n, _ := f.ReadAt(b[:], off)
	got, ok := lineSeq(b[:n])
	return ok && got == want
}

// LastSeq returns the seq of the last event in a session's log (0 when
// it has none), reading only what the indexes have not seen: an archive
// answers from its frames' headers.
func (s *Store) LastSeq(id string) (int64, error) {
	s.Flush(id)
	g, err := s.openSegs(id)
	if err != nil {
		return 0, err
	}
	defer g.close()
	var last int64
	if g.ax != nil {
		last = g.ax.last
	}
	if g.sealing != nil {
		n, err := maxSeq(g.sealing)
		if err != nil {
			return 0, err
		}
		last = max(last, n)
	}
	if g.tail == nil {
		return last, nil
	}
	var from int64
	s.seqMu.Lock()
	if x := s.seqs[id]; x != nil && !x.unordered {
		from = x.last
	}
	s.seqMu.Unlock()
	x, err := s.scanTail(id, g.tail, from, func([]byte) {})
	if err != nil {
		return 0, err
	}
	if !x.unordered && x.covered > 0 {
		return max(last, x.last), nil
	}
	// a log of an unusual shape: its lines are decoded
	if _, err := g.tail.Seek(0, io.SeekStart); err != nil {
		return 0, err
	}
	n, err := maxSeq(g.tail)
	return max(last, n), err
}

// TailSeq returns the seq of the last line of a session's log (0 when it
// has none), read from the end of the tail: a log of tens of MB is not
// read to learn where it ends. With no tail, or a seal under way, it is
// LastSeq (an archive answers from its frames' headers). A last line of
// another shape is decoded.
func (s *Store) TailSeq(id string) (int64, error) {
	s.Flush(id)
	if _, err := os.Stat(filepath.Join(s.Dir(id), logSealing)); err == nil {
		return s.LastSeq(id)
	}
	f, err := os.Open(filepath.Join(s.Dir(id), "events.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return s.LastSeq(id)
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	end := fi.Size()
	// skip the trailing newlines and spaces
	var c [1]byte
	for end > 0 {
		if _, err := f.ReadAt(c[:], end-1); err != nil {
			return 0, err
		}
		if c[0] != '\n' && c[0] != '\r' && c[0] != ' ' && c[0] != '\t' {
			break
		}
		end--
	}
	if end == 0 {
		return s.LastSeq(id) // an empty tail: the archive's
	}
	// back to the start of the last line, a block at a time
	start := int64(0)
	const block = 64 << 10
	b := make([]byte, block)
	for at := end; at > 0; {
		n := int64(block)
		if at < n {
			n = at
		}
		if _, err := f.ReadAt(b[:n], at-n); err != nil {
			return 0, err
		}
		if i := bytes.LastIndexByte(b[:n], '\n'); i >= 0 {
			start = at - n + int64(i) + 1
			break
		}
		at -= n
	}
	var head [40]byte
	k, _ := f.ReadAt(head[:], start)
	if seq, ok := lineSeq(head[:k]); ok {
		return seq, nil
	}
	line := make([]byte, end-start)
	if _, err := f.ReadAt(line, start); err != nil {
		return 0, err
	}
	var e struct {
		Seq int64 `json:"seq"`
	}
	_ = json.Unmarshal(line, &e)
	return e.Seq, nil
}
