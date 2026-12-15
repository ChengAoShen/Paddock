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
	"runtime"
	"syscall"
)

// Merging an account home's own copy of a shared folder or file into the
// default home's, once, when the home is shared (ShareHistory). Nothing
// is lost: an entry the default home lacks is moved there; one it holds
// the same is dropped from the account home; one that differs stays in the
// account home, which is then set aside (<name>.before-share) with only
// those left in it. A transcript the account home holds a longer copy of
// (the same lines and more) replaces the shorter one.

// mergeDir moves what src holds into dst (made when missing), entry by
// entry, recursively. It returns how many bytes it freed (entries dropped
// as duplicates) and the first error; what it could not move stays in src.
func mergeDir(src, dst string) (freed int64, err error) {
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return 0, err
	}
	ents, err := os.ReadDir(src)
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, e := range ents {
		s, d := filepath.Join(src, e.Name()), filepath.Join(dst, e.Name())
		ss, err := os.Lstat(s)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		ds, err := os.Lstat(d)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if err := move(s, d, ss); err != nil {
				errs = append(errs, err)
			}
		case err != nil:
			errs = append(errs, err)
		case ss.IsDir() && ds.IsDir() && ss.Mode()&fs.ModeSymlink == 0:
			n, err := mergeDir(s, d)
			freed += n
			if err != nil {
				errs = append(errs, err)
			}
			if empty(s) {
				_ = os.Remove(s)
			}
		case ss.Mode().IsRegular() && ds.Mode().IsRegular():
			n, err := mergeFile(s, d, ss, ds)
			freed += n
			if err != nil {
				errs = append(errs, err)
			}
		}
		// anything else (a link, a file where a folder is) stays in src
	}
	return freed, errors.Join(errs...)
}

// mergeFile settles a file both homes hold: the same content, src goes;
// src the longer one with dst's content at its start (a transcript that
// went on in the account home), src replaces dst; dst the longer one
// with src's at its start, src goes. Otherwise src stays.
func mergeFile(src, dst string, ss, ds os.FileInfo) (int64, error) {
	switch {
	case ss.Size() == ds.Size():
		same, err := sameContent(src, dst)
		if err != nil || !same {
			return 0, err
		}
		return ss.Size(), os.Remove(src)
	case ss.Size() < ds.Size():
		pre, err := isPrefix(src, dst, ss.Size())
		if err != nil || !pre {
			return 0, err
		}
		return ss.Size(), os.Remove(src)
	default:
		pre, err := isPrefix(dst, src, ds.Size())
		if err != nil || !pre {
			return 0, err
		}
		// the longer copy takes the shorter's place: renamed over it
		// (same folder tree, same volume) or copied and checked first
		if err := move(src, dst, ss); err != nil {
			return 0, err
		}
		return ds.Size(), nil
	}
}

// move renames src to dst; across volumes (or wherever a rename fails as
// it does there) it copies src, checks the copy, then removes src. A
// folder is copied whole the same way.
func move(src, dst string, st os.FileInfo) error {
	err := rename(src, dst)
	if err == nil || !crossDevice(err) {
		return err
	}
	if st.IsDir() {
		if err := copyTree(src, dst); err != nil {
			return err
		}
		return os.RemoveAll(src)
	}
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%s: not a file or folder", src)
	}
	if err := copyFile(src, dst, st); err != nil {
		return err
	}
	return os.Remove(src)
}

// rename is os.Rename (tests: a rename across volumes).
var rename = os.Rename

func crossDevice(err error) bool {
	var le *os.LinkError
	if errors.As(err, &le) {
		err = le.Err
	}
	if runtime.GOOS == "windows" {
		return errors.Is(err, syscall.Errno(17)) // ERROR_NOT_SAME_DEVICE
	}
	return errors.Is(err, syscall.EXDEV)
}

