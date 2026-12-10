package library

// Skill import: skills from a folder, a zip (on disk, uploaded or at a
// URL), a git repository (shallow, optionally a ref and a folder in it)
// and the agents' own skills folders. Each skill's SKILL.md front matter
// is checked, its files are scanned for what will run (scan.go), and the
// folder is copied into library/skills/<name> with its provenance.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/netproxy"
	"paddock/internal/proc"
)

// SkillSource says where skills are imported from: one of Path, URL, Zip
// or Agents.
type SkillSource struct {
	Path string `json:"path,omitempty"` // a folder or a .zip on this machine
	// URL is a git repository (https, ssh, git@host:…, file://; GitHub,
	// GitLab and Gitea tree links name a ref and folder) or an http(s)
	// link to a .zip.
	URL     string   `json:"url,omitempty"`
	Ref     string   `json:"ref,omitempty"`     // git branch, tag or commit
	Subpath string   `json:"subpath,omitempty"` // a folder inside the source
	Zip     []byte   `json:"zip,omitempty"`     // an uploaded zip
	Agents  []string `json:"agents,omitempty"`  // agents' skills folders ("all": every one)
}

// Limits on what an import reads (variables for tests).
var (
	maxSkillBytes int64 = 64 << 20 // a whole source, unpacked
	maxSkillFiles       = 5000
	maxFileBytes  int64 = 16 << 20
	maxZipBytes   int64 = 64 << 20 // a zip downloaded or uploaded
)

// gitTimeout bounds one git command.
var gitTimeout = 3 * time.Minute

// candidate is a skill folder found in a source.
type candidate struct {
	dir  string
	prov Provenance
}

// ImportSkills plans an import from src and, unless o.DryRun, copies the
// skills into the library.
func ImportSkills(ctx context.Context, e agentcfg.Env, src SkillSource, o Options) (*Plan, error) {
	cands, cleanup, notes, err := fetchSkills(ctx, e, src)
	defer cleanup()
	if err != nil {
		return nil, err
	}
	mu.Lock()
	defer mu.Unlock()
	p := &Plan{DryRun: o.DryRun, Problems: notes}
	if err := planSkills(e, cands, o, p, nil); err != nil {
		return nil, err
	}
	if o.DryRun {
		return p, nil
	}
	return p, applySkills(e, p)
}

func noop() {}

