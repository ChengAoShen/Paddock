package session

import (
	"context"
	"errors"
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func rewindStats(added, deleted int) string {
	return fmt.Sprintf("+%d / −%d", added, deleted)
}

// openRewind asks before the files go back to checkpoint n, showing what
// would change.
func (cv *convo) openRewind(n int) {
	d, app := cv.d(), cv.app
	api, _ := app.Backend().Source().(client.SessionAPI)
	fresh, restoring := ui.NewSignal(false), ui.NewSignal(false)
	app.OpenDialog(func(open *ui.Signal[bool]) {
		look := nui.Load(app, fmt.Sprintf("session:%s:restore:%d", cv.id, n), func(ctx context.Context, _ client.Source) (*client.RewindPreview, error) {
			if api == nil {
				return nil, nil
			}
			pre, err := api.PreviewRestore(ctx, cv.id, n)
			if errors.Is(err, client.ErrUnsupported) || errors.Is(err, client.ErrOldHub) {
				return nil, nil
			}
			return pre, err
		})
		ok := func() bool { g := look.Get(); return g.Ready && g.Err == nil }
		nui.Modal(open, nui.T("Restore checkpoint {0}", n), 660, func(func()) {
			ui.Show(look.Ready, func() {
				nui.LoadedView(look, func() {
					ui.DynamicOn(look.Value, func(pre *client.RewindPreview) { rewindPreview(pre, nui.RoleName(d.Agent), n) })
				})
			}, func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(14), s.Height(14))
					nui.Faint(nui.T("Loading rewind preview…"))
				})
			})
			if _, team := app.Backend().Source().(client.TeamAPI); team {
				ui.Show(ok, func() {
					nui.CheckRow(fresh.Get, nui.T("Also start a fresh session (clear agent context)"), fresh.Set).Disabled(restoring)
				})
			}
		}, nui.DialogFoot(nui.T("Restore"), nui.BtnDestroy, func() bool { return !ok() || restoring.Get() }, func() {
			restoring.Set(true)
			var next string
			again := fresh.Peek()
			app.DoErr(func(ctx context.Context, src client.Source) error {
				if err := src.Restore(ctx, cv.id, n); err != nil {
					return err
				}
				if team, ok := src.(client.TeamAPI); again && ok {
					var err error
					next, err = team.Handoff(ctx, cv.id, client.HandoffInput{Agent: d.Agent.Program, Model: d.Agent.Model, How: "fresh"})
					return err
				}
				return nil
			}, func(err error) {
				restoring.Set(false)
				if err != nil {
					return
				}
				follow := open.Peek() && app.Router.Path() == "/session/"+cv.id
				open.Set(false)
				if next == "" {
					cv.reload()
					return
				}
				app.Toast(nui.T("Restored and started a fresh session"))
				if follow {
					cv.p.Go("/session/" + next)
				}
			})
		}))
	})
}

// rewindPreview is what going back to checkpoint n would change; nil from a
// Hub that cannot say.
func rewindPreview(pre *client.RewindPreview, name string, n int) {
	if pre == nil {
		ui.Text(nui.T("Put {0}'s files back to checkpoint {1}? Later changes stay in the history.", name, n))
		nui.Faint(nui.T("Rewind preview requires a newer Hub."))
		return
	}
	ui.Text(pre.Summary)
	nui.Faint(nui.T("{0} files", len(pre.Files)) + "  " + rewindStats(pre.TotalAdded, pre.TotalDeleted))
	for _, file := range pre.Files {
		stats := rewindStats(file.Added, file.Deleted)
		if file.Binary {
			stats = nui.T("Binary")
		}
		ui.Row().Style(s.Gap(8)).Children(func() {
			nui.Faint(file.Status)
			ui.Text(file.Path).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.Grow(1), s.MinWidth(0))
			nui.Faint(stats)
		})
	}
	if pre.Patch != "" {
		nui.Scroll().Style(s.MaxHeight(260)).Children(func() { ui.Text(pre.Patch).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm)) })
	}
	if pre.Truncated {
		nui.Faint(nui.T("Diff preview is truncated."))
	}
}
