package session

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/deliverview"
	"paddock/app/nui/kit/approvals"
)

// changesState is the changes panel's: the checkpoint whose diff shows, and
// the file whose diff shows.
type changesState struct {
	diffOf *ui.Signal[int]    // checkpoint n, 0 for none
	file   *ui.Signal[string] // a changed file's path, "" for none
}

func hasFile(files []client.ChangedFile, path string) bool {
	for _, f := range files {
		if samePath(path, f.Path) {
			return true
		}
	}
	return false
}

// samePath: two paths of one file, one perhaps relative to the worktree
// and the other not.
func samePath(a, b string) bool {
	a, b = strings.TrimPrefix(a, "/"), strings.TrimPrefix(b, "/")
	if a == "" || b == "" {
		return false
	}
	return a == b || strings.HasSuffix(a, "/"+b) || strings.HasSuffix(b, "/"+a)
}

// patchOf is the part of a unified diff that is path's: the sections of
// git's ("diff --git a/x b/x") or of bare "--- / +++" headers.
func patchOf(patch, path string) string {
	var out, cur []string
	curPath, plus := "", false
	flush := func() {
		if len(cur) > 0 && samePath(curPath, path) {
			out = append(out, cur...)
		}
		cur, curPath, plus = nil, "", false
	}
	lines := strings.Split(patch, "\n")
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			flush()
			if j := strings.LastIndex(l, " b/"); j >= 0 {
				curPath = l[j+3:]
			}
		case strings.HasPrefix(l, "--- ") && i+1 < len(lines) && strings.HasPrefix(lines[i+1], "+++ ") && (len(cur) == 0 || plus):
			flush()
		case strings.HasPrefix(l, "+++ "):
			plus = true
			if p := strings.TrimPrefix(l[4:], "b/"); p != "/dev/null" && curPath == "" {
				curPath = p
			}
		}
		cur = append(cur, l)
	}
	flush()
	if len(out) == 0 {
		return ""
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}

// toolPatch is what the tool calls of the conversation changed in a file,
// in order.
func toolPatch(items []client.Item, path string) string {
	var sb strings.Builder
	for i := range items {
		tc := items[i].Tool
		if tc == nil || tc.Diff == "" {
			continue
		}
		if p := patchOf(tc.Diff, path); strings.TrimSpace(p) != "" {
			sb.WriteString(p)
		}
	}
	return sb.String()
}

func newChanges() *changesState {
	return &changesState{diffOf: ui.NewSignal(0), file: ui.NewSignal("")}
}

// sideBody is the side panel's body: the deliverable opened from the
// conversation, else the changes.
func (cv *convo) sideBody() {
	p, app := cv.p, cv.app
	dlv := nui.Pick(p, func(w *client.Workspace) string {
		id := panelsOf(app).side.Get()
		if w != nil && slices.ContainsFunc(w.Deliverables, func(d client.Deliverable) bool { return d.ID == id }) {
			return id
		}
		return ""
	})
	ui.DynamicOn(dlv.Get, func(id string) {
		if id == "" {
			nui.Scroll().Style(s.Grow(1)).Children(cv.changes)
			return
		}
		ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			deliverview.Viewer(p, id, func() { closeSide(app) }, func(now func() client.Deliverable) {
				ui.Show(func() bool { return deliverview.InBrowserKind(now()) }, func() {
					nui.IconBtn("globe", nui.T("Open in browser"), 12).OnClick(func() { deliverview.OpenInBrowser(p, now()) })
				})
				nui.IconBtn("photo.on.rectangle", nui.T("Open in Deliverables"), 12).OnClick(func() {
					closeSide(app)
					p.Go("/deliverables/" + id)
				})
			})
		})
	})
}

// sum is "+12" or "−3" of a list of files.
func sum(add bool, n func() int) {
	k := nui.Tok()
	col, sign := k.Red, "−"
	if add {
		col, sign = k.Green, "+"
	}
	ui.Text(func() string { return sign + strconv.Itoa(n()) }).Style(s.FontSize(nui.FSXs), s.TextColor(col), s.NoShrink(true))
}