// fetchSkills brings src's files here (a temp folder for zips and git,
// removed by cleanup) and finds the skills in them.
func fetchSkills(ctx context.Context, e agentcfg.Env, src SkillSource) ([]candidate, func(), []string, error) {
	now := time.Now().UTC().Truncate(time.Second)
	n := 0
	for _, set := range []bool{src.Path != "", src.URL != "", len(src.Zip) > 0, len(src.Agents) > 0} {
		if set {
			n++
		}
	}
	if n != 1 {
		return nil, noop, nil, errors.New("import skills from one of: a folder or zip, a URL, an uploaded zip or agents")
	}
	if len(src.Agents) > 0 {
		c, notes, err := fromAgentSkills(e, src.Agents, now)
		return c, noop, notes, err
	}
	if src.Path != "" {
		abs, err := filepath.Abs(src.Path)
		if err != nil {
			return nil, noop, nil, err
		}
		fi, err := os.Stat(abs)
		if err != nil {
			return nil, noop, nil, err
		}
		if fi.IsDir() && isBareRepo(abs) {
			src.URL, src.Path = "file://"+filepath.ToSlash(abs), ""
		} else if fi.IsDir() {
			root, err := under(abs, src.Subpath)
			if err != nil {
				return nil, noop, nil, err
			}
			c, err := discover(root, abs, Provenance{Kind: "folder", When: now})
			for i := range c { // a folder's skill is updated from where it is
				c[i].prov.Source, c[i].prov.Path = c[i].dir, ""
			}
			return c, noop, nil, err
		} else {
			if !strings.EqualFold(filepath.Ext(abs), ".zip") {
				return nil, noop, nil, fmt.Errorf("%s is neither a folder nor a .zip", abs)
			}
			if fi.Size() > maxZipBytes {
				return nil, noop, nil, fmt.Errorf("%s is larger than %d MiB", abs, maxZipBytes>>20)
			}
			return fromZipFile(abs, src.Subpath, Provenance{Kind: "zip", Source: abs, When: now})
		}
	}
	if len(src.Zip) > 0 {
		if int64(len(src.Zip)) > maxZipBytes {
			return nil, noop, nil, fmt.Errorf("the zip is larger than %d MiB", maxZipBytes>>20)
		}
		return fromZipBytes(src.Zip, src.Subpath, Provenance{Kind: "upload", When: now})
	}
	if u, err := url.Parse(src.URL); err == nil && (u.Scheme == "https" || u.Scheme == "http") && strings.HasSuffix(strings.ToLower(u.Path), ".zip") {
		b, err := download(ctx, src.URL)
		if err != nil {
			return nil, noop, nil, err
		}
		return fromZipBytes(b, src.Subpath, Provenance{Kind: "zip-url", Source: src.URL, When: now})
	}
	g, err := parseGitURL(src.URL)
	if err != nil {
		return nil, noop, nil, err
	}
	if src.Ref != "" {
		g.ref = src.Ref
	}
	if src.Subpath != "" {
		g.path = strings.Trim(src.Subpath, "/")
	}
	if err := checkRef(g.ref); err != nil {
		return nil, noop, nil, err
	}
	tmp, commit, err := gitFetch(ctx, g.repo, g.ref)
	if err != nil {
		return nil, noop, nil, err
	}
	cleanup := func() { os.RemoveAll(tmp) }
	root, err := under(tmp, g.path)
	if err != nil {
		return nil, cleanup, nil, err
	}
	c, err := discover(root, tmp, Provenance{Kind: "git", Source: g.repo, Ref: g.ref, Commit: commit, When: now})
	return c, cleanup, nil, err
}

// under is root/sub, refused when sub leaves root.
func under(root, sub string) (string, error) {
	sub = strings.Trim(filepath.ToSlash(sub), "/")
	if sub == "" {
		return root, nil
	}
	if !fs.ValidPath(sub) {
		return "", fmt.Errorf("%q isn't a folder inside the source", sub)
	}
	p := filepath.Join(root, filepath.FromSlash(sub))
	if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("the source has no folder %q", sub)
	}
	return p, nil
}

// discover finds skill folders (with a SKILL.md) under root, a folder
// inside base; each one's Path is its place in base.
func discover(root, base string, prov Provenance) ([]candidate, error) {
	var out []candidate
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			return filepath.SkipDir
		}
		if rel, _ := filepath.Rel(root, p); strings.Count(rel, string(filepath.Separator)) > 4 {
			return filepath.SkipDir
		}
		if fi, err := os.Lstat(filepath.Join(p, "SKILL.md")); err == nil && fi.Mode().IsRegular() {
			c := candidate{dir: p, prov: prov}
			if rel, err := filepath.Rel(base, p); err == nil && rel != "." {
				c.prov.Path = filepath.ToSlash(rel)
			}
			out = append(out, c)
			return filepath.SkipDir // a skill's own folders are its files
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("no skill found: a skill is a folder with a SKILL.md")
	}
	return out, nil
}

// ---- zips ----

func fromZipFile(path, sub string, prov Provenance) ([]candidate, func(), []string, error) {
	zr, err := zip.OpenReader(path)
	if err != nil {
		return nil, noop, nil, err
	}
	defer zr.Close()
	return fromZip(&zr.Reader, sub, prov)
}

func fromZipBytes(b []byte, sub string, prov Provenance) ([]candidate, func(), []string, error) {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, noop, nil, fmt.Errorf("not a zip: %w", err)
	}
	return fromZip(zr, sub, prov)
}

