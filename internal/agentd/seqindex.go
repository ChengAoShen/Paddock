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
// event after since, in order: the lines whose seq it can read without
// decoding and is not after since are skipped. It reads what waits in
// the open log first.
// It returns the index as it now is (nil when there is no log).
func (s *Store) scanEvents(id string, since int64, fn func(line []byte)) (*seqIndex, error) {
	s.Flush(id)
	f, err := os.Open(filepath.Join(s.Dir(id), "events.jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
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
	pos := off
	lastMark := int64(-seqMarkEvery)
	if n := len(work.marks); n > 0 {
		lastMark = work.marks[n-1].off
	}
	for {
		line, rerr := br.ReadBytes('\n')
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
// it has none), reading only what the index has not seen.
func (s *Store) LastSeq(id string) (int64, error) {
	var from int64
	s.seqMu.Lock()
	if x := s.seqs[id]; x != nil && !x.unordered {
		from = x.last
	}
	s.seqMu.Unlock()
	x, err := s.scanEvents(id, from, func([]byte) {})
	if err != nil || x == nil {
		return 0, err
	}
	if !x.unordered && x.covered > 0 {
		return x.last, nil
	}
	// a log of an unusual shape: its lines are decoded
	var last int64
	_, err = s.scanEvents(id, 0, func(line []byte) {
		var e struct {
			Seq int64 `json:"seq"`
		}
		if json.Unmarshal(line, &e) == nil {
			last = max(last, e.Seq)
		}
	})
	return last, err
}