// changes is the worktree's changed files and its checkpoints (session.tsx
// Changes): a checkpoint shows its diff to now (Paddock.Diff) and can be
// restored.
func (cv *convo) changes() {
	k, chg, phone := nui.Tok(), cv.st.chg, cv.p.Phone
	files := readsList(cv, func(d *client.SessionDetail) []client.ChangedFile { return d.Files })
	total := func(of func(f client.ChangedFile) int) func() int {
		return func() int {
			n := 0
			for _, f := range files.Get() {
				n += of(f)
			}
			return n
		}
	}
	head := func(text string) ui.Element {
		return ui.Text(text).Style(s.FontSize(nui.FSH2), s.FontWeight(600), s.TextColor(k.Text), s.Grow(1))
	}
	none := func(text string) func() {
		return func() { ui.Text(text).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text3)) }
	}
	pad := s.Padding(14, 14, 20, 14)
	if phone { // its sheet has the room around it
		pad = s.Padding(0)
	}
	ui.Column().Style(pad).Children(func() {
		ui.Row().Style(s.Margin(4, 0, 8, 0), s.Gap(6), s.Align(s.Center)).Children(func() {
			head(nui.T("Changed files"))
			ui.Show(func() bool { return len(files.Get()) > 0 }, func() {
				sum(true, total(func(f client.ChangedFile) int { return f.Added }))
				sum(false, total(func(f client.ChangedFile) int { return f.Removed }))
			})
			cv.reviewButton() // review.go
			if !phone {
				nui.IconBtn("xmark", nui.T("Close"), 12).Key("close-side").OnClick(func() { closeSide(cv.app) })
			}
		})
		cv.contextCard()
		deliverview.AnnotationBar(cv.p, "session:"+cv.id, cv.id, false)
		ui.Show(func() bool { return len(files.Get()) == 0 }, none(nui.T("No changes yet.")), func() {
			nui.CardList(func() { ui.For(files, func(f client.ChangedFile) string { return f.Path }, cv.changedFile) })
		})
		// A file said by a tool card that the changes do not list (it was
		// changed and changed back, say) shows its own diff.
		ui.DynamicOn(func() string {
			if f := chg.file.Get(); !hasFile(files.Get(), f) {
				return f
			}
			return ""
		}, func(f string) {
			if f == "" {
				return
			}
			ui.Row().Style(s.Margin(10, 0, 4, 0), s.Gap(6)).Children(func() {
				ui.Text(f).Style(s.Font(nui.Mono), s.FontSize(11.5), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1)).TruncateStart().Tooltip(f)
				nui.IconBtn("xmark", nui.T("Hide diff"), 12).OnClick(func() { chg.file.Set("") })
			})
			cv.fileDiff(f)
		})
		ui.Row().Style(s.Margin(18, 0, 8, 0)).Children(func() { head(nui.T("Checkpoints")) })
		points := readsList(cv, func(d *client.SessionDetail) []client.Checkpoint {
			l := slices.Clone(d.Checkpoints)
			slices.Reverse(l)
			return l
		})
		ui.Show(func() bool { return len(points.Get()) == 0 }, none(nui.T("A checkpoint is saved before every turn.")), func() {
			ui.Column().Style(s.Gap(4)).Children(func() { ui.For(points, func(cp client.Checkpoint) int { return cp.N }, cv.checkpoint) })
		})
	})
}

// changedFile is a changed file: a click opens its diff under it.
func (cv *convo) changedFile(f client.ChangedFile) {
	k, file := nui.Tok(), cv.st.chg.file
	open := func() bool { return samePath(file.Get(), f.Path) }
	ui.Column().Children(func() {
		ui.ButtonBase().Style(s.MinHeight(rowHeight(cv.p, 30)), s.Padding(4, 12), s.Gap(6), s.Justify(s.Start), s.Hover(s.Background(k.Hover)), s.When(open, s.Background(k.AccentSoft), s.Hover(s.Background(k.AccentSoft)))).Expanded(open).Label(f.Path).
			OnClick(func() {
				if open() {
					file.Set("")
				} else {
					file.Set(f.Path)
				}
			}).Children(func() {
			ui.Text(f.Path).Style(s.Font(nui.Mono), s.FontSize(11.5), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1)).TruncateStart().Tooltip(f.Path)
			sum(true, func() int { return f.Added })
			sum(false, func() int { return f.Removed })
		})
		ui.Show(open, func() { ui.Column().Style(s.Padding(4, 12, 10, 12)).Children(func() { cv.fileDiff(f.Path) }) })
	})
}

