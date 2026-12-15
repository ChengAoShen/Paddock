package agentd

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"
)

// A session's log is up to three files, read in this order:
//
//	events.jsonl.zst      sealed history: zstd frames of whole lines
//	events.jsonl.sealing  a seal in progress (or one a crash cut short)
//	events.jsonl          the live tail, plain, append-only
//
// A session that has not been sealed (every 0.0.21 log) has the tail
// alone. Sealing (Store.SealIdle) moves the tail of a session that is not
// running and has been quiet for a while into the archive, where it takes
// about a fifth of the space. A session that runs again appends to a new
// plain tail; the next seal adds frames.
//
// The archive is self-describing: each data frame is preceded by a zstd
// skippable frame holding its header (frameHead: its seqs, raw size and
// compressed length). Walking the headers costs a few small reads, so
// there is no sidecar to keep in step with the archive; `zstd -d` reads
// the file as it is.
const (
	logTail    = "events.jsonl"
	logSealing = "events.jsonl.sealing"
	logArchive = "events.jsonl.zst"
	// sealTempPrefix names the archive being written (in the session's
	// folder); a crash leaves it behind, and the next seal removes it.
	sealTempPrefix = ".zst-"
)

// sealFrameRaw is the raw text a frame holds at most (a line longer than
// that makes a frame of its own): a read since a seq decodes the frames
// after it, not the whole archive.
var sealFrameRaw = 4 << 20

// frameMagic is the magic of the skippable frames that hold the headers
// (any of 0x184D2A50 to 0x184D2A5F is skippable).
const frameMagic = 0x184D2A5E

// frameHead describes the data frame after it.
type frameHead struct {
	First int64 `json:"first"` // the first line's seq
	Last  int64 `json:"last"`  // the highest seq in the frame
	Lines int   `json:"lines"`
	Raw   int64 `json:"raw"` // bytes of text
	Len   int64 `json:"len"` // bytes of the data frame
}

type arcFrame struct {
	frameHead
	off int64 // where the data frame begins
}

// archiveIndex is an archive's frames. end is where the last whole frame
// ends: anything after it (a cut write) is not read, and the next seal
// drops it.
type archiveIndex struct {
	file   os.FileInfo
	frames []arcFrame
	end    int64
	last   int64
}

// walkArchive reads the frame headers of an archive of size bytes.
func walkArchive(f io.ReaderAt, size int64) *archiveIndex {
	x := &archiveIndex{}
	var hdr [8]byte
	off := int64(0)
	for off+8 <= size {
		if _, err := f.ReadAt(hdr[:], off); err != nil {
			break
		}
		n := int64(binary.LittleEndian.Uint32(hdr[4:]))
		if binary.LittleEndian.Uint32(hdr[:4]) != frameMagic || n > 1<<16 || off+8+n > size {
			break
		}
		b := make([]byte, n)
		if _, err := f.ReadAt(b, off+8); err != nil {
			break
		}
		var h frameHead
		if json.Unmarshal(b, &h) != nil || h.Len <= 0 || off+8+n+h.Len > size {
			break
		}
		x.frames = append(x.frames, arcFrame{frameHead: h, off: off + 8 + n})
		off += 8 + n + h.Len
		x.end = off
		x.last = max(x.last, h.Last)
	}
	return x
}

// archiveIndexOf returns the index of a session's archive, open as f,
// from the cache while the file is the same one.
func (s *Store) archiveIndexOf(id string, f *os.File) (*archiveIndex, error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	s.seqMu.Lock()
	x := s.arcs[id]
	s.seqMu.Unlock()
	if x != nil && os.SameFile(x.file, fi) && x.file.Size() == fi.Size() {
		return x, nil
	}
	x = walkArchive(f, fi.Size())
	x.file = fi
	s.seqMu.Lock()
	if s.arcs == nil {
		s.arcs = map[string]*archiveIndex{}
	}
	s.arcs[id] = x
	s.seqMu.Unlock()
	return x, nil
}

// logSegs are a session's log files, open for reading.
type logSegs struct {
	arc, sealing, tail *os.File
	ax                 *archiveIndex
}

