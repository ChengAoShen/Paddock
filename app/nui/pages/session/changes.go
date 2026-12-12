package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/approvals"
	"paddock/app/nui/pages/deliverables"
)

// changesState is the changes panel's: the checkpoint whose diff shows,
// and the file whose diff shows.
type changesState struct {
	diffOf int    // checkpoint n, 0 for none
	file   string // a changed file's path, "" for none
}

// openInChanges shows a file's diff in the Changes panel (the page's tab on
// a phone, the panel or its drawer on a desktop).
func openInChanges(p *nui.Page, st *state, path string) {
	st.chg.file = path
	if p.Phone {
		st.phoneTab = "changes"
	} else {
		pageStateOf(p.App).side, pageStateOf(p.App).sideFile = true, ""
	}
}

// toggleChanges is the header's Changes button: it opens the panel, shuts
// it, or (a deliverable in it) shows the changes in its place.
func toggleChanges(a *nui.App) {
	if pageStateOf(a).side && pageStateOf(a).sideFile != "" {
		pageStateOf(a).sideFile = ""
		return
	}
	pageStateOf(a).side = !pageStateOf(a).side
}

// openDeliverableBeside shows a deliverable of the conversation in the side
// panel, in the deliverables viewer.
func openDeliverableBeside(p *nui.Page, id string) {
	pageStateOf(p.App).side, pageStateOf(p.App).sideFile = true, id
}

// sideBody is the side panel's body: the deliverable opened from the
// conversation, else the changes.
func sideBody(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	if pageStateOf(p.App).sideFile != "" && w != nil {
		for _, dl := range w.Deliverables {
			if dl.ID != pageStateOf(p.App).sideFile {
				continue
			}
			ui.Column(c.Key("dlv:" + dl.ID)).Grow(1).MinHeight(0).Children(func() {
				deliverables.Panel(c, p, dl, func() { closeSide(p.App) }, func() {
					if deliverables.InBrowserKind(dl) && nui.IconBtn(c, "globe", nui.T("Open in browser"), 12).Clicked() {
						deliverables.OpenInBrowser(c, p, w, dl)
					}
					if nui.IconBtn(c, "photo.on.rectangle", nui.T("Open in Deliverables"), 12).Clicked() {
						closeSide(p.App)
						p.Go("/deliverables/" + dl.ID)
					}
				})
			})
			return
		}
	}
	nui.Scroll(c).Grow(1).Children(func() { changes(c, p, st, d) })
}

// changes is the worktree's changed files and its checkpoints (session.tsx
// Changes): a checkpoint shows its diff to now (Paddock.Diff) and can be
// restored.
func changes(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	rewindDialog(c, p, d)
	k := nui.Tok(c)
	added, removed := 0, 0
	for _, f := range d.Files {
		added += f.Added
		removed += f.Removed
	}
	ui.Column(c).Padding(14, 14, 20, 14).Children(func() {
		ui.Row(c).Margin(4, 0, 8, 0).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, nui.T("Changed files")).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text).Grow(1)
			if len(d.Files) > 0 {
				ui.Text(c, fmt.Sprintf("+%d", added)).FontSize(nui.FSXs).TextColor(k.Green)
				ui.Text(c, fmt.Sprintf(" −%d", removed)).FontSize(nui.FSXs).TextColor(k.Red)
			}
			reviewButton(c, p, st, d, p.Workspace()) // review.go
			if !p.Phone {
				if nui.IconBtn(c.Key("close-side"), "xmark", nui.T("Close"), 12).Clicked() {
					closeSide(p.App)
				}
			}
		})
		contextCard(c.Key("context-cache").Key(d.Agent.ID), d)
		deliverables.AnnotationBar(c, p, "session:"+d.Agent.ID, d.Agent.ID, false)
		if len(d.Files) == 0 {
			ui.Text(c, nui.T("No changes yet.")).FontSize(nui.FSSm).TextColor(k.Text3)
		} else {
			nui.CardList(c, func() {
				for _, f := range d.Files {
					open := samePath(st.chg.file, f.Path)
					ui.Column(c.Key(f.Path)).Children(func() {
						row := ui.ButtonBase(c).MinHeight(30).Padding(4, 12).Gap(6).Justify(ui.Start).Expanded(open).Label(f.Path)
						if open {
							row.Background(k.AccentSoft)
						} else if row.Hovered() {
							row.Background(k.Hover)
						}
						if row.Clicked() {
							if open {
								st.chg.file = ""
							} else {
								st.chg.file = f.Path
							}
						}
						row.Children(func() {
							ui.Text(c, f.Path).Font(nui.Mono).FontSize(11.5).TextColor(k.Text).SingleLine().TruncateStart().Grow(1).Shrink(1).Tooltip(f.Path)
							ui.Text(c, fmt.Sprintf("+%d", f.Added)).FontSize(nui.FSXs).TextColor(k.Green)
							ui.Text(c, fmt.Sprintf("−%d", f.Removed)).FontSize(nui.FSXs).TextColor(k.Red)
						})
						if open {
							ui.Column(c).Padding(4, 12, 10, 12).Children(func() { fileDiff(c, p, st, d, f.Path) })
						}
					})
				}
			})
		}
		// A file said by a tool card that the changes do not list (it was
		// changed and changed back, say) shows its own diff.
		if f := st.chg.file; f != "" && !hasFile(d.Files, f) {
			ui.Row(c).Margin(10, 0, 4, 0).Gap(6).Children(func() {
				ui.Text(c, f).Font(nui.Mono).FontSize(11.5).TextColor(k.Text).SingleLine().TruncateStart().Grow(1).Shrink(1).Tooltip(f)
				if nui.IconBtn(c, "xmark", nui.T("Hide diff"), 12).Clicked() {
					st.chg.file = ""
				}
			})
			fileDiff(c, p, st, d, f)
		}
		ui.Row(c).Margin(18, 0, 8, 0).Children(func() {
			ui.Text(c, nui.T("Checkpoints")).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text).Grow(1)
		})
		if len(d.Checkpoints) == 0 {
			ui.Text(c, nui.T("A checkpoint is saved before every turn.")).FontSize(nui.FSSm).TextColor(k.Text3)
			return
		}
		ui.Column(c).Gap(4).Children(func() {
			for i := len(d.Checkpoints) - 1; i >= 0; i-- {
				checkpoint(c.Key(d.Checkpoints[i].N), p, st, d, d.Checkpoints[i])
			}
		})
	})
}

