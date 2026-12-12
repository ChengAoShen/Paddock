package session

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

type rewindState struct {
	open, loading, restoring bool
	freshSession             bool
	preview                  *client.RewindPreview
	err                      error
	cancel                   context.CancelFunc
	checkpoint               int
}

func openRewind(p *nui.Page, d *client.SessionDetail, n int) {
	id := d.Agent.ID
	states := pageStateOf(p.App).rewinds
	if prev := states[id]; prev != nil && prev.cancel != nil {
		prev.cancel()
	}
	dialog := &rewindState{open: true, loading: true, checkpoint: n}
	states[id] = dialog
	api, ok := p.App.Backend().Source().(client.SessionAPI)
	if !ok {
		dialog.loading = false
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	dialog.cancel = cancel
	go func() {
		defer cancel()
		preview, err := api.PreviewRestore(ctx, id, n)
		p.App.Update(func() {
			if dialog.open {
				dialog.loading = false
				dialog.preview = preview
				if !errors.Is(err, client.ErrUnsupported) && !errors.Is(err, client.ErrOldHub) {
					dialog.err = err
				}
			}
		})
	}()
}

func rewindDialog(c *ui.Context, p *nui.Page, d *client.SessionDetail) {
	id := d.Agent.ID
	dialog := pageStateOf(p.App).rewinds[id]
	if dialog == nil || !dialog.open {
		return
	}
	nui.Modal(c, &dialog.open, nui.T("Restore checkpoint {0}", dialog.checkpoint), 660, func() {
		switch {
		case dialog.loading:
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(14, 14)
				nui.Faint(c, nui.T("Loading rewind preview…"))
			})
		case dialog.err != nil:
			nui.ErrorText(c, nui.ErrText(dialog.err))
		case dialog.preview == nil:
			ui.Text(c, nui.T("Put {0}'s files back to checkpoint {1}? Later changes stay in the history.", nui.RoleName(d.Agent), dialog.checkpoint)).Wrap()
			nui.Faint(c, nui.T("Rewind preview requires a newer Hub."))
		default:
			preview := dialog.preview
			ui.Text(c, preview.Summary).Wrap()
			nui.Faint(c, nui.T("{0} files", len(preview.Files))+"  "+rewindStats(preview.TotalAdded, preview.TotalDeleted))
			for _, file := range preview.Files {
				stats := rewindStats(file.Added, file.Deleted)
				if file.Binary {
					stats = nui.T("Binary")
				}
				ui.Row(c).Gap(8).Children(func() {
					nui.Faint(c, file.Status)
					ui.Text(c, file.Path).Font(nui.Mono).FontSize(nui.FSSm).Grow(1).MinWidth(0).Wrap()
					nui.Faint(c, stats)
				})
			}
			if preview.Patch != "" {
				nui.Scroll(c).MaxHeight(260).Children(func() {
					ui.Text(c, preview.Patch).Font(nui.Mono).FontSize(nui.FSSm).Wrap()
				})
			}
			if preview.Truncated {
				nui.Faint(c, nui.T("Diff preview is truncated."))
			}
		}
		if _, hasTeam := p.App.Backend().Source().(client.TeamAPI); hasTeam && !dialog.loading && dialog.err == nil {
			nui.CheckBox(c.Key("fresh-session"), &dialog.freshSession, nui.T("Also start a fresh session (clear agent context)")).Disabled(dialog.restoring)
		}
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			dialog.open = false
		}
		ui.Spacer(c)
		if nui.Btn(c, nui.T("Restore"), "restore", nui.BtnPrimary, nui.BtnMd).Disabled(dialog.loading || dialog.err != nil || dialog.restoring).Clicked() {
			dialog.restoring = true
			fresh := dialog.freshSession
			var nextID string
			p.App.DoErr(func(ctx context.Context, s client.Source) error {
				if err := s.Restore(ctx, id, dialog.checkpoint); err != nil {
					return err
				}
				if fresh {
					if team, ok := s.(client.TeamAPI); ok {
						nid, err := team.Handoff(ctx, id, client.HandoffInput{
							Agent: d.Agent.Program,
							Model: d.Agent.Model,
							How:   "fresh",
						})
						if err != nil {
							return err
						}
						nextID = nid
					}
				}
				return nil
			}, func(err error) {
				dialog.restoring = false
				if err == nil {
					follow := dialog.open && pageStateOf(p.App).rewinds[id] == dialog && p.App.Router.Path() == "/session/"+id
					dialog.open = false
					if nextID != "" {
						p.App.Toast(nui.T("Restored and started a fresh session"))
						if follow {
							p.Go("/session/" + nextID)
						}
						return
					}
					p.App.Reload("session:" + id)
				}
			})
		}
	})
	if !dialog.open && dialog.cancel != nil {
		dialog.cancel()
	}
}

func rewindStats(added, deleted int) string {
	return fmt.Sprintf("+%d / −%d", added, deleted)
}