// openSegs opens a session's log files. The tail is opened first and the
// archive last: a seal that ends meanwhile has put what the .sealing file
// held (gone when it is opened) in the archive opened after it, and what
// is read twice is dropped by its seq (scanEvents).
func (s *Store) openSegs(id string) (*logSegs, error) {
	dir := s.Dir(id)
	g := &logSegs{}
	var err error
	if g.tail, err = openIf(filepath.Join(dir, logTail)); err != nil {
		return nil, err
	}
	if g.sealing, err = openIf(filepath.Join(dir, logSealing)); err != nil {
		g.close()
		return nil, err
	}
	if g.sealing != nil && g.tail != nil {
		// the tail was renamed to .sealing between the two opens
		a, _ := g.tail.Stat()
		b, _ := g.sealing.Stat()
		if a != nil && b != nil && os.SameFile(a, b) {
			g.sealing.Close()
			g.sealing = nil
		}
	}
	if g.arc, err = openIf(filepath.Join(dir, logArchive)); err != nil {
		g.close()
		return nil, err
	}
	if g.arc != nil {
		if g.ax, err = s.archiveIndexOf(id, g.arc); err != nil {
			g.close()
			return nil, err
		}
	}
	return g, nil
}

func (g *logSegs) close() {
	for _, f := range []*os.File{g.arc, g.sealing, g.tail} {
		if f != nil {
			f.Close()
		}
	}
}

func openIf(path string) (*os.File, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return f, err
}

// scanArchive calls fn with the archive's lines that may hold an event
// after since: frames whose highest seq is not after since are not
// decoded. It reads a frame at a time, streaming.
func scanArchive(f *os.File, x *archiveIndex, since int64, fn func(line []byte)) error {
	if x == nil || since >= x.last {
		return nil
	}
	var dec *zstd.Decoder
	defer func() {
		if dec != nil {
			dec.Close()
		}
	}()
	for _, fr := range x.frames {
		if fr.Last <= since {
			continue
		}
		r := io.NewSectionReader(f, fr.off, fr.Len)
		var err error
		if dec == nil {
			dec, err = zstd.NewReader(r, zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true))
		} else {
			err = dec.Reset(r)
		}
		if err != nil {
			return err
		}
		if err := eachLine(dec, func(t []byte) {
			if seq, ok := lineSeq(t); !ok || seq > since {
				fn(t)
			}
		}); err != nil {
			return fmt.Errorf("event archive: %w", err)
		}
	}
	return nil
}