// checkpoint is a snapshot of the files: its diff to now, and Restore.
func (cv *convo) checkpoint(cp client.Checkpoint) {
	k, n, of := nui.Tok(), cp.N, cv.st.chg.diffOf
	open := func() bool { return of.Get() == n }
	nui.Card().Style(s.Padding(10, 12), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Gap(6)).Children(func() {
			ui.Text(fmt.Sprintf("#%d", n)).Style(s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text))
			ui.Text(cp.Message).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1))
			nui.Faint(cv.p.Ago(cp.Time))
		})
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			if len(cp.Commit) >= 7 {
				ui.Text(cp.Commit[:7]).Style(s.Font(nui.Mono), s.FontSize(nui.FSXs), s.TextColor(k.Text3))
			}
			ui.Spacer()
			tall(cv.p, nui.Btn(func() string {
				if open() {
					return nui.T("Hide diff")
				}
				return nui.T("Diff to now")
			}, "", nui.BtnDefault, nui.BtnSm)).OnClick(func() {
				if open() {
					of.Set(0)
				} else {
					of.Set(n)
				}
			})
			tall(cv.p, nui.Btn(nui.T("Restore"), "restore", nui.BtnDefault, nui.BtnSm)).OnClick(func() { cv.openRewind(n) })
		})
	})
	ui.Show(open, func() {
		diff := cv.loadDiff(n)
		ui.Column().Style(s.Margin(6, 0, 0, 0)).Children(func() {
			cv.readDiff(diff, func(text string) {
				if text == "" {
					nui.Faint(nui.T("No changes yet."))
					return
				}
				deliverview.AnnotationPanel(cv.p, "session:"+cv.id, text, "")
				approvals.Diff(text, 200)
			})
		})
	})
}

// loadDiff is the diff from checkpoint n to now.
func (cv *convo) loadDiff(n int) *nui.Loaded[string] {
	return nui.Load(cv.p, fmt.Sprintf("session:%s:diff:%d", cv.id, n), func(ctx context.Context, src client.Source) (string, error) {
		return src.Diff(ctx, cv.id, n)
	})
}

// readDiff shows view of a diff once it is read, again as it changes.
func (cv *convo) readDiff(diff *nui.Loaded[string], view func(text string)) {
	type got struct {
		ready     bool
		text, err string
	}
	ui.DynamicOn(func() got {
		d := diff.Get()
		g := got{ready: d.Ready, text: d.Value}
		if d.Err != nil {
			g.err = nui.ErrText(d.Err)
		}
		return g
	}, func(g got) {
		switch {
		case !g.ready:
			ui.Spinner().Style(s.Width(14), s.Height(14))
		case g.err != "":
			nui.ErrorText(g.err)
		default:
			view(g.text)
		}
	})
}

// fileDiff is one file's diff against where the session began: the diff from
// its first checkpoint to now (Paddock.Diff), the file's part of it; failing
// that, what the tool calls in the conversation changed in it.
func (cv *convo) fileDiff(path string) {
	first := reads(cv, func(d *client.SessionDetail) int {
		if len(d.Checkpoints) > 0 {
			return d.Checkpoints[0].N
		}
		return 0
	})
	show := func(patch string) {
		text := ui.NewMemo(func() string {
			if t := patchOf(patch, path); t != "" {
				return t
			}
			return toolPatch(cv.tl.Get().all, path)
		})
		ui.Show(func() bool { return text.Get() == "" }, func() { nui.Faint(nui.T("No diff for this file.")) }, func() {
			ui.DynamicOn(text.Get, func(text string) { deliverview.AnnotationPanel(cv.p, "session:"+cv.id, text, path) })
			cv.diffBlock("file\x00"+path, text, ui.NewMemo(func() string { return path }))
		})
	}
	ui.DynamicOn(first.Get, func(n int) {
		if n == 0 {
			show("")
			return
		}
		cv.readDiff(cv.loadDiff(n), show)
	})
}
