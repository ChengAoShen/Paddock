package session

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Under a finished turn's answer, one line of the files the turn changed,
// each with its lines added and removed; a click shows the file's diff in
// Changes (changes.go); "Review" at its end has them reviewed (review.go).

// fileSum is what a turn changed in one file.
type fileSum struct {
	path     string
	add, del int
}

// turnFiles are, for each finished turn with an answer, the files its
// steps changed, by the index of that answer. The turn running has none.
func turnFiles(items []client.Item, busy bool) map[int][]fileSum {
	out := map[int][]fileSum{}
	head := -1
	flush := func(end int) {
		if head < 0 {
			return
		}
		answer := -1
		for i := end - 1; i > head; i-- {
			if items[i].Kind == "agent" && items[i].Text != "" {
				answer = i
				break
			}
		}
		if answer < 0 {
			return
		}
		var sums []fileSum
		at := map[string]int{}
		for i := head + 1; i < end; i++ {
			tc := items[i].Tool
			if items[i].Kind != "tool" || tc == nil || !edits(tc) || tc.Status == "failed" {
				continue
			}
			path := diffPath(tc)
			if path == "" {
				continue
			}
			j, ok := at[path]
			if !ok {
				j = len(sums)
				at[path] = j
				sums = append(sums, fileSum{path: path})
			}
			for _, l := range strings.Split(tc.Diff, "\n") {
				switch {
				case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"):
				case strings.HasPrefix(l, "+"):
					sums[j].add++
				case strings.HasPrefix(l, "-"):
					sums[j].del++
				}
			}
		}
		if len(sums) > 0 {
			out[answer] = sums
		}
	}
	for i := range items {
		if it := &items[i]; it.Kind == "user" && !it.Steered {
			flush(i)
			head = i
		}
	}
	if !busy {
		flush(len(items))
	}
	return out
}

// diffPath is the file a step changed: its first place, else its diff's.
func diffPath(tc *client.ToolCall) string {
	if len(tc.Locations) > 0 {
		return tc.Locations[0]
	}
	for _, l := range strings.Split(tc.Diff, "\n") {
		if p, ok := strings.CutPrefix(l, "+++ "); ok && p != "/dev/null" {
			return strings.TrimPrefix(p, "b/")
		}
	}
	return ""
}

// maxTurnFiles is how many files the line names; the rest are counted.
const maxTurnFiles = 4

// turnFilesLine is the line of the files a turn changed.
func turnFilesLine(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace, sums []fileSum) {
	k := nui.Tok(c)
	ui.Row(c).Gap(6).Wrap().GapY(4).AlignItems(ui.Center).Children(func() {
		if len(sums) == 1 {
			nui.Faint(c, nui.T("Changed 1 file"))
		} else {
			nui.Faint(c, nui.T("Changed {0} files", len(sums)))
		}
		for i, f := range sums {
			if i == maxTurnFiles {
				nui.Faint(c, nui.T("+{0} more files", len(sums)-maxTurnFiles))
				break
			}
			path := f.path
			b := kit.Well(c, ui.ButtonBase(c.Key(path)).Height(22).Padding(0, 7).Gap(5), 6).MinWidth(0).
				Label(nui.T("Changes in {0}", path)).Tooltip(nui.T("Show in Changes") + " · " + relPath(st.dir, []string{path}))
			if b.Hovered() {
				b.Background(k.Hover)
			}
			if b.Clicked() {
				openInChanges(p, st, path)
			}
			b.Children(func() {
				ui.Text(c, filepath.Base(path)).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Shrink(1)
				if f.add > 0 {
					ui.Text(c, fmt.Sprintf("+%d", f.add)).FontSize(nui.FSXs).TextColor(k.GreenFG).Shrink(0)
				}
				if f.del > 0 {
					ui.Text(c, fmt.Sprintf("−%d", f.del)).FontSize(nui.FSXs).TextColor(k.RedFG).Shrink(0)
				}
			})
		}
		reviewButton(c, p, st, d, w) // review.go
	})
}
