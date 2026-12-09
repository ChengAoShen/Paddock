package library

// Fetching a catalog skill's files without git and without GitHub's API:
// the repository's tarball at the pinned commit from codeload.github.com
// (one per repository), of which only the wanted skill folders are
// unpacked, and a SKILL.md for the preview from raw.githubusercontent.com.
// Neither counts against an API quota. Every entry must stay inside its
// folder; a link or a special file in a wanted folder refuses it; sizes
// and counts are held to limits as the bytes come, whatever the headers
// claim.

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"paddock/internal/netproxy"
)

// Where skills are fetched from; PADDOCK_CODELOAD_URL and PADDOCK_RAW_URL
// stand in for them (tests, a mirror).
var (
	codeloadBase = envOr("PADDOCK_CODELOAD_URL", "https://codeload.github.com")
	rawBase      = envOr("PADDOCK_RAW_URL", "https://raw.githubusercontent.com")
)

func envOr(k, def string) string {
	if v := strings.TrimRight(strings.TrimSpace(os.Getenv(k)), "/"); v != "" {
		return v
	}
	return def
}

// Limits on a tarball (variables for tests).
var (
	maxTarballBytes int64 = 64 << 20  // downloaded, compressed
	maxTarballRead  int64 = 512 << 20 // read through, unpacked, wanted or not
	maxSkillMDBytes int64 = 256 << 10 // a SKILL.md for the preview
	tarballTimeout        = 3 * time.Minute
	fetchHTTP             = netproxy.Client(0)
)

var (
	repoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	shaRe  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// CatalogError is a catalog fetch or install that failed for a reason the
// app says in words. Code is one of offline, repo-gone, commit-gone,
// too-large, unsafe (fetching); name-mismatch, no-program, conflict,
// edited, missing, manual, unknown (installing).
type CatalogError struct {
	Code string
	Msg  string
}

func (e *CatalogError) Error() string { return e.Msg }

func catErr(code, f string, a ...any) error {
	return &CatalogError{Code: code, Msg: fmt.Sprintf(f, a...)}
}

// fetchTarball unpacks the folders paths ("" the whole repository) of
// repo at sha into a new temp folder, one folder per path under it as
// it is in the repository. cleanup removes it.
func fetchTarball(ctx context.Context, repo, sha string, paths []string) (root string, cleanup func(), err error) {
	if !repoRe.MatchString(repo) || strings.Contains(repo, "..") {
		return "", noop, fmt.Errorf("%q isn't a repository", repo)
	}
	if !shaRe.MatchString(sha) {
		return "", noop, fmt.Errorf("%q isn't a pinned commit", sha)
	}
	want := map[string]bool{}
	for _, p := range paths {
		p = repoPath(p)
		if p != "" && !fs.ValidPath(p) {
			return "", noop, fmt.Errorf("%q isn't a folder in the repository", p)
		}
		want[p] = true
	}
	ctx, cancel := context.WithTimeout(ctx, tarballTimeout)
	defer cancel()
	u := codeloadBase + "/" + repo + "/tar.gz/" + sha
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", noop, err
	}
	resp, err := fetchHTTP.Do(req)
	if err != nil {
		return "", noop, catErr("offline", "could not reach %s: %v", hostOf(u), shortErr(err))
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		// codeload says 404 both for a repository gone (or private) and for
		// a commit it does not have; the repository's page tells them apart
		// (no API)
		if repoGone(ctx, repo) {
			return "", noop, catErr("repo-gone", "the repository %s is gone or private", repo)
		}
		return "", noop, catErr("commit-gone", "the repository %s no longer has the pinned commit %s", repo, sha[:7])
	case resp.StatusCode != http.StatusOK:
		return "", noop, fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	if resp.ContentLength > maxTarballBytes {
		return "", noop, catErr("too-large", "%s is larger than %d MiB", repo, maxTarballBytes>>20)
	}
	tmp, err := os.MkdirTemp("", "paddock-catalog-*")
	if err != nil {
		return "", noop, err
	}
	cleanup = func() { os.RemoveAll(tmp) }
	body := &capReader{r: resp.Body, left: maxTarballBytes}
	if err := untarWanted(body, tmp, want); err != nil {
		cleanup()
		if body.over {
			return "", noop, catErr("too-large", "%s is larger than %d MiB", repo, maxTarballBytes>>20)
		}
		var ne interface{ Timeout() bool }
		if errors.As(err, &ne) && ne.Timeout() || errors.Is(err, context.DeadlineExceeded) {
			return "", noop, catErr("offline", "downloading %s took too long", repo)
		}
		return "", noop, err
	}
	for p := range want {
		if fi, err := os.Stat(filepath.Join(tmp, filepath.FromSlash(p))); err != nil || !fi.IsDir() {
			cleanup()
			return "", noop, catErr("commit-gone", "%s has no folder %q at %s", repo, p, sha[:7])
		}
	}
	return tmp, cleanup, nil
}

// repoPath is a folder of the repository as fetchTarball unpacks it
// under its root: slashes, no leading one, nothing above the top ("" the
// whole repository). The installer finds the folder there by the same.
func repoPath(p string) string { return strings.Trim(path.Clean("/"+p), "/") }

// repoGone asks the repository's page (not the API) whether it is there.
func repoGone(ctx context.Context, repo string) bool {
	base := "https://github.com"
	if codeloadBase != "https://codeload.github.com" {
		base = codeloadBase // a stand-in answers for both
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, base+"/"+repo, nil)
	if err != nil {
		return false
	}
	resp, err := fetchHTTP.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusNotFound
}

func hostOf(u string) string {
	s := strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	h, _, _ := strings.Cut(s, "/")
	return h
}

// capReader reads at most left bytes and says when there were more.
type capReader struct {
	r    io.Reader
	left int64
	over bool
}

func (c *capReader) Read(p []byte) (int, error) {
	if c.left <= 0 {
		c.over = true
		return 0, errors.New("too large")
	}
	if int64(len(p)) > c.left {
		p = p[:c.left]
	}
	n, err := c.r.Read(p)
	c.left -= int64(n)
	return n, err
}

// untarWanted unpacks from a gzipped tarball the entries under the
// wanted folders ("" all), its first folder (repo-sha/) taken off.
func untarWanted(r io.Reader, dst string, want map[string]bool) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("not a tarball: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(&capReader{r: gz, left: maxTarballRead})
	inWanted := func(rel string) bool {
		if want[""] {
			return true
		}
		for p := range want {
			if rel == p || strings.HasPrefix(rel, p+"/") {
				return true
			}
		}
		return false
	}
	var files int
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if h.Typeflag == tar.TypeXGlobalHeader {
			continue // pax comment (the commit id)
		}
		name := strings.ReplaceAll(h.Name, "\\", "/")
		if strings.HasPrefix(name, "/") || strings.Contains(name, ":") || !fs.ValidPath(strings.TrimSuffix(name, "/")) {
			return catErr("unsafe", "the tarball's entry %q points outside its folder: refused", h.Name)
		}
		_, rel, _ := strings.Cut(strings.TrimSuffix(name, "/"), "/")
		if rel == "" {
			continue // the top folder
		}
		if !fs.ValidPath(rel) {
			return catErr("unsafe", "the tarball's entry %q points outside its folder: refused", h.Name)
		}
		if !inWanted(rel) {
			continue
		}
		if windowsNames && !windowsName(rel) {
			return catErr("unsafe", "the skill has a file whose name Windows cannot hold (%s): refused", rel)
		}
		target := filepath.Join(dst, filepath.FromSlash(rel))
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		case tar.TypeReg:
		case tar.TypeSymlink, tar.TypeLink:
			return catErr("unsafe", "the skill has a link in it (%s): refused", rel)
		default:
			return catErr("unsafe", "the skill has a special file in it (%s): refused", rel)
		}
		if files++; files > maxSkillFiles {
			return catErr("too-large", "the skill has more than %d files", maxSkillFiles)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if h.Mode&0o111 != 0 {
			perm = 0o755
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_EXCL, perm)
		if err != nil {
			return err
		}
		n, err := io.Copy(out, io.LimitReader(tr, maxFileBytes+1))
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if n > maxFileBytes {
			return catErr("too-large", "the skill's %s is larger than %d MiB", rel, maxFileBytes>>20)
		}
		if total += n; total > maxSkillBytes {
			return catErr("too-large", "the skill is larger than %d MiB", maxSkillBytes>>20)
		}
	}
}