func checkpoint(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, cp client.Checkpoint) {
	k := nui.Tok(c)
	id, n := d.Agent.ID, cp.N
	nui.Card(c).Padding(10, 12).Gap(6).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			ui.Text(c, fmt.Sprintf("#%d", n)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
			ui.Text(c, cp.Message).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Grow(1).Shrink(1)
			nui.Faint(c, nui.Ago(cp.Time))
		})
		ui.Row(c).Gap(6).Children(func() {
			if len(cp.Commit) >= 7 {
				ui.Text(c, cp.Commit[:7]).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3)
			}
			ui.Spacer(c)
			label := nui.T("Diff to now")
			if st.chg.diffOf == n {
				label = nui.T("Hide diff")
			}
			if nui.Btn(c, label, "", nui.BtnDefault, nui.BtnSm).Clicked() {
				if st.chg.diffOf == n {
					st.chg.diffOf = 0
				} else {
					st.chg.diffOf = n
				}
			}
			if nui.Btn(c, nui.T("Restore"), "restore", nui.BtnDefault, nui.BtnSm).Clicked() {
				openRewind(p, d, n)
			}
		})
	})
	if st.chg.diffOf == n {
		diff := nui.Load(p.App, fmt.Sprintf("session:%s:diff:%d", id, n), func(ctx context.Context, s client.Source) (string, error) {
			return s.Diff(ctx, id, n)
		})
		ui.Column(c).MarginTop(6).Children(func() {
			switch {
			case !diff.Ready:
				ui.Spinner(c).Size(14, 14)
			case diff.Err != nil:
				nui.ErrorText(c, nui.ErrText(diff.Err))
			case diff.Value == "":
				nui.Faint(c, nui.T("No changes yet."))
			default:
				deliverables.AnnotationPanel(c.Key("checkpoint-annotations"), p, "session:"+id, diff.Value, "")
				approvals.Diff(c, diff.Value, 200)
			}
		})
	}
}

// fileDiff is one file's diff against where the session began: the diff
// from its first checkpoint to now (Paddock.Diff), the file's part of it;
// failing that, what the tool calls in the conversation changed in it.
func fileDiff(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, path string) {
	id, n := d.Agent.ID, 0
	if len(d.Checkpoints) > 0 {
		n = d.Checkpoints[0].N
	}
	var text string
	if n > 0 {
		all := nui.Load(p.App, fmt.Sprintf("session:%s:diff:%d", id, n), func(ctx context.Context, s client.Source) (string, error) {
			return s.Diff(ctx, id, n)
		})
		switch {
		case !all.Ready:
			ui.Spinner(c).Size(14, 14)
			return
		case all.Err != nil:
			nui.ErrorText(c, nui.ErrText(all.Err))
			return
		}
		text = patchOf(all.Value, path)
	}
	if text == "" {
		text = toolPatch(append(append([]client.Item(nil), st.earlier...), d.Items...), path)
	}
	if text == "" {
		nui.Faint(c, nui.T("No diff for this file."))
		return
	}
	deliverables.AnnotationPanel(c.Key("file-annotations:"+path), p, "session:"+id, text, path)
	diffBlock(c, p, st, "file\x00"+path, text, path)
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