// copyTree copies the folder src to dst (which must not exist), files
// checked as they are copied; links are copied as links.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		to := filepath.Join(dst, rel)
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		switch {
		case st.IsDir():
			return os.MkdirAll(to, st.Mode().Perm()|0o700)
		case st.Mode()&fs.ModeSymlink != 0:
			t, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(t, to)
		case st.Mode().IsRegular():
			return copyFile(p, to, st)
		}
		return nil
	})
}

// copyFile copies src to a new file dst, synced, with src's mode and
// time, and checks that dst holds what src does before it returns.
func copyFile(src, dst string, st os.FileInfo) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".merging"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, st.Mode().Perm())
	if err != nil {
		return err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), in)
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		var got [sha256.Size]byte
		got, err = fileSum(tmp)
		if err == nil && !bytes.Equal(got[:], h.Sum(nil)) {
			err = fmt.Errorf("%s: the copy differs from the original", src)
		}
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		os.Remove(tmp)
		return err
	}
	_ = os.Chtimes(dst, st.ModTime(), st.ModTime())
	return nil
}

func fileSum(path string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	f, err := os.Open(path)
	if err != nil {
		return sum, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return sum, err
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

func sameContent(a, b string) (bool, error) {
	x, err := fileSum(a)
	if err != nil {
		return false, err
	}
	y, err := fileSum(b)
	return err == nil && x == y, err
}

// isPrefix reports whether the first n bytes of long are short's n bytes.
func isPrefix(short, long string, n int64) (bool, error) {
	a, err := os.Open(short)
	if err != nil {
		return false, err
	}
	defer a.Close()
	b, err := os.Open(long)
	if err != nil {
		return false, err
	}
	defer b.Close()
	ha, hb := sha256.New(), sha256.New()
	if _, err := io.CopyN(ha, a, n); err != nil {
		return false, err
	}
	if _, err := io.CopyN(hb, b, n); err != nil {
		return false, err
	}
	return bytes.Equal(ha.Sum(nil), hb.Sum(nil)), nil
}

// mergeLines appends to dst the lines of src that dst does not hold yet
// (in src's order), syncs dst, checks that dst now holds every line of
// src, and only then removes src. A prompt history merged this way
// loses no line, and lines both held are kept once.
func mergeLines(src, dst string) error {
	have := map[[sha256.Size]byte]bool{}
	if err := eachLine(dst, func(l []byte) { have[sha256.Sum256(l)] = true }); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	// dst may not end with a newline (a write cut short): start a line
	if st, err := out.Stat(); err == nil && st.Size() > 0 {
		if last, err := lastByte(dst); err == nil && last != '\n' {
			if _, err := out.Write([]byte{'\n'}); err != nil {
				out.Close()
				return err
			}
		}
	}
	w := bufio.NewWriterSize(out, 1<<16)
	var werr error
	err = eachLine(src, func(l []byte) {
		k := sha256.Sum256(l)
		if have[k] || werr != nil {
			return
		}
		have[k] = true
		if _, werr = w.Write(l); werr == nil {
			werr = w.WriteByte('\n')
		}
	})
	if werr == nil {
		werr = w.Flush()
	}
	if werr == nil {
		werr = out.Sync()
	}
	if cerr := out.Close(); werr == nil {
		werr = cerr
	}
	if err != nil {
		return err
	}
	if werr != nil {
		return werr
	}
	// checked: every line of src is in dst now
	now := map[[sha256.Size]byte]bool{}
	if err := eachLine(dst, func(l []byte) { now[sha256.Sum256(l)] = true }); err != nil {
		return err
	}
	missing := 0
	if err := eachLine(src, func(l []byte) {
		if !now[sha256.Sum256(l)] {
			missing++
		}
	}); err != nil {
		return err
	}
	if missing > 0 {
		return fmt.Errorf("%s: %d lines did not reach %s; the original is kept", src, missing, dst)
	}
	return os.Remove(src)
}

// eachLine calls fn with each non-empty line of path (without its
// newline), lines of any length.
func eachLine(path string, fn func([]byte)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 1<<16)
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

func lastByte(path string) (byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return '\n', err
	}
	var b [1]byte
	_, err = f.ReadAt(b[:], st.Size()-1)
	return b[0], err
}