func fromZip(zr *zip.Reader, sub string, prov Provenance) ([]candidate, func(), []string, error) {
	tmp, err := os.MkdirTemp("", "paddock-skill-zip-*")
	if err != nil {
		return nil, noop, nil, err
	}
	cleanup := func() { os.RemoveAll(tmp) }
	notes, err := unzip(zr, tmp)
	if err != nil {
		return nil, cleanup, nil, err
	}
	root, err := under(tmp, sub)
	if err != nil {
		return nil, cleanup, nil, err
	}
	c, err := discover(root, tmp, prov)
	return c, cleanup, notes, err
}

// unzip extracts zr into dst: every name must stay inside dst (no
// absolute paths, no "..", no drive letters), links and special files
// are left out, and the files' real sizes are held to the limits as they
// are written, whatever the headers claim.
func unzip(zr *zip.Reader, dst string) ([]string, error) {
	if len(zr.File) > maxSkillFiles {
		return nil, fmt.Errorf("the zip has %d entries, more than %d", len(zr.File), maxSkillFiles)
	}
	var notes []string
	var total int64
	for _, f := range zr.File {
		name := strings.ReplaceAll(f.Name, "\\", "/")
		clean := strings.TrimSuffix(name, "/")
		if clean == "" {
			continue
		}
		if strings.HasPrefix(name, "/") || strings.Contains(clean, ":") || !fs.ValidPath(clean) {
			return nil, fmt.Errorf("the zip's entry %q points outside its folder: refused", f.Name)
		}
		if strings.HasPrefix(clean, "__MACOSX/") || path.Base(clean) == ".DS_Store" {
			continue
		}
		target := filepath.Join(dst, filepath.FromSlash(clean))
		mode := f.Mode()
		switch {
		case mode.IsDir():
			if err := os.MkdirAll(target, 0o755); err != nil {
				return nil, err
			}
			continue
		case mode&fs.ModeSymlink != 0:
			notes = append(notes, "left out the link "+clean)
			continue
		case !mode.IsRegular():
			notes = append(notes, "left out the special file "+clean)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return nil, err
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		perm := os.FileMode(0o644)
		if mode&0o111 != 0 {
			perm = 0o755
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_EXCL, perm)
		if err != nil {
			rc.Close()
			return nil, err
		}
		n, err := io.Copy(out, io.LimitReader(rc, maxFileBytes+1))
		rc.Close()
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", clean, err)
		}
		if n > maxFileBytes {
			return nil, fmt.Errorf("the zip's %s is larger than %d MiB", clean, maxFileBytes>>20)
		}
		if total += n; total > maxSkillBytes {
			return nil, fmt.Errorf("the zip unpacks to more than %d MiB", maxSkillBytes>>20)
		}
	}
	return notes, nil
}

var downloadClient = netproxy.Client(2 * time.Minute)

func download(ctx context.Context, raw string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, err
	}
	resp, err := downloadClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", raw, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxZipBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxZipBytes {
		return nil, fmt.Errorf("%s is larger than %d MiB", raw, maxZipBytes>>20)
	}
	return b, nil
}

// ---- git ----

type gitAddr struct{ repo, ref, path string }