// eachLine calls fn with each non-blank line of r, trimmed.
func eachLine(r io.Reader, fn func(t []byte)) error {
	br := bufio.NewReaderSize(r, 1<<16)
	for {
		line, err := br.ReadBytes('\n')
		if t := bytes.TrimSpace(line); len(t) > 0 {
			fn(t)
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// anySeq is a line's seq, decoded when lineSeq cannot read it (0 when
// the line has none).
func anySeq(t []byte) int64 {
	if seq, ok := lineSeq(t); ok {
		return seq
	}
	var e struct {
		Seq int64 `json:"seq"`
	}
	_ = json.Unmarshal(t, &e)
	return e.Seq
}

// maxSeq is the highest seq in r's lines.
func maxSeq(r io.Reader) (int64, error) {
	var last int64
	err := eachLine(r, func(t []byte) { last = max(last, anySeq(t)) })
	return last, err
}

// sessLock is the lock a session's appends, its log's opening and the
// start of its seal take.
func (s *Store) sessLock(id string) *sync.Mutex {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	if s.locks == nil {
		s.locks = map[string]*sync.Mutex{}
	}
	mu := s.locks[id]
	if mu == nil {
		mu = &sync.Mutex{}
		s.locks[id] = mu
	}
	return mu
}

// errLogOpen: the session's log is open for appending in this Store.
var errLogOpen = errors.New("the session's log is open")

// seal moves a session's tail (and a .sealing file left before) into its
// archive. In order, each step safe to be cut short by a crash:
//
//  1. events.jsonl becomes events.jsonl.sealing (unless one is left from
//     before: that is finished first), under the log's exclusive lock
//     (loglock.go): no write is under way in any process, and every
//     write after it goes to a new tail, never to the .sealing file.
//  2. The archive and the new frames are written to a temp file, synced
//     and renamed over the archive. Lines whose seq the archive already
//     holds (a crash after this step the last time) are not added again.
//  3. If the .sealing file grew meanwhile (another process wrote to it),
//     step 2 runs again for what came; then it is removed.
//
// Readers read the archive, a .sealing file and the tail, dropping what
// they read twice by its seq, so they see each event once at any point.
// It returns the raw bytes sealed.
func (s *Store) seal(id string) (int64, error) {
	dir := s.Dir(id)
	sealing := filepath.Join(dir, logSealing)
	mu := s.sessLock(id)
	mu.Lock()
	s.logMu.Lock()
	open := s.open[id] > 0
	s.logMu.Unlock()
	if open {
		mu.Unlock()
		return 0, errLogOpen
	}
	if _, err := os.Stat(sealing); errors.Is(err, os.ErrNotExist) {
		// no write under way, in any process, while the tail moves
		// (loglock.go); one is: the next pass
		lk, err := lockLog(dir, true, true)
		if err != nil {
			mu.Unlock()
			if errors.Is(err, errLogBusy) {
				return 0, errLogOpen
			}
			return 0, err
		}
		err = os.Rename(filepath.Join(dir, logTail), sealing)
		lk.release()
		if err != nil {
			mu.Unlock()
			if errors.Is(err, os.ErrNotExist) {
				return 0, nil
			}
			return 0, err
		}
	}
	mu.Unlock()
	if old, _ := filepath.Glob(filepath.Join(dir, sealTempPrefix+"*")); len(old) > 0 {
		for _, p := range old {
			os.Remove(p)
		}
	}
	var done int64
	for round := 0; ; round++ {
		n, err := s.sealFrom(id, done)
		if err != nil {
			return done, err
		}
		done = n
		fi, err := os.Stat(sealing)
		if err != nil {
			return done, err
		}
		if fi.Size() == done {
			break
		}
		if round >= 3 {
			// still written to: left for the next pass (readers read it)
			return done, fmt.Errorf("%s keeps growing", sealing)
		}
	}
	if err := os.Remove(sealing); err != nil {
		return done, err
	}
	s.seqMu.Lock()
	delete(s.seqs, id)
	s.seqMu.Unlock()
	return done, nil
}

// sealFrom adds the lines of the session's .sealing file from offset
// from to its archive, and returns how far it read.
func (s *Store) sealFrom(id string, from int64) (int64, error) {
	dir := s.Dir(id)
	arcPath := filepath.Join(dir, logArchive)
	sf, err := os.Open(filepath.Join(dir, logSealing))
	if err != nil {
		return from, err
	}
	defer sf.Close()
	if _, err := sf.Seek(from, io.SeekStart); err != nil {
		return from, err
	}
	af, err := openIf(arcPath)
	if err != nil {
		return from, err
	}
	x := &archiveIndex{}
	if af != nil {
		defer af.Close()
		fi, err := af.Stat()
		if err != nil {
			return from, err
		}
		x = walkArchive(af, fi.Size())
	}

	tmp, err := os.CreateTemp(dir, sealTempPrefix+"*")
	if err != nil {
		return from, err
	}
	ok := false
	defer func() {
		if !ok {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if x.end > 0 {
		if _, err := io.Copy(tmp, io.NewSectionReader(af, 0, x.end)); err != nil {
			return from, err
		}
	}
	// A 1 MB window and the encoder's low-memory mode: 5 MB for a seal,
	// not 20, for archives about 5 % larger (11.1 % of the log, not
	// 10.6 %, on a real Claude log). A Hub sealing a hundred logs at once
	// went to 110 MB with the default (docs/CODE.md, "Memory").
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderConcurrency(1),
		zstd.WithLowerEncoderMem(true), zstd.WithWindowSize(1<<20))
	if err != nil {
		return from, err
	}
	defer enc.Close()

	frames := 0
	var buf, out []byte
	var h frameHead
	flush := func() error {
		if len(buf) == 0 {
			return nil
		}
		out = enc.EncodeAll(buf, out[:0])
		h.Raw, h.Len = int64(len(buf)), int64(len(out))
		hb, _ := json.Marshal(h)
		var hdr [8]byte
		binary.LittleEndian.PutUint32(hdr[:4], frameMagic)
		binary.LittleEndian.PutUint32(hdr[4:], uint32(len(hb)))
		for _, b := range [][]byte{hdr[:], hb, out} {
			if _, err := tmp.Write(b); err != nil {
				return err
			}
		}
		frames++
		buf, h = buf[:0], frameHead{}
		return nil
	}
	pos := from
	br := bufio.NewReaderSize(sf, 1<<16)
	var lb []byte // the line read, reused (readLine)
	for {
		line, rerr := readLine(br, lb[:0])
		lb = line
		pos += int64(len(line))
		if t := bytes.TrimSpace(line); len(t) > 0 {
			seq, has := lineSeq(t)
			if !has {
				seq = anySeq(t)
			}
			if !(has && seq <= x.last) { // else the archive holds it already
				if h.Lines == 0 {
					h.First = seq
				}
				h.Last = max(h.Last, seq)
				h.Lines++
				buf = append(append(buf, t...), '\n')
				if len(buf) >= sealFrameRaw {
					if err := flush(); err != nil {
						return from, err
					}
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return from, rerr
		}
	}
	if err := flush(); err != nil {
		return from, err
	}
	if frames == 0 && (af == nil || x.end == mustSize(af)) {
		return pos, nil // nothing new, and the archive (if any) is whole
	}
	if err := tmp.Sync(); err != nil {
		return from, err
	}
	if err := tmp.Close(); err != nil {
		return from, err
	}
	if err := os.Rename(tmp.Name(), arcPath); err != nil {
		return from, err
	}
	ok = true
	syncDir(dir)
	return pos, nil
}

func mustSize(f *os.File) int64 {
	fi, err := f.Stat()
	if err != nil {
		return -1
	}
	return fi.Size()
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		d.Close()
	}
}

// SealOptions say which session logs a seal pass takes.
type SealOptions struct {
	// Idle: the tail was last written this long ago at least (default an
	// hour). Floor: it is this big at least (default 64 KB). Budget: the
	// pass seals this much raw text at most (default 256 MB; the session
	// that crosses it is still sealed whole).
	Idle   time.Duration
	Floor  int64
	Budget int64
}

// SealResult is what a seal pass did.
type SealResult struct {
	Sessions int   // logs sealed
	Raw      int64 // bytes of text moved into archives
	Saved    int64 // bytes the session folders shrank by
}

// SealIdle seals the logs of sessions that are not running, whose log is
// not open in this Store and whose tail has been quiet for o.Idle, oldest
// first; a seal a crash cut short is finished whatever its size. skip
// leaves out more sessions (the Manager's live ones).
func (s *Store) SealIdle(now time.Time, o SealOptions, skip func(id string) bool) (SealResult, error) {
	if o.Idle == 0 {
		o.Idle = time.Hour
	}
	if o.Floor == 0 {
		o.Floor = 64 << 10
	}
	if o.Budget == 0 {
		o.Budget = 256 << 20
	}
	s.sealPass.Lock()
	defer s.sealPass.Unlock()
	list, err := s.Index()
	if err != nil {
		return SealResult{}, err
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].Updated.Before(list[j].Updated) })
	var res SealResult
	var firstErr error
	for _, m := range list {
		if res.Raw >= o.Budget {
			break
		}
		if !validID(m.ID) || (skip != nil && skip(m.ID)) {
			continue
		}
		switch m.Status {
		case StatusRunning, StatusStarting, StatusWaiting:
			continue
		}
		dir := s.Dir(m.ID)
		_, serr := os.Stat(filepath.Join(dir, logSealing))
		left := serr == nil
		if !left {
			fi, err := os.Stat(filepath.Join(dir, logTail))
			if err != nil || fi.Size() < o.Floor || now.Sub(fi.ModTime()) < o.Idle {
				continue
			}
		}
		before := logBytes(dir)
		n, err := s.seal(m.ID)
		if err != nil {
			if !errors.Is(err, errLogOpen) && firstErr == nil {
				firstErr = fmt.Errorf("seal %s: %w", m.ID, err)
			}
			continue
		}
		res.Sessions++
		res.Raw += n
		res.Saved += before - logBytes(dir)
	}
	return res, firstErr
}

// logBytes is the size of a session's log files.
func logBytes(dir string) int64 {
	var n int64
	for _, f := range []string{logArchive, logSealing, logTail} {
		if fi, err := os.Stat(filepath.Join(dir, f)); err == nil {
			n += fi.Size()
		}
	}
	return n
}

// ReadLogText calls fn with the text of the session log in dir, file by
// file (the archive decompressed, then a .sealing file, then the tail),
// for reading it whole without decoding its events (the attachments'
// cleanup looks for hashes in it). A line may come twice after a crash.
func ReadLogText(dir string, fn func(r io.Reader) error) error {
	af, err := openIf(filepath.Join(dir, logArchive))
	if err != nil {
		return err
	}
	if af != nil {
		defer af.Close()
		fi, err := af.Stat()
		if err != nil {
			return err
		}
		x := walkArchive(af, fi.Size())
		if x.end > 0 {
			dec, err := zstd.NewReader(io.NewSectionReader(af, 0, x.end), zstd.WithDecoderConcurrency(1), zstd.WithDecoderLowmem(true))
			if err != nil {
				return err
			}
			err = fn(dec)
			dec.Close()
			if err != nil {
				return err
			}
		}
	}
	for _, name := range []string{logSealing, logTail} {
		f, err := openIf(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if f == nil {
			continue
		}
		err = fn(f)
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// SealLogs seals the logs of the sessions that are not live and have been
// quiet for an hour (Store.SealIdle); the Hub's housekeeping runs it.
func (m *Manager) SealLogs(now time.Time) (SealResult, error) {
	return m.store.SealIdle(now, SealOptions{}, func(id string) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.live[id] != nil
	})
}
