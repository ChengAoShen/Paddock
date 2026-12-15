package providers

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// Tidying the sign-in homes Paddock made for more accounts
// (<paddock home>/accounts/<kind>/<id>), at the Hub's start and daily
// (checkout's housekeeping):
//
//   - every home is shared (ShareHistory), homes made before sharing
//     existed (0.0.21 and older) included: their own copies of the
//     history folders are merged into the default home's once (merge.go),
//     and folders set aside by an earlier share are merged the same way;
//   - a Claude Code home's plugins folder that holds only the plugin
//     marketplaces Claude Code downloaded by itself (no plugin installed)
//     is dropped for a link to the user's own, as a home that never had
//     one gets: it was the same 21 MB in every home;
//   - a Claude Code home's prompt history (history.jsonl) is kept short:
//     Paddock's Claude bridge types whole conversations into Claude Code,
//     and Claude Code keeps each in its prompt history (hundreds of KB a
//     line, ~300 MB a home in a week). Past historyCompactAt the older
//     lines move into history.jsonl.old.zst (zstd frames, appended; read
//     it with `zstd -dc`), checked before the file is cut, and the newest
//     historyKeep stay for Claude Code's prompt recall. No line is lost.
//
// A home a Claude Code process is running in (its sessions/<pid>.json
// names a live process) is left for the next time.

const (
	historyCompactAt = 8 << 20
	historyKeep      = 2 << 20
	// HistoryArchive is the compressed older part of a home's
	// history.jsonl.
	HistoryArchive = historyFile + ".old.zst"
)

// TidyResult is what TidyHomes did.
type TidyResult struct {
	Homes     int   `json:"homes"`               // homes looked at
	Busy      int   `json:"busy,omitempty"`      // left: a program runs in them
	Freed     int64 `json:"freed,omitempty"`     // bytes no longer kept twice or compressed away
	Compacted int   `json:"compacted,omitempty"` // prompt histories compacted
}

// TidyHomes tidies the homes under paddockHome (see above).
func TidyHomes(paddockHome string) (TidyResult, error) {
	var out TidyResult
	var errs []error
	for _, kind := range []string{"claude", "codex"} {
		own := DefaultHome(kind)
		for _, home := range ManagedHomes(paddockHome, kind) {
			out.Homes++
			if homeBusy(home) {
				out.Busy++
				continue
			}
			before := dirBytes(home)
			if kind == "claude" {
				if err := dropPluginDownloads(home, own); err != nil {
					errs = append(errs, err)
				}
			}
			if err := ShareHistory(kind, home, own); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", home, err))
			}
			if kind == "claude" {
				done, err := compactHistory(filepath.Join(home, historyFile))
				if err != nil {
					errs = append(errs, err)
				}
				if done {
					out.Compacted++
				}
			}
			if d := before - dirBytes(home); d > 0 {
				out.Freed += d
			}
		}
	}
	return out, errors.Join(errs...)
}

// HomesBytes is the disk the homes under paddockHome take (not what
// their links lead to).
func HomesBytes(paddockHome string) int64 {
	return dirBytes(filepath.Join(paddockHome, "accounts"))
}

