package session

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/approvals"
)

// changesState is the changes panel's: the checkpoint whose diff shows.
type changesState struct {
	diffOf int // checkpoint n, 0 for none
}

// changes is the worktree's changed files and its checkpoints (session.tsx
// Changes): a checkpoint shows its diff to now (Paddock.Diff) and can be
// restored.
func changes(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	k := nui.Tok(c)
	added, removed := 0, 0
	for _, f := range d.Files {
		added += f.Added
		removed += f.Removed
	}
	ui.Column(c).Padding(14, 14, 20, 14).Children(func() {
		ui.Row(c).Margin(4, 0, 8, 0).Children(func() {
			ui.Text(c, nui.T("Changed files")).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text).Grow(1)
			if len(d.Files) > 0 {
				ui.Text(c, fmt.Sprintf("+%d", added)).FontSize(nui.FSXs).TextColor(k.Green)
				ui.Text(c, fmt.Sprintf(" −%d", removed)).FontSize(nui.FSXs).TextColor(k.Red)
			}
		})
		if len(d.Files) == 0 {
			ui.Text(c, nui.T("No changes in this worktree yet.")).FontSize(nui.FSSm).TextColor(k.Text3)
		} else {
			nui.CardList(c, func() {
				for _, f := range d.Files {
					ui.Row(c.Key(f.Path)).MinHeight(30).Padding(4, 12).Gap(6).Children(func() {
						ui.Text(c, f.Path).Font(nui.Mono).FontSize(11.5).TextColor(k.Text).SingleLine().TruncateStart().Grow(1).Shrink(1).Tooltip(f.Path)
						ui.Text(c, fmt.Sprintf("+%d", f.Added)).FontSize(nui.FSXs).TextColor(k.Green)
						ui.Text(c, fmt.Sprintf("−%d", f.Removed)).FontSize(nui.FSXs).TextColor(k.Red)
					})
				}
			})
		}
		ui.Row(c).Margin(18, 0, 8, 0).Children(func() {
			ui.Text(c, nui.T("Checkpoints")).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text).Grow(1)
		})
		if len(d.Checkpoints) == 0 {
			ui.Text(c, nui.T("The worktree is checkpointed before every turn.")).FontSize(nui.FSSm).TextColor(k.Text3)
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
				ask(st, nui.T("Put {0}'s worktree back to checkpoint {1}? Later changes are kept in the checkpoint history.", nui.RoleName(d.Agent), n), nui.T("Restore"), func() {
					p.App.Do(func(ctx context.Context, s client.Source) error { return s.Restore(ctx, id, n) },
						func() { p.App.Reload("session:" + id) })
				})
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
				nui.Faint(c, nui.T("No changes in this worktree yet."))
			default:
				approvals.Diff(c, diff.Value, 200)
			}
		})
	}
}
