package session

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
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

// turnFiles are, for each finished turn with an answer whose steps changed
// files, the turn's items by the index of that answer. The turn running has
// none.
func turnFiles(items []client.Item, busy bool) map[int]span {
	out := map[int]span{}
	head, answer, changed := -1, -1, false
	flush := func(end int) {
		if head >= 0 && answer >= 0 && changed {
			out[answer] = span{head + 1, end}
		}
	}
	for i := range items {
		it := &items[i]
		switch {
		case it.Kind == "user" && !it.Steered:
			flush(i)
			head, answer, changed = i, -1, false
		case it.Kind == "agent" && it.Text != "":
			answer = i
		case !changed:
			changed = changedPath(it) != ""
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

// changedPath is the file an item's step changed; "" for any other item.
func changedPath(it *client.Item) string {
	if tc := it.Tool; it.Kind == "tool" && tc != nil && edits(tc) && tc.Status != "failed" {
		return diffPath(tc)
	}
	return ""
}

// fileSums are the files the steps among items changed, in order, each with
// its lines added and removed.
func fileSums(items []client.Item) []fileSum {
	var sums []fileSum
	at := map[string]int{}
	for i := range items {
		path := changedPath(&items[i])
		if path == "" {
			continue
		}
		j, ok := at[path]
		if !ok {
			j = len(sums)
			at[path] = j
			sums = append(sums, fileSum{path: path})
		}
		for _, l := range strings.Split(items[i].Tool.Diff, "\n") {
			switch {
			case strings.HasPrefix(l, "+++"), strings.HasPrefix(l, "---"):
			case strings.HasPrefix(l, "+"):
				sums[j].add++
			case strings.HasPrefix(l, "-"):
				sums[j].del++
			}
		}
	}
	return sums
}

// turnFilesLine is the line of the files a turn changed.
func (cv *convo) turnFilesLine(key string) {
	k := nui.Tok()
	var last []fileSum
	sums := ui.NewMemoFunc(func() []fileSum {
		t := cv.tl.Get()
		if sp, ok := t.files[key]; ok {
			last = fileSums(t.items[sp.from:sp.to])
		}
		return last
	}, slices.Equal[[]fileSum])
	ui.Row().Style(s.Gap(6), s.Wrap(true), s.GapY(4), s.Align(s.Center)).Children(func() {
		nui.Faint(func() string {
			if n := len(sums.Get()); n != 1 {
				return nui.T("Changed {0} files", n)
			}
			return nui.T("Changed 1 file")
		})
		ui.For(func() []fileSum { l := sums.Get(); return l[:min(len(l), maxTurnFiles)] }, func(f fileSum) string { return f.path }, func(f fileSum) {
			kit.Well(ui.ButtonBase().Style(s.Height(22), s.Padding(0, 7), s.Gap(5)), 6).Style(s.MinWidth(0), s.Hover(s.Background(k.Hover))).
				Label(nui.T("Changes in {0}", f.path)).Tooltip(func() string { return nui.T("Show in Changes") + " · " + relPath(cv.dir(), []string{f.path}) }).
				OnClick(func() { cv.openInChanges(f.path) }).Children(func() {
				ui.Text(filepath.Base(f.path)).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.Text2), s.SingleLine(true), s.Shrink(1))
				addDel(f.add, f.del)
			})
		})
		ui.Show(func() bool { return len(sums.Get()) > maxTurnFiles }, func() {
			nui.Faint(func() string { return nui.T("+{0} more files", len(sums.Get())-maxTurnFiles) })
		})
		cv.reviewButton() // review.go
	})
}

// addDel is "+12 −3", what is not 0 of it.
func addDel(add, del int) {
	k := nui.Tok()
	if add > 0 {
		ui.Text(fmt.Sprintf("+%d", add)).Style(s.FontSize(nui.FSXs), s.TextColor(k.GreenFG), s.NoShrink(true))
	}
	if del > 0 {
		ui.Text(fmt.Sprintf("−%d", del)).Style(s.FontSize(nui.FSXs), s.TextColor(k.RedFG), s.NoShrink(true))
	}
}