// dirBytes sums the regular files under dir, not following links.
func dirBytes(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// homeBusy: a Claude Code process runs in home now (Claude Code keeps
// sessions/<pid>.json for each). Codex keeps no such registry: its homes
// are never busy here.
func homeBusy(home string) bool {
	ents, err := os.ReadDir(filepath.Join(home, "sessions"))
	if err != nil {
		return false
	}
	for _, e := range ents {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil || pid <= 0 {
			continue
		}
		if processAlive(pid) {
			return true
		}
	}
	return false
}

// dropPluginDownloads removes a Claude Code home's plugins folder when it
// holds no installed plugin (no installed_plugins.json, no cache of
// one): only the marketplaces Claude Code downloads by itself, which it
// downloads again when needed. ShareHistory then links the folder to the
// user's own, as for a home that never had one. Only when the user has
// a plugins folder of their own.
func dropPluginDownloads(home, own string) error {
	p := filepath.Join(home, "plugins")
	st, err := os.Lstat(p)
	if err != nil || !st.IsDir() || st.Mode()&fs.ModeSymlink != 0 || isJunction(p) {
		return nil
	}
	if fi, err := os.Stat(filepath.Join(own, "plugins")); err != nil || !fi.IsDir() {
		return nil
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		return err
	}
	for _, e := range ents {
		switch e.Name() {
		case "marketplaces", "known_marketplaces.json", "store", ".DS_Store":
		default:
			return nil // something more: an installed plugin, its data
		}
	}
	return os.RemoveAll(p)
}

// compactHistory moves the older lines of a prompt history over
// historyCompactAt into its archive (see above). It reports whether it
// did. Lines appended while it works are kept.
func compactHistory(path string) (bool, error) {
	st0, err := os.Lstat(path)
	if err != nil || !st0.Mode().IsRegular() || st0.Size() < historyCompactAt {
		return false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	cut, err := keepFrom(f, st0.Size(), historyKeep)
	if err != nil || cut <= 0 {
		return false, err
	}
	archive := filepath.Join(filepath.Dir(path), HistoryArchive)
	tmpA, err := appendFrame(archive, io.NewSectionReader(f, 0, cut))
	if err != nil {
		return false, err
	}
	defer os.Remove(tmpA)
	tmpL, err := copyTail(path, f, cut, st0.Size())
	if err != nil {
		return false, err
	}
	defer os.Remove(tmpL)
	// written to meanwhile: the next time
	if st, err := os.Lstat(path); err != nil || st.Size() != st0.Size() || !st.ModTime().Equal(st0.ModTime()) {
		return false, nil
	}
	if err := os.Rename(tmpA, archive); err != nil {
		return false, err
	}
	if err := os.Rename(tmpL, path); err != nil {
		// the archive holds the older lines, the history still all of
		// them: kept twice, none lost
		return false, err
	}
	// a line appended to the old file at the very moment: carried over
	if st, err := f.Stat(); err == nil && st.Size() > st0.Size() {
		out, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return true, err
		}
		_, err = io.Copy(out, io.NewSectionReader(f, st0.Size(), st.Size()-st0.Size()))
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		return true, err
	}
	return true, nil
}

// keepFrom is where the last keep bytes of f (size long) begin, moved on
// to the start of a line: 0 when there is nothing before it.
func keepFrom(f *os.File, size, keep int64) (int64, error) {
	if size <= keep {
		return 0, nil
	}
	r := bufio.NewReaderSize(io.NewSectionReader(f, size-keep, keep), 1<<16)
	n := size - keep
	for {
		b, err := r.ReadBytes('\n')
		n += int64(len(b))
		if err == nil {
			return n, nil
		}
		if err == io.EOF {
			return 0, nil // no line ends in the last keep bytes: keep it all
		}
		return 0, err
	}
}

// appendFrame writes, next to archive, a copy of archive with src added
// as one more zstd frame, synced and checked (the frame decodes to what
// src held), and returns its path for the caller to rename over archive.
func appendFrame(archive string, src io.ReadSeeker) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(archive), ".history-*.zst")
	if err != nil {
		return "", err
	}
	fail := func(err error) (string, error) {
		tmp.Close()
		os.Remove(tmp.Name())
		return "", err
	}
	var start int64
	if old, err := os.Open(archive); err == nil {
		start, err = io.Copy(tmp, old)
		old.Close()
		if err != nil {
			return fail(err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fail(err)
	}
	enc, err := zstd.NewWriter(tmp, zstd.WithEncoderLevel(zstd.SpeedBetterCompression))
	if err != nil {
		return fail(err)
	}
	want := sha256.New()
	if _, err := io.Copy(enc, io.TeeReader(src, want)); err != nil {
		enc.Close()
		return fail(err)
	}
	if err := enc.Close(); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	// checked: the new frame gives back exactly what went in
	if _, err := tmp.Seek(start, io.SeekStart); err != nil {
		return fail(err)
	}
	dec, err := zstd.NewReader(tmp, zstd.WithDecoderConcurrency(1))
	if err != nil {
		return fail(err)
	}
	got := sha256.New()
	_, err = io.Copy(got, dec)
	dec.Close()
	if err != nil {
		return fail(err)
	}
	if !bytes.Equal(got.Sum(nil), want.Sum(nil)) {
		return fail(fmt.Errorf("%s: the compressed history does not read back the same", archive))
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// copyTail writes bytes [from, to) of f to a new file next to path and
// returns its name.
func copyTail(path string, f *os.File, from, to int64) (string, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".history-*.jsonl")
	if err != nil {
		return "", err
	}
	_, err = io.Copy(tmp, io.NewSectionReader(f, from, to-from))
	if err == nil {
		err = tmp.Chmod(0o600)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// ReadHistoryArchive calls fn with each line kept in a home's history
// archive, oldest first.
func ReadHistoryArchive(home string, fn func(line []byte)) error {
	f, err := os.Open(filepath.Join(home, HistoryArchive))
	if err != nil {
		return err
	}
	defer f.Close()
	dec, err := zstd.NewReader(f, zstd.WithDecoderConcurrency(1))
	if err != nil {
		return err
	}
	defer dec.Close()
	r := bufio.NewReaderSize(dec, 1<<16)
	for {
		l, err := r.ReadBytes('\n')
		if t := bytes.TrimRight(l, "\r\n"); len(t) > 0 {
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
