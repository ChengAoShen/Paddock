// Package linkcheck checks the website's and the READMEs' own links: every
// href and src of site/**/*.html that stays on the site names a file that
// is there (or a redirect of site/_redirects), with the #id it names; every
// relative link and picture of README.md and README.zh-CN.md names a file
// of the repository.
package linkcheck

import (
	"bufio"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	root    = filepath.Join("..", "..", "..")
	site    = filepath.Join(root, "site")
	reAttr  = regexp.MustCompile(`\s(?:href|src)="([^"]*)"`)
	reID    = regexp.MustCompile(`\sid="([^"]+)"`)
	reMDRef = regexp.MustCompile(`\]\(([^)\s]+)\)|\s(?:src|srcset)="([^"]+)"`)
)

// redirects are site/_redirects' sources.
func redirects(t *testing.T) map[string]bool {
	f, err := os.Open(filepath.Join(site, "_redirects"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if fs := strings.Fields(sc.Text()); len(fs) >= 2 && !strings.HasPrefix(fs[0], "#") {
			m[fs[0]] = true
		}
	}
	return m
}

// file is the file a site path is served from, "" if none.
func file(p string) string {
	f := filepath.Join(site, filepath.FromSlash(strings.TrimPrefix(p, "/")))
	if strings.HasSuffix(p, "/") {
		f = filepath.Join(f, "index.html")
	}
	if st, err := os.Stat(f); err == nil {
		if st.IsDir() {
			f = filepath.Join(f, "index.html")
			if _, err := os.Stat(f); err != nil {
				return ""
			}
		}
		return f
	}
	if _, err := os.Stat(f + ".html"); err == nil {
		return f + ".html"
	}
	return ""
}

var idCache = map[string]map[string]bool{}

func ids(t *testing.T, f string) map[string]bool {
	if m, ok := idCache[f]; ok {
		return m
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]bool{}
	for _, x := range reID.FindAllStringSubmatch(string(b), -1) {
		m[x[1]] = true
	}
	idCache[f] = m
	return m
}

func TestSiteLinks(t *testing.T) {
	redir := redirects(t)
	n := 0
	err := filepath.WalkDir(site, func(f string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "demo" || d.Name() == "docs-src" || d.Name() == "tools") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(f, ".html") {
			return nil
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(site, f)
		base := "/" + filepath.ToSlash(filepath.Dir(rel)) + "/"
		for _, m := range reAttr.FindAllStringSubmatch(string(b), -1) {
			u := m[1]
			if u == "" || strings.Contains(u, "://") || strings.HasPrefix(u, "mailto:") || strings.HasPrefix(u, "data:") || strings.HasPrefix(u, "javascript:") {
				continue
			}
			n++
			p, frag, _ := strings.Cut(u, "#")
			p, _, _ = strings.Cut(p, "?")
			target := f
			if p != "" {
				if !strings.HasPrefix(p, "/") {
					p = path.Join(base, p)
					if strings.HasSuffix(u, "/") || strings.HasSuffix(strings.SplitN(u, "#", 2)[0], "/") {
						p += "/"
					}
				}
				if redir[p] || redir[strings.TrimSuffix(p, "/")] {
					continue
				}
				target = file(p)
				if target == "" {
					t.Errorf("%s: %q: no file %s", rel, u, p)
					continue
				}
			}
			if frag != "" && strings.HasSuffix(target, ".html") && !ids(t, target)[frag] {
				t.Errorf("%s: %q: no id %q", rel, u, frag)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d links", n)
	if n < 100 {
		t.Fatalf("only %d links checked", n)
	}
}

func TestReadmeLinks(t *testing.T) {
	for _, name := range []string{"README.md", "README.zh-CN.md", "CONTRIBUTING.md"} {
		b, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range reMDRef.FindAllStringSubmatch(string(b), -1) {
			u := m[1] + m[2]
			if u == "" || strings.Contains(u, "://") || strings.HasPrefix(u, "#") || strings.HasPrefix(u, "mailto:") {
				continue
			}
			p, _, _ := strings.Cut(u, "#")
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); err != nil {
				t.Errorf("%s: %q: no such file", name, u)
			}
		}
	}
}
