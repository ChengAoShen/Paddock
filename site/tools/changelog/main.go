// Command changelog makes the docs' Changelog page (site/docs-src/{en,zh}/
// changelog.md) from the release notes, newest first. The notes are kept
// outside git (release/notes/notes-<version>.md); their English part is
// used in both languages. Run it from the repository's root when a
// release's notes are written, then docgen:
//
//	go run ./site/tools/changelog -notes release/notes && go run ./site/tools/docgen
//
// A version's date is its tag's (none before it is tagged).
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

var reNotes = regexp.MustCompile(`^notes-(\d+)\.(\d+)\.(\d+)\.md$`)

type release struct {
	version string
	num     [3]int
	text    string
}

func main() {
	dir := flag.String("notes", filepath.Join("release", "notes"), "the folder of notes-<version>.md")
	flag.Parse()
	rs, err := read(*dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "changelog:", err)
		os.Exit(1)
	}
	for _, l := range []struct{ id, head string }{
		{"en", "# Changelog\n\nWhat changed in each release of Paddock, newest first. Downloads are on [GitHub Releases](https://github.com/ChengAoShen/Paddock/releases).\n"},
		{"zh", "# 更新日志\n\nPaddock 每个版本的变化，最新的在前。更新说明只有英文。下载见 [GitHub Releases](https://github.com/ChengAoShen/Paddock/releases)。\n"},
	} {
		path := filepath.Join("site", "docs-src", l.id, "changelog.md")
		if err := os.WriteFile(path, []byte(page(l.head, rs)), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "changelog:", err)
			os.Exit(1)
		}
	}
	fmt.Printf("changelog: %d releases\n", len(rs))
}

// read gives the notes of every release, newest first.
func read(dir string) ([]release, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var rs []release
	for _, e := range ents {
		m := reNotes.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		r := release{version: m[1] + "." + m[2] + "." + m[3], text: string(b)}
		for i := range 3 {
			r.num[i], _ = strconv.Atoi(m[i+1])
		}
		rs = append(rs, r)
	}
	sort.Slice(rs, func(i, j int) bool {
		a, b := rs[i].num, rs[j].num
		for k := range 3 {
			if a[k] != b[k] {
				return a[k] > b[k]
			}
		}
		return false
	})
	return rs, nil
}

// page is the Markdown of the whole page: each release a ## heading, its
// sections ### headings with ids of their own.
func page(head string, rs []release) string {
	var b strings.Builder
	b.WriteString(head)
	for _, r := range rs {
		id := "v" + strings.ReplaceAll(r.version, ".", "-")
		fmt.Fprintf(&b, "\n## %s {#%s}\n\n", r.version, id)
		if d := tagDate(r.version); d != "" {
			fmt.Fprintf(&b, "*%s*\n\n", d)
		}
		used := map[string]int{}
		for _, line := range english(r.text) {
			if h, ok := strings.CutPrefix(line, "## "); ok {
				s := slug(h)
				used[s]++
				if used[s] > 1 {
					s += "-" + strconv.Itoa(used[s])
				}
				fmt.Fprintf(&b, "### %s {#%s-%s}\n", h, id, s)
				continue
			}
			b.WriteString(line + "\n")
		}
	}
	return b.String()
}

// english is the notes' English part, without the download line: the
// notes of 0.0.6 and 0.0.7 have a Chinese part after a --- line.
//
// Since 0.0.21 the notes have both parts under "## 中文" and "## English"
// headings, each with ### sections: the English part is taken, its sections
// made ## as the older notes have them.
func english(text string) []string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if i := slices.IndexFunc(lines, func(l string) bool { return strings.TrimSpace(l) == "## English" }); i >= 0 {
		var out []string
		for _, line := range lines[i+1:] {
			if h, ok := strings.CutPrefix(line, "### "); ok {
				line = "## " + h
			}
			if !strings.HasPrefix(line, "**Download") {
				out = append(out, strings.TrimRight(line, " \t"))
			}
		}
		return trimBlank(out)
	}
	var out []string
	for _, line := range lines {
		if strings.TrimSpace(line) == "---" {
			break
		}
		if strings.HasPrefix(line, "**Download") {
			continue
		}
		out = append(out, strings.TrimRight(line, " \t"))
	}
	return trimBlank(out)
}

func trimBlank(out []string) []string {
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// tagDate is the date of the tag v<version>, "" while there is none.
func tagDate(version string) string {
	out, err := exec.Command("git", "log", "-1", "--format=%cs", "v"+version, "--").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
