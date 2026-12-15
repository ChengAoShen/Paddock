package team

import (
	"sort"
	"strings"
)

// FileChange is one file a diff changed (a split line, a report).
type FileChange struct {
	Path    string `json:"path"`
	Added   int    `json:"added"`
	Removed int    `json:"removed"`
}

// DiffStat counts a git diff's changed lines per file.
func DiffStat(d string) []FileChange {
	var out []FileChange
	for path, chunk := range SplitDiff(d) {
		fc := FileChange{Path: path}
		for _, line := range strings.Split(chunk, "\n") {
			switch {
			case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"):
			case strings.HasPrefix(line, "+"):
				fc.Added++
			case strings.HasPrefix(line, "-"):
				fc.Removed++
			}
		}
		out = append(out, fc)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// SplitDiff cuts a git diff into its files.
func SplitDiff(d string) map[string]string {
	out := map[string]string{}
	var cur string
	var b strings.Builder
	flush := func() {
		if cur != "" {
			out[cur] = b.String()
		}
		b.Reset()
	}
	for _, line := range strings.SplitAfter(d, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			flush()
			cur = ""
			if i := strings.LastIndex(line, " b/"); i > 0 {
				cur = strings.TrimSpace(line[i+3:])
			}
		}
		b.WriteString(line)
	}
	flush()
	return out
}
