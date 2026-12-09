package library

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/netproxy"
)

const (
	sha1 = "1111111111111111111111111111111111111111"
	sha2 = "2222222222222222222222222222222222222222"
)

// tent is one tarball entry: a file (body), a folder (name ends in /)
// or a link (link set).
type tent struct{ name, body, link string }

func tarball(t *testing.T, top string, es ...tent) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": "x"}})
	_ = tw.WriteHeader(&tar.Header{Typeflag: tar.TypeDir, Name: top + "/", Mode: 0o755})
	for _, e := range es {
		name := e.name
		if !strings.HasPrefix(name, "/") && !strings.HasPrefix(name, "..") {
			name = top + "/" + name
		}
		h := &tar.Header{Name: name, Mode: 0o644}
		switch {
		case e.link != "":
			h.Typeflag, h.Linkname = tar.TypeSymlink, e.link
		case strings.HasSuffix(e.name, "/"):
			h.Typeflag, h.Mode = tar.TypeDir, 0o755
		default:
			h.Typeflag, h.Size = tar.TypeReg, int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			_, _ = tw.Write([]byte(e.body))
		}
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func skillMD(name string) string {
	return "---\nname: " + name + "\ndescription: The " + name + " skill.\n---\n\n# " + name + "\n"
}

// fakeGitHub stands in for the catalog's host, codeload.github.com,
// github.com (a repository's page) and raw.githubusercontent.com.
type fakeGitHub struct {
	*httptest.Server
	mu       sync.Mutex
	catalog  []byte
	etag     string
	tarballs map[string][]byte // owner/repo@sha
	repos    map[string]bool
	reqs     []string
}

func newFake(t *testing.T) *fakeGitHub {
	f := &fakeGitHub{tarballs: map[string][]byte{}, repos: map[string]bool{}, etag: `"v1"`}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.reqs = append(f.reqs, r.Method+" "+r.URL.Path)
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		switch {
		case r.URL.Path == "/catalog.json":
			if r.Header.Get("If-None-Match") == f.etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", f.etag)
			_, _ = w.Write(f.catalog)
		case len(parts) == 4 && parts[2] == "tar.gz":
			b, ok := f.tarballs[parts[0]+"/"+parts[1]+"@"+parts[3]]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(b)
		case len(parts) == 2 && r.Method == http.MethodHead:
			if !f.repos[parts[0]+"/"+parts[1]] {
				w.WriteHeader(http.StatusNotFound)
			}
		case len(parts) >= 4: // raw: owner/repo/sha/path
			b, ok := f.tarballs[parts[0]+"/"+parts[1]+"@"+parts[2]]
			if !ok {
				http.NotFound(w, r)
				return
			}
			want := strings.Join(parts[3:], "/")
			gz, _ := gzip.NewReader(bytes.NewReader(b))
			tr := tar.NewReader(gz)
			for {
				h, err := tr.Next()
				if err != nil {
					http.NotFound(w, r)
					return
				}
				if _, rel, _ := strings.Cut(h.Name, "/"); rel == want {
					_, _ = io.Copy(w, tr)
					return
				}
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	oldC, oldR := codeloadBase, rawBase
	codeloadBase, rawBase = f.URL, f.URL
	t.Cleanup(func() { codeloadBase, rawBase = oldC, oldR })
	return f
}

func (f *fakeGitHub) setCatalog(t *testing.T, c *Catalog, etag string) {
	b, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.catalog, f.etag = b, etag
	f.mu.Unlock()
}

func (f *fakeGitHub) count(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, r := range f.reqs {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

// catalogEnv is a sandbox with Claude Code and Codex present (their
// folders), whose catalog is f's.
func catalogEnv(t *testing.T, f *fakeGitHub) agentcfg.Env {
	e := sandbox(t)
	e.Getenv = func(k string) string {
		if k == "PADDOCK_CATALOG_URL" {
			return f.URL + "/catalog.json"
		}
		return ""
	}
	for _, d := range []string{".claude", ".codex"} {
		if err := os.MkdirAll(filepath.Join(e.Home, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func testCatalog(commit string) *Catalog {
	return &Catalog{Schema: CatalogSchema, Generated: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), Items: []CatalogItem{
		{ID: "skill:o/single", Kind: "skill", Name: "skill-a", Repo: "o/single", LicenseNote: Words{En: "Open licence: MIT"},
			Install: CatalogInstall{Commit: commit, Path: "skill-a"}},
		{ID: "skill:o/coll", Kind: "skill", Name: "coll", Repo: "o/coll", Install: CatalogInstall{Commit: sha1},
			Skills: []CatalogSkill{{Name: "x", Path: "skills/x"}, {Name: "y", Path: "skills/y", Risk: Words{En: "Runs a script."}}}},
		{ID: "skill:o/bad", Kind: "skill", Name: "bad", Repo: "o/bad", Install: CatalogInstall{Commit: sha1, Path: "bad"}},
		{ID: "skill:o/gone", Kind: "skill", Name: "gone", Repo: "o/gone", Install: CatalogInstall{Commit: sha1, Path: "gone"}},
		{ID: "skill:o/single-old", Kind: "skill", Name: "old", Repo: "o/single", Install: CatalogInstall{Commit: "3333333333333333333333333333333333333333", Path: "old"}},
		{ID: "mcp:o/srv", Kind: "mcp", Name: "Srv", Repo: "o/srv",
			Install: CatalogInstall{Commit: commit, Name: "srv", Transport: "stdio", Command: "npx", Args: []string{"-y", "srv-mcp@1.0.0", "{folder}"}},
			Params:  []CatalogParam{{Name: "folder"}},
			Secrets: []CatalogSecret{{Name: "SRV_API_KEY"}, {Name: "SRV_TOKEN", Optional: true}}},
		{ID: "mcp:hosted", Kind: "mcp", Name: "Hosted", Auth: "oauth", Install: CatalogInstall{Name: "hosted", Transport: "http", URL: "https://mcp.example.com/mcp"}},
		{ID: "mcp:o/manual", Kind: "mcp", Name: "Manual", Repo: "o/manual"},
	}}
}

func seedFake(t *testing.T, f *fakeGitHub) {
	f.repos["o/single"], f.repos["o/coll"], f.repos["o/bad"] = true, true, true
	f.tarballs["o/single@"+sha1] = tarball(t, "single-"+sha1,
		tent{name: "README.md", body: "not wanted"},
		tent{name: "skill-a/"},
		tent{name: "skill-a/SKILL.md", body: skillMD("skill-a")},
		tent{name: "skill-a/ref.md", body: "one"},
		tent{name: "skill-a/old.md", body: "gone in 2"},
		tent{name: "other/link", link: "/etc/passwd"}) // a link outside what is wanted is left
	f.tarballs["o/single@"+sha2] = tarball(t, "single-"+sha2,
		tent{name: "skill-a/SKILL.md", body: skillMD("skill-a")},
		tent{name: "skill-a/ref.md", body: "two"},
		tent{name: "skill-a/new.md", body: "new"})
	f.tarballs["o/coll@"+sha1] = tarball(t, "coll-"+sha1,
		tent{name: "skills/x/SKILL.md", body: skillMD("x")},
		tent{name: "skills/y/SKILL.md", body: skillMD("y")},
		tent{name: "skills/y/run.sh", body: "echo hi"})
	f.tarballs["o/bad@"+sha1] = tarball(t, "bad-"+sha1, tent{name: "bad/SKILL.md", body: skillMD("not-bad")})
	f.setCatalog(t, testCatalog(sha1), `"v1"`)
}

func code(err error) string {
	var ce *CatalogError
	if errors.As(err, &ce) {
		return ce.Code
	}
	return ""
}

// The catalog is fetched once, kept with its ETag, asked again at most
// daily (a 304 keeps the copy as it is) and served from the copy,
// marked offline, when the host cannot be reached.
func TestCatalogCache(t *testing.T) {
	f := newFake(t)
	seedFake(t, f)
	e := catalogEnv(t, f)
	ctx := context.Background()
	s, err := LoadCatalog(ctx, e, false)
	if err != nil || s.Offline || len(s.Catalog.Items) != 8 {
		t.Fatalf("first: %+v %v", s, err)
	}
	file := filepath.Join(e.Paddock, "catalog", "v1.json")
	if tag := read(t, filepath.Join(e.Paddock, "catalog", "v1.etag")); strings.TrimSpace(tag) != `"v1"` {
		t.Fatalf("etag %q", tag)
	}
	if _, err := LoadCatalog(ctx, e, false); err != nil || f.count("GET /catalog.json") != 1 {
		t.Fatalf("asked again within the day: %d %v", f.count("GET /catalog.json"), err)
	}
	before := read(t, file)
	old := time.Now().Add(-48 * time.Hour)
	_ = os.Chtimes(file, old, old)
	s, err = LoadCatalog(ctx, e, false) // a day old: asked again, 304
	if err != nil || f.count("GET /catalog.json") != 2 || read(t, file) != before {
		t.Fatalf("304: %d %v", f.count("GET /catalog.json"), err)
	}
	if time.Since(s.Fetched) > time.Minute {
		t.Fatalf("a 304 confirms the copy: fetched %v", s.Fetched)
	}
	// a new catalog is fetched on demand
	c := testCatalog(sha2)
	f.setCatalog(t, c, `"v2"`)
	if s, err = LoadCatalog(ctx, e, true); err != nil || s.Catalog.Items[0].Install.Commit != sha2 {
		t.Fatalf("refresh: %v", err)
	}
	// offline: the copy, with its date
	f.Close()
	s, err = LoadCatalog(ctx, e, true)
	if err != nil || !s.Offline || s.Catalog.Items[0].Install.Commit != sha2 || s.Fetched.IsZero() {
		t.Fatalf("offline: %+v %v", s, err)
	}
	// none kept and none reached
	e2 := catalogEnv(t, f)
	if _, err := LoadCatalog(ctx, e2, false); !errors.Is(err, ErrNoCatalog) {
		t.Fatalf("nothing kept: %v", err)
	}
}

// The catalog's address: the environment, else the setting, else ours.
func TestCatalogURL(t *testing.T) {
	e := sandbox(t)
	if u := CatalogURL(e); u != DefaultCatalogURL {
		t.Fatal(u)
	}
	if err := SetCatalogURL(e, "ftp://x"); err == nil {
		t.Fatal("ftp accepted")
	}
	if err := SetCatalogURL(e, "https://mirror.example/catalog/v1.json"); err != nil || CatalogURL(e) != "https://mirror.example/catalog/v1.json" {
		t.Fatal(CatalogURL(e), err)
	}
	if err := SetCatalogURL(e, ""); err != nil || CatalogURL(e) != DefaultCatalogURL {
		t.Fatal(CatalogURL(e), err)
	}
}

// Fetching goes through the app's network proxy setting.
func TestCatalogProxy(t *testing.T) {
	var asked []string
	var mu sync.Mutex
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.String())
		mu.Unlock()
		b, _ := json.Marshal(testCatalog(sha1))
		_, _ = w.Write(b)
	}))
	defer proxy.Close()
	home := t.TempDir()
	if err := netproxy.Save(home, netproxy.Setting{Mode: netproxy.ModeCustom, URL: proxy.URL}); err != nil {
		t.Fatal(err)
	}
	netproxy.SetHome(home)
	defer netproxy.SetHome("")
	e := sandbox(t)
	e.Getenv = func(k string) string {
		if k == "PADDOCK_CATALOG_URL" {
			return "http://catalog.paddock.test/catalog/v1.json"
		}
		return ""
	}
	if _, err := LoadCatalog(context.Background(), e, false); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != "http://catalog.paddock.test/catalog/v1.json" {
		t.Fatalf("the proxy was asked %v", asked)
	}
}

// Unpacking takes only the wanted folders, and refuses entries leaving
// the folder, links in what is wanted, and what is over the limits.
func TestUntarLimits(t *testing.T) {
	untar := func(want map[string]bool, es ...tent) (string, error) {
		dst := t.TempDir()
		return dst, untarWanted(bytes.NewReader(tarball(t, "r-sha", es...)), dst, want)
	}
	dst, err := untar(map[string]bool{"a": true}, tent{name: "a/SKILL.md", body: "x"}, tent{name: "b/SKILL.md", body: "y"}, tent{name: "ab/f", body: "z"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dst, "a", "SKILL.md")); err != nil {
		t.Fatal("a missing")
	}
	for _, p := range []string{"b", "ab"} {
		if _, err := os.Stat(filepath.Join(dst, p)); err == nil {
			t.Fatalf("%s unpacked", p)
		}
	}
	for name, es := range map[string][]tent{
		"traversal": {{name: "a/../../evil", body: "x"}},
		"absolute":  {{name: "/etc/evil", body: "x"}},
		"dotdot":    {{name: "../evil", body: "x"}},
		"link":      {{name: "a/SKILL.md", body: "x"}, {name: "a/l", link: "../../x"}},
	} {
		if _, err := untar(map[string]bool{"a": true}, es...); code(err) != "unsafe" {
			t.Errorf("%s: %v", name, err)
		}
	}
	// on Windows, a name it cannot hold is refused (not written to a
	// device, nor merged with another)
	defer func(w bool) { windowsNames = w }(windowsNames)
	windowsNames = true
	for _, n := range []string{"a/NUL", "a/con.txt", "a/Aux.md", "a/com1", "a/LPT9.log", "a/x./f", "a/y ", "a/q?.md", "a/b<c"} {
		if _, err := untar(map[string]bool{"a": true}, tent{name: n, body: "x"}); code(err) != "unsafe" {
			t.Errorf("%s on Windows: %v", n, err)
		}
	}
	if _, err := untar(map[string]bool{"a": true}, tent{name: "a/console.md", body: "x"}, tent{name: "a/com10.md", body: "x"}, tent{name: "a/.nul", body: "x"}); err != nil {
		t.Errorf("names Windows holds: %v", err)
	}
	windowsNames = false
	if runtime.GOOS != "windows" {
		if _, err := untar(map[string]bool{"a": true}, tent{name: "a/aux.md", body: "x"}); err != nil {
			t.Errorf("aux.md elsewhere: %v", err)
		}
	}

	defer func(f int64, n int, s int64) { maxFileBytes, maxSkillFiles, maxSkillBytes = f, n, s }(maxFileBytes, maxSkillFiles, maxSkillBytes)
	maxFileBytes, maxSkillFiles, maxSkillBytes = 10, 3, 15
	if _, err := untar(map[string]bool{"": true}, tent{name: "big", body: strings.Repeat("x", 11)}); code(err) != "too-large" {
		t.Errorf("a big file: %v", err)
	}
	if _, err := untar(map[string]bool{"": true}, tent{name: "1", body: "1"}, tent{name: "2", body: "2"}, tent{name: "3", body: "3"}, tent{name: "4", body: "4"}); code(err) != "too-large" {
		t.Errorf("many files: %v", err)
	}
	if _, err := untar(map[string]bool{"": true}, tent{name: "1", body: "123456789"}, tent{name: "2", body: "123456789"}); code(err) != "too-large" {
		t.Errorf("a big skill: %v", err)
	}
}

// A download over the cap is refused, as is a repository or commit gone.
func TestFetchTarballErrors(t *testing.T) {
	f := newFake(t)
	seedFake(t, f)
	ctx := context.Background()
	if _, _, err := fetchTarball(ctx, "o/gone", sha1, []string{"gone"}); code(err) != "repo-gone" {
		t.Errorf("repo gone: %v", err)
	}
	if _, _, err := fetchTarball(ctx, "o/single", sha2[:39]+"9", []string{"skill-a"}); code(err) != "commit-gone" {
		t.Errorf("commit gone: %v", err)
	}
	if _, _, err := fetchTarball(ctx, "o/single", sha1, []string{"nope"}); code(err) != "commit-gone" {
		t.Errorf("no such folder: %v", err)
	}
	if _, _, err := fetchTarball(ctx, "../x", sha1, nil); err == nil {
		t.Error("a bad repository name")
	}
	defer func(n int64) { maxTarballBytes = n }(maxTarballBytes)
	maxTarballBytes = 64
	if _, _, err := fetchTarball(ctx, "o/single", sha1, []string{"skill-a"}); code(err) != "too-large" {
		t.Errorf("too large: %v", err)
	}
}

func linked(t *testing.T, e agentcfg.Env, agent, name string) string {
	t.Helper()
	dir := agentcfg.Find(agent).Files(e).Skills
	target, err := os.Readlink(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return target
}

// A skill installs at its pinned commit into the library, is linked into
// each program, records where it came from, updates after showing what
// changed, and is removed everywhere.
func TestCatalogInstallSkill(t *testing.T) {
	f := newFake(t)
	seedFake(t, f)
	e := catalogEnv(t, f)
	ctx := context.Background()
	plan, err := PlanCatalog(ctx, e, "skill:o/single", nil)
	if err != nil {
		t.Fatal(err)
	}
	var progs []string
	for _, l := range plan.Links {
		progs = append(progs, l.Program)
	}
	if !slices.Contains(progs, "claude") || !slices.Contains(progs, "codex") || !strings.HasSuffix(plan.Keep, filepath.Join("skills", "skill-a")) {
		t.Fatalf("plan %+v", plan)
	}
	if _, err := InstallCatalog(ctx, e, "skill:o/single", CatalogOptions{}); err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join(Dir(e), "skills", "skill-a")
	if read(t, filepath.Join(lib, "ref.md")) != "one" {
		t.Fatal("not in the library")
	}
	if _, err := os.Stat(filepath.Join(Dir(e), "skills", "README.md")); err == nil {
		t.Fatal("unwanted file unpacked")
	}
	for _, a := range []string{"claude", "codex"} {
		if linked(t, e, a, "skill-a") != lib {
			t.Fatalf("%s: not linked", a)
		}
	}
	src, _ := loadSources(Dir(e))
	pv := src.Skills["skill-a"]
	if pv.Kind != "catalog" || pv.Catalog != "skill:o/single" || pv.Source != "o/single" || pv.Path != "skill-a" || pv.Commit != sha1 || pv.License != "Open licence: MIT" {
		t.Fatalf("source %+v", pv)
	}
	s, _ := ServeCatalog(ctx, e, false)
	if s.Installed["skill:o/single"] != sha1 {
		t.Fatalf("installed %v", s.Installed)
	}

	// the catalog moves on: the plan says what changes, the update does it
	f.setCatalog(t, testCatalog(sha2), `"v2"`)
	if _, err := LoadCatalog(ctx, e, true); err != nil {
		t.Fatal(err)
	}
	plan, err = PlanCatalog(ctx, e, "skill:o/single", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Changes) != 1 || !slices.Equal(plan.Changes[0].Added, []string{"new.md"}) || !slices.Equal(plan.Changes[0].Removed, []string{"old.md"}) || !slices.Equal(plan.Changes[0].Changed, []string{"ref.md"}) {
		t.Fatalf("changes %+v", plan.Changes)
	}
	if _, err := InstallCatalog(ctx, e, "skill:o/single", CatalogOptions{}); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(lib, "ref.md")) != "two" {
		t.Fatal("not updated")
	}
	if s, _ := ServeCatalog(ctx, e, false); s.Installed["skill:o/single"] != sha2 {
		t.Fatalf("after the update %v", s.Installed)
	}

	// removed: from the library and every program
	if _, err := RemoveCatalog(e, "skill:o/single"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(lib); err == nil {
		t.Fatal("still in the library")
	}
	for _, a := range []string{"claude", "codex"} {
		if _, err := os.Lstat(filepath.Join(agentcfg.Find(a).Files(e).Skills, "skill-a")); err == nil {
			t.Fatalf("%s: still linked", a)
		}
	}
	if s, _ := ServeCatalog(ctx, e, false); s.Installed["skill:o/single"] != "" {
		t.Fatal("still listed as installed")
	}
}

// Of a collection only the skills picked install; a SKILL.md naming
// another skill than the catalog is refused; a name the library has from
// elsewhere is not overwritten; nothing runs.
func TestCatalogInstallChecks(t *testing.T) {
	f := newFake(t)
	seedFake(t, f)
	e := catalogEnv(t, f)
	ctx := context.Background()
	if _, err := InstallCatalog(ctx, e, "skill:o/coll", CatalogOptions{Skills: []string{"y"}}); err != nil {
		t.Fatal(err)
	}
	l, _ := Load(Dir(e))
	if !slices.Equal(l.Skills, []string{"y"}) {
		t.Fatalf("skills %v", l.Skills)
	}
	if fi, err := os.Stat(filepath.Join(Dir(e), "skills", "y", "run.sh")); err != nil || fi.Mode()&0o111 != 0 {
		t.Fatalf("run.sh: %v", err) // copied as a plain file, not run, not made executable
	}
	src, _ := loadSources(Dir(e))
	if src.Skills["y"].Risk != "Runs a script." {
		t.Fatalf("risk not recorded: %+v", src.Skills["y"])
	}
	s, _ := ServeCatalog(ctx, e, false)
	if !slices.Equal(s.Skills["skill:o/coll"], []string{"y"}) {
		t.Fatalf("installed skills %v", s.Skills)
	}
	if _, err := InstallCatalog(ctx, e, "skill:o/coll", CatalogOptions{Skills: []string{"nope"}}); code(err) != "unknown" {
		t.Fatalf("unknown skill: %v", err)
	}
	if _, err := InstallCatalog(ctx, e, "skill:o/bad", CatalogOptions{}); code(err) != "name-mismatch" {
		t.Fatalf("name mismatch: %v", err)
	}
	if _, err := os.Stat(filepath.Join(Dir(e), "skills", "not-bad")); err == nil {
		t.Fatal("a mismatched skill was installed")
	}
	if _, err := InstallCatalog(ctx, e, "skill:o/gone", CatalogOptions{}); code(err) != "repo-gone" {
		t.Fatalf("repo gone: %v", err)
	}
	write(t, filepath.Join(Dir(e), "skills", "skill-a", "SKILL.md"), skillMD("skill-a"))
	if _, err := InstallCatalog(ctx, e, "skill:o/single", CatalogOptions{}); code(err) != "conflict" {
		t.Fatalf("conflict: %v", err)
	}
	if read(t, filepath.Join(Dir(e), "skills", "skill-a", "SKILL.md")) != skillMD("skill-a") || fileExists(filepath.Join(Dir(e), "skills", "skill-a", "ref.md")) {
		t.Fatal("the library's own skill was overwritten")
	}
	// no program takes skills: said so
	e2 := catalogEnv(t, f)
	for _, d := range []string{".claude", ".codex"} {
		os.RemoveAll(filepath.Join(e2.Home, d))
	}
	if _, err := InstallCatalog(ctx, e2, "skill:o/coll", CatalogOptions{}); code(err) != "no-program" {
		t.Fatalf("no program: %v", err)
	}
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

// A catalog skill's path with ".." in it is the folder fetched (cleaned
// to the repository's), never a folder beside the download's temp folder.
func TestCatalogSkillPathStaysInDownload(t *testing.T) {
	f := newFake(t)
	seedFake(t, f)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	write(t, filepath.Join(tmp, "evil", "SKILL.md"), skillMD("skill-e")) // not the repository's
	f.repos["o/esc"] = true
	f.tarballs["o/esc@"+sha1] = tarball(t, "esc-"+sha1,
		tent{name: "evil/SKILL.md", body: skillMD("skill-e")},
		tent{name: "evil/ok.md", body: "from the repository"})
	c := testCatalog(sha1)
	c.Items = append(c.Items, CatalogItem{ID: "skill:o/esc", Kind: "skill", Name: "skill-e", Repo: "o/esc",
		Install: CatalogInstall{Commit: sha1, Path: "../evil"}})
	f.setCatalog(t, c, `"esc"`)
	e := catalogEnv(t, f)
	if _, err := InstallCatalog(context.Background(), e, "skill:o/esc", CatalogOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(Dir(e), "skills", "skill-e", "ok.md")); got != "from the repository" {
		t.Fatalf("installed from outside the download: ok.md %q", got)
	}
}

// An MCP server installs with the catalog's pinned command, its
// parameters filled in and its secrets in the library's env as imports
// keep them, and is written into each program's config; a hosted one as
// its URL. An update keeps the values typed before.
func TestCatalogInstallServer(t *testing.T) {
	f := newFake(t)
	seedFake(t, f)
	e := catalogEnv(t, f)
	ctx := context.Background()
	if _, err := InstallCatalog(ctx, e, "mcp:o/srv", CatalogOptions{Params: map[string]string{"folder": "/data"}}); code(err) != "missing" {
		t.Fatalf("no secret: %v", err)
	}
	if _, err := InstallCatalog(ctx, e, "mcp:o/srv", CatalogOptions{Secrets: map[string]string{"SRV_API_KEY": "k-123"}}); code(err) != "missing" {
		t.Fatalf("no folder: %v", err)
	}
	if _, err := InstallCatalog(ctx, e, "mcp:o/srv", CatalogOptions{Params: map[string]string{"folder": "/data"}, Secrets: map[string]string{"SRV_API_KEY": "k-123"}}); err != nil {
		t.Fatal(err)
	}
	l, _ := Load(Dir(e))
	got := l.Servers["srv"]
	if got.Command != "npx" || !slices.Equal(got.Args, []string{"-y", "srv-mcp@1.0.0", "/data"}) || got.Env["SRV_API_KEY"] != "k-123" || len(got.Env) != 1 {
		t.Fatalf("server %+v", got)
	}
	claude := read(t, filepath.Join(e.Home, ".claude.json"))
	if !strings.Contains(claude, `"srv-mcp@1.0.0"`) || !strings.Contains(claude, "k-123") {
		t.Fatalf("not in Claude Code's config: %s", claude)
	}
	if lst, _ := List(e); lst.MCP[0].Server.Env["SRV_API_KEY"] != Masked {
		t.Fatal("the listing shows the secret")
	}
	if _, err := InstallCatalog(ctx, e, "mcp:hosted", CatalogOptions{}); err != nil {
		t.Fatal(err)
	}
	if l, _ = Load(Dir(e)); l.Servers["hosted"].URL != "https://mcp.example.com/mcp" {
		t.Fatalf("hosted %+v", l.Servers["hosted"])
	}
	s, _ := ServeCatalog(ctx, e, false)
	if s.Installed["mcp:o/srv"] != sha1 || s.Installed["mcp:hosted"] != "installed" {
		t.Fatalf("installed %v", s.Installed)
	}
	// the catalog moves on: the update says the command's change and keeps
	// the folder and the key
	c := testCatalog(sha2)
	c.Items[5].Install.Args = []string{"-y", "srv-mcp@1.1.0", "{folder}"}
	f.setCatalog(t, c, `"v3"`)
	if _, err := LoadCatalog(ctx, e, true); err != nil {
		t.Fatal(err)
	}
	plan, err := PlanCatalog(ctx, e, "mcp:o/srv", nil)
	if err != nil || plan.Was != "npx -y srv-mcp@1.0.0 /data" || plan.Now != "npx -y srv-mcp@1.1.0 /data" {
		t.Fatalf("plan %+v %v", plan, err)
	}
	if _, err := InstallCatalog(ctx, e, "mcp:o/srv", CatalogOptions{}); err != nil {
		t.Fatal(err)
	}
	if l, _ = Load(Dir(e)); l.Servers["srv"].Args[1] != "srv-mcp@1.1.0" || l.Servers["srv"].Args[2] != "/data" || l.Servers["srv"].Env["SRV_API_KEY"] != "k-123" {
		t.Fatalf("updated %+v", l.Servers["srv"])
	}
	if _, err := InstallCatalog(ctx, e, "mcp:o/manual", CatalogOptions{}); code(err) != "manual" {
		t.Fatalf("manual: %v", err)
	}
	if _, err := RemoveCatalog(e, "mcp:o/srv"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(read(t, filepath.Join(e.Home, ".claude.json")), "srv-mcp") {
		t.Fatal("still in Claude Code's config")
	}
}

// The API: the catalog with what is installed, a SKILL.md as plain
// text, and failures with a code.
func TestCatalogAPI(t *testing.T) {
	f := newFake(t)
	seedFake(t, f)
	e := catalogEnv(t, f)
	mux := http.NewServeMux()
	Routes(func() agentcfg.Env { return e })(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	get := func(p string) (*http.Response, string) {
		res, err := http.Get(srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		return res, string(b)
	}
	res, body := get("/v1/catalog")
	if res.StatusCode != 200 || !strings.Contains(body, `"installed":{}`) || !strings.Contains(body, "skill:o/single") {
		t.Fatalf("%d %s", res.StatusCode, body[:min(200, len(body))])
	}
	res, body = get("/v1/catalog/skillmd?id=skill:o/coll&skill=y")
	if res.StatusCode != 200 || body != skillMD("y") || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") {
		t.Fatalf("skillmd %d %q", res.StatusCode, body)
	}
	res, body = get("/v1/catalog/skillmd?id=skill:o/single")
	if res.StatusCode != 200 || body != skillMD("skill-a") {
		t.Fatalf("skillmd %d %q", res.StatusCode, body)
	}
	n := f.count("GET /o/single/" + sha1 + "/skill-a/SKILL.md")
	get("/v1/catalog/skillmd?id=skill:o/single")
	if f.count("GET /o/single/"+sha1+"/skill-a/SKILL.md") != n {
		t.Fatal("the SKILL.md was fetched again")
	}
	res, body = get("/v1/catalog/plan?id=nope")
	if res.StatusCode != 404 || !strings.Contains(body, `"code":"unknown"`) {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
	r, _ := http.Post(srv.URL+"/v1/catalog/install", "application/json", strings.NewReader(`{"id":"skill:o/bad"}`))
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if r.StatusCode != 400 || !strings.Contains(string(b), `"code":"name-mismatch"`) {
		t.Fatalf("%d %s", r.StatusCode, b)
	}
	if f.count("GET /api") > 0 {
		t.Fatal("asked an API")
	}
}