var (
	remoteHelper = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*::`)
	scpLike      = regexp.MustCompile(`^(?:[\w.-]+@)?[\w.-]+:[^/\\].*$|^[\w.-]+@[\w.-]+:.+$`)
	gitRefRe     = regexp.MustCompile(`^[\w./+@-]+$`)
	hexRef       = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)
	gitSchemes   = map[string]bool{"https": true, "http": true, "ssh": true, "git": true, "git+ssh": true, "file": true}
)

// parseGitURL reads a repository address, with the ref and folder a
// GitHub (/tree/<ref>/<path>, /blob/…), GitLab (/-/tree/…) or Gitea
// (/src/branch/…) link names. The address reaches git as an argument
// after "--", never through a shell; transports that run a command
// (ext::…) and addresses that look like options are refused.
func parseGitURL(s string) (gitAddr, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return gitAddr{}, errors.New("no repository address")
	case strings.HasPrefix(s, "-"):
		return gitAddr{}, errors.New("a repository's address can't start with -")
	case remoteHelper.MatchString(s):
		return gitAddr{}, errors.New("git transports (…::) aren't accepted: give the https or SSH address")
	case strings.ContainsAny(s, " \t\r\n"):
		return gitAddr{}, fmt.Errorf("%q isn't a repository address", s)
	}
	g := gitAddr{repo: s}
	if !strings.Contains(s, "://") {
		if !scpLike.MatchString(s) {
			return gitAddr{}, fmt.Errorf("%q isn't a repository address (https://…, ssh://…, git@host:repo or file://…)", s)
		}
		return g, nil
	}
	u, err := url.Parse(s)
	if err != nil || !gitSchemes[strings.ToLower(u.Scheme)] {
		return gitAddr{}, fmt.Errorf("%q isn't a repository address git is run on here", s)
	}
	if _, set := u.User.Password(); set {
		return gitAddr{}, errors.New("leave the password or token out of the address: git signs in with its credential helper or your SSH key")
	}
	if u.Scheme != "file" && (u.Host == "" || strings.HasPrefix(u.Host, "-")) {
		return gitAddr{}, fmt.Errorf("%s names no host", s)
	}
	p := u.Path
	for _, sep := range []string{"/-/tree/", "/-/blob/", "/tree/", "/blob/", "/src/branch/", "/src/tag/", "/src/commit/"} {
		if i := strings.Index(p, sep); i > 0 {
			rest := strings.Trim(p[i+len(sep):], "/")
			p = p[:i]
			ref, sub, _ := strings.Cut(rest, "/")
			g.ref = ref
			sub = strings.TrimSuffix(strings.TrimSuffix(sub, "SKILL.md"), "/")
			g.path = sub
			break
		}
	}
	u.Path, u.RawQuery, u.Fragment = strings.TrimSuffix(p, "/"), "", ""
	u.RawPath = ""
	g.repo = u.String()
	return g, nil
}

func checkRef(ref string) error {
	if ref == "" {
		return nil
	}
	if strings.HasPrefix(ref, "-") || strings.Contains(ref, "..") || !gitRefRe.MatchString(ref) {
		return fmt.Errorf("%q isn't a branch, tag or commit", ref)
	}
	return nil
}

func isBareRepo(dir string) bool {
	for _, n := range []string{"HEAD", "objects", "refs"} {
		if _, err := os.Stat(filepath.Join(dir, n)); err != nil {
			return false
		}
	}
	return true
}

// gitFetch makes a shallow copy of repo at ref (the default branch when
// empty) in a new temp folder and returns it with the commit.
func gitFetch(ctx context.Context, repo, ref string) (dir, commit string, err error) {
	gitBin, err := exec.LookPath("git")
	if err != nil {
		return "", "", errors.New("git isn't installed: install it to import skills from a repository")
	}
	dir, err = os.MkdirTemp("", "paddock-skill-git-*")
	if err != nil {
		return "", "", err
	}
	run := func(args ...string) (string, error) {
		c, cancel := context.WithTimeout(ctx, gitTimeout)
		defer cancel()
		base := []string{"-c", "protocol.ext.allow=never", "-c", "core.hooksPath=" + os.DevNull, "-c", "advice.detachedHead=false"}
		cmd := proc.Hide(exec.CommandContext(c, gitBin, append(base, args...)...))
		cmd.Dir = dir
		cmd.Env = append(netproxy.Apply(os.Environ()), "GIT_TERMINAL_PROMPT=0", "GIT_LFS_SKIP_SMUDGE=1", "GCM_INTERACTIVE=never")
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(errb.String())
			if len(msg) > 400 {
				msg = msg[len(msg)-400:]
			}
			return "", fmt.Errorf("git %s: %v: %s", args[0], err, msg)
		}
		return strings.TrimSpace(out.String()), nil
	}
	fail := func(err error) (string, string, error) {
		os.RemoveAll(dir)
		return "", "", err
	}
	if ref != "" && hexRef.MatchString(ref) {
		// a commit: fetch just it when the host allows (a whole id), else
		// the history, to find an abbreviated one
		if _, err := run("init", "-q"); err != nil {
			return fail(err)
		}
		_, err := run("fetch", "-q", "--depth", "1", "--no-tags", "--", repo, ref)
		if err == nil {
			_, err = run("checkout", "-q", "FETCH_HEAD")
		} else if _, err = run("fetch", "-q", "--no-tags", "--", repo, "+refs/heads/*:refs/remotes/origin/*"); err == nil {
			_, err = run("checkout", "-q", ref+"^{commit}")
		}
		if err != nil {
			return fail(err)
		}
	} else {
		args := []string{"clone", "-q", "--depth", "1", "--single-branch", "--no-tags"}
		if ref != "" {
			args = append(args, "--branch", ref)
		}
		if _, err := run(append(args, "--", repo, ".")...); err != nil {
			return fail(err)
		}
	}
	commit, err = run("rev-parse", "HEAD")
	if err != nil {
		return fail(err)
	}
	return dir, commit, nil
}

// ---- the agents' skills folders ----

// SkillFolders is each agent's skills folder here, by agent id;
// "agents" is the shared ~/.agents/skills.
func SkillFolders(e agentcfg.Env) map[string]string {
	out := map[string]string{"agents": filepath.Join(e.Home, ".agents", "skills")}
	for _, a := range agentcfg.Agents {
		if f := a.Files(e); f.Skills != "" {
			out[a.ID] = f.Skills
		}
	}
	return out
}

func fromAgentSkills(e agentcfg.Env, ids []string, now time.Time) ([]candidate, []string, error) {
	folders := SkillFolders(e)
	all := len(ids) == 1 && ids[0] == "all"
	var pick []string
	if all {
		pick = sortedKeys(folders)
	} else {
		for _, id := range ids {
			if a := agentcfg.Find(id); a != nil {
				id = a.ID
			}
			if _, ok := folders[id]; !ok {
				return nil, nil, fmt.Errorf("unknown agent %q, or it has no skills folder", id)
			}
			pick = append(pick, id)
		}
	}
	lib := filepath.Join(Dir(e), "skills")
	seen := map[string]bool{}
	var out []candidate
	var notes []string
	for _, id := range pick {
		dir := folders[id]
		if seen[dir] {
			continue
		}
		seen[dir] = true
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, d := range ents {
			p := filepath.Join(dir, d.Name())
			if strings.HasPrefix(d.Name(), ".") || ours(p, filepath.Join(lib, d.Name())) {
				continue // Paddock's own link: it is the library's
			}
			real, err := filepath.EvalSymlinks(p)
			if err != nil {
				notes = append(notes, fmt.Sprintf("%s: a broken link", trimHome(e, p)))
				continue
			}
			if fi, err := os.Stat(filepath.Join(real, "SKILL.md")); err != nil || !fi.Mode().IsRegular() {
				continue
			}
			if strings.HasPrefix(real, lib+string(filepath.Separator)) {
				continue
			}
			out = append(out, candidate{dir: real, prov: Provenance{Kind: "agent", Source: id, Path: p, When: now}})
		}
	}
	if len(out) == 0 {
		notes = append(notes, "no skills of their own in those agents' folders")
	}
	return out, notes, nil
}

// ---- SKILL.md ----

var skillNameRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func validSkillName(n string) bool { return len(n) <= 64 && skillNameRe.MatchString(n) }

// readSkillMD reads the front matter of dir's SKILL.md: top-level
// scalars, block scalars (| and >) folded to one string.
func readSkillMD(dir string) (map[string]string, string, error) {
	b, err := readLimited(filepath.Join(dir, "SKILL.md"), 1<<20)
	if err != nil {
		return nil, "", err
	}
	return frontMatter(string(b))
}

func frontMatter(s string) (map[string]string, string, error) {
	s = strings.TrimPrefix(strings.ReplaceAll(s, "\r\n", "\n"), "\ufeff")
	if !strings.HasPrefix(s, "---\n") {
		return nil, s, errors.New("SKILL.md has no front matter (--- name, description ---)")
	}
	end := strings.Index(s[4:], "\n---")
	if end < 0 {
		return nil, s, errors.New("SKILL.md's front matter isn't closed with ---")
	}
	head, body := s[4:4+end], s[4+end+4:]
	out := map[string]string{}
	lines := strings.Split(head, "\n")
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		if ln == "" || ln[0] == ' ' || ln[0] == '\t' || ln[0] == '#' {
			continue
		}
		k, v, ok := strings.Cut(ln, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if v == "|" || v == ">" || v == "|-" || v == ">-" || v == "" {
			var parts []string
			for i+1 < len(lines) && (strings.HasPrefix(lines[i+1], " ") || strings.HasPrefix(lines[i+1], "\t") || lines[i+1] == "") {
				i++
				parts = append(parts, strings.TrimSpace(lines[i]))
			}
			sep := " "
			if strings.HasPrefix(v, "|") {
				sep = "\n"
			}
			v = strings.TrimSpace(strings.Join(parts, sep))
		} else if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
			v = strings.ReplaceAll(v[1:len(v)-1], `\"`, `"`)
		}
		out[k] = v
	}
	return out, body, nil
}

// ---- hashing and copying ----

// skipFile is what an import never copies: git's folder, Finder litter
// and Paddock's own copy marker.
func skipFile(rel string, d fs.DirEntry) bool {
	n := d.Name()
	return n == ".git" || n == ".DS_Store" || n == ".paddock-library" || n == "__MACOSX"
}

// hashTree hashes dir's files (names, exec bits, bytes) in order, and
// counts them. Links are left out, as copyTree leaves them.
func hashTree(dir string) (sum string, files int, size int64, err error) {
	h := sha256.New()
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "." {
			return nil
		}
		if skipFile(rel, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if files++; files > maxSkillFiles {
			return fmt.Errorf("more than %d files", maxSkillFiles)
		}
		if size += fi.Size(); size > maxSkillBytes {
			return fmt.Errorf("more than %d MiB", maxSkillBytes>>20)
		}
		fmt.Fprintf(h, "%s\x00%v\x00%d\x00", filepath.ToSlash(rel), fi.Mode()&0o111 != 0, fi.Size())
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		_, err = io.Copy(h, f)
		f.Close()
		return err
	})
	return hex.EncodeToString(h.Sum(nil)[:16]), files, size, err
}

// copyTree copies src's files into dst (made new), links left out.
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel != "." && skipFile(rel, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		t := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(t, 0o755)
		case !d.Type().IsRegular():
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		perm := os.FileMode(0o644)
		if fi.Mode()&0o111 != 0 {
			perm = 0o755
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(t, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

// install puts src's files at the library's skills/<name>, replacing
// what is there in one rename.
func install(lib, name, src string) error {
	skills := filepath.Join(lib, "skills")
	if err := os.MkdirAll(skills, 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(skills, ".import-"+name+"-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := copyTree(src, tmp); err != nil {
		return err
	}
	dst := filepath.Join(skills, name)
	old := ""
	if _, err := os.Lstat(dst); err == nil {
		old = tmp + ".old"
		if err := os.Rename(dst, old); err != nil {
			return err
		}
		defer os.RemoveAll(old)
	}
	if err := os.Rename(tmp, dst); err != nil {
		if old != "" {
			_ = os.Rename(old, dst)
		}
		return err
	}
	return nil
}

// ---- planning and writing ----

// planSkills checks each candidate and decides what to do with it.
// keep, for an update, maps a name to the recorded provenance whose
// library copy is replaced only if unedited.
func planSkills(e agentcfg.Env, cands []candidate, o Options, p *Plan, keep map[string]Provenance) error {
	dir := Dir(e)
	l, err := Load(dir)
	if err != nil {
		return err
	}
	have := map[string]string{} // name → hash of the library's copy
	byHash := map[string]string{}
	for _, n := range l.Skills {
		if h, _, _, err := hashTree(filepath.Join(dir, "skills", n)); err == nil {
			have[n], byHash[h] = h, n
		}
	}
	taken := map[string]int{}
	for _, c := range cands {
		it := SkillItem{Source: c.prov, dir: c.dir}
		fm, _, err := readSkillMD(c.dir)
		folder := filepath.Base(c.dir)
		it.Name = fm["name"]
		if it.Name == "" {
			it.Name = folder
			if err == nil {
				it.Notes = append(it.Notes, "SKILL.md names no skill: named after its folder")
			}
		}
		it.Description = fm["description"]
		if !o.wants(it.Name) {
			continue
		}
		h, files, size, herr := hashTree(c.dir)
		it.Files, it.Bytes = files, size
		switch {
		case err != nil:
			it.Action, it.Reason = Invalid, err.Error()
		case herr != nil:
			it.Action, it.Reason = Invalid, herr.Error()
		case !validSkillName(it.Name):
			it.Action, it.Reason = Invalid, fmt.Sprintf("%q isn't a skill name: lowercase letters, digits and single hyphens, at most 64", it.Name)
		case it.Description == "":
			it.Action, it.Reason = Invalid, "SKILL.md has no description: agents choose a skill by it"
		case len(it.Description) > 1024:
			it.Action, it.Reason = Invalid, "SKILL.md's description is longer than 1024 characters"
		}
		if it.Action != Invalid && it.Name != folder {
			it.Notes = append(it.Notes, fmt.Sprintf("its folder is %q: imported as %q, the name SKILL.md gives", folder, it.Name))
		}
		rep := scanSkill(c.dir)
		it.Scripts, it.Findings, it.Network = rep.Scripts, rep.Findings, rep.Network
		if rep.More > 0 {
			it.Notes = append(it.Notes, fmt.Sprintf("%d more findings not listed", rep.More))
		}
		if it.Action == Invalid {
			p.Skills = append(p.Skills, it)
			continue
		}
		it.Source.Hash = h
		if i, dup := taken[it.Name]; dup {
			prev := p.Skills[i]
			if prev.Source.Hash == h {
				it.Action, it.Reason = Duplicate, "the same skill also comes from "+describe(e, prev.Source)
			} else {
				it.Action, it.Reason = Conflict, "another skill by this name comes from "+describe(e, prev.Source)
			}
			p.Skills = append(p.Skills, it)
			continue
		}
		cur, has := have[it.Name]
		switch {
		case has && cur == h:
			it.Action = Unchanged
		case has && keep != nil:
			if rec := keep[it.Name]; rec.Hash != "" && rec.Hash != cur && !o.Replace {
				it.Action, it.Reason = Conflict, "edited in the library since it was imported (force to overwrite)"
			} else {
				it.Action, it.Reason = Replace, "a newer version from its source"
			}
		case has:
			if o.Replace {
				it.Action, it.Reason = Replace, "replaces the library's skill by this name"
			} else {
				it.Action, it.Reason = Conflict, "the library has a different skill by this name (replace to overwrite)"
			}
		default:
			if other, ok := byHash[h]; ok {
				it.Action, it.Reason = Duplicate, "the library has the same files as "+other
			} else {
				it.Action = Add
			}
		}
		taken[it.Name] = len(p.Skills)
		p.Skills = append(p.Skills, it)
	}
	sort.SliceStable(p.Skills, func(i, j int) bool { return p.Skills[i].Name < p.Skills[j].Name })
	if len(p.Skills) == 0 {
		p.problem("no skills to import")
	}
	return nil
}

func describe(e agentcfg.Env, pv Provenance) string {
	switch pv.Kind {
	case "agent":
		return pv.Source + " (" + trimHome(e, pv.Path) + ")"
	case "upload":
		return "the uploaded zip"
	case "folder":
		return trimHome(e, pv.Source)
	}
	if pv.Path != "" {
		return pv.Source + " " + pv.Path
	}
	return pv.Source
}

func applySkills(e agentcfg.Env, p *Plan) error {
	if !p.Changed() {
		return nil
	}
	dir := Dir(e)
	src, err := loadSources(dir)
	if err != nil {
		return err
	}
	for _, it := range p.Skills {
		if it.Action != Add && it.Action != Replace {
			continue
		}
		if err := install(dir, it.Name, it.dir); err != nil {
			return fmt.Errorf("skill %s: %w", it.Name, err)
		}
		src.Skills[it.Name] = it.Source
	}
	return src.save(dir)
}