// windowsNames: entries are held to the names Windows can hold (on
// Windows; a var for tests). Elsewhere a name such as aux.md is a file
// like any other.
var windowsNames = runtime.GOOS == "windows"

// windowsName reports whether every part of rel (slashes) is a name
// Windows keeps as it is: not a device (CON, NUL, COM1, LPT1… with any
// extension, which open the device instead), no <>:"|?* or control
// characters, no trailing dot or space (dropped, so two names become
// one).
func windowsName(rel string) bool {
	for _, part := range strings.Split(rel, "/") {
		if part == "" || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") ||
			strings.ContainsAny(part, `<>:"|?*\`) {
			return false
		}
		for _, r := range part {
			if r < 0x20 {
				return false
			}
		}
		base, _, _ := strings.Cut(part, ".")
		switch b := strings.ToUpper(strings.TrimRight(base, " ")); {
		case b == "CON" || b == "PRN" || b == "AUX" || b == "NUL" || b == "CONIN$" || b == "CONOUT$":
			return false
		case len(b) == 4 && (strings.HasPrefix(b, "COM") || strings.HasPrefix(b, "LPT")) &&
			(b[3] >= '0' && b[3] <= '9'):
			return false
		}
	}
	return true
}

// ---- SKILL.md for the preview ----

var (
	previewMu    sync.Mutex
	previewCache = map[string]string{} // repo@sha/path → text
)

// SkillMD is a catalog skill's SKILL.md at its pinned commit, for the
// detail to show as plain text: fetched once, kept in memory.
func SkillMD(ctx context.Context, repo, sha, dir string) (string, error) {
	if !repoRe.MatchString(repo) || !shaRe.MatchString(sha) {
		return "", fmt.Errorf("no such skill")
	}
	dir = strings.Trim(path.Clean("/"+dir), "/")
	if dir != "" && !fs.ValidPath(dir) {
		return "", fmt.Errorf("no such skill")
	}
	p := "SKILL.md"
	if dir != "" {
		p = dir + "/SKILL.md"
	}
	key := repo + "@" + sha + "/" + p
	previewMu.Lock()
	text, ok := previewCache[key]
	previewMu.Unlock()
	if ok {
		return text, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	u := rawBase + "/" + repo + "/" + sha + "/" + p
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	resp, err := fetchHTTP.Do(req)
	if err != nil {
		return "", catErr("offline", "could not reach %s: %v", hostOf(u), shortErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return "", catErr("commit-gone", "%s has no %s at %s", repo, p, sha[:7])
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxSkillMDBytes+1))
	if err != nil {
		return "", err
	}
	text = string(b)
	if int64(len(b)) > maxSkillMDBytes {
		text = string(b[:maxSkillMDBytes]) + "\n…"
	}
	previewMu.Lock()
	if len(previewCache) > 200 {
		clear(previewCache)
	}
	previewCache[key] = text
	previewMu.Unlock()
	return text, nil
}
