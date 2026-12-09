package conversations

import (
	"context"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The import dialog: the conversations in the agents' own local histories
// (Claude Code's, Codex's…) that are not here yet, picked and imported as
// independent conversations.

type importState struct {
	open bool
	pick map[string]bool
	busy bool
	err  string
	gen  int // a new opening reads the histories again
	// quiet: opened by itself after setting up this machine; with
	// nothing to import it closes rather than greet a new person with an
	// empty sheet.
	quiet bool
}

var imp importState

func openImport(p *nui.Page, quiet bool) {
	imp = importState{open: true, pick: map[string]bool{}, gen: imp.gen + 1, quiet: quiet}
	p.App.Reload("convs:importable")
}

func importDialog(c *ui.Context, p *nui.Page) {
	if !imp.open {
		return
	}
	k := nui.Tok(c)
	w := p.Workspace()
	d := nui.Load(p.App, "convs:importable", func(ctx context.Context, s client.Source) ([]client.ImportCandidate, error) {
		cv, ok := s.(client.Conversations)
		if !ok {
			return nil, client.ErrUnsupported
		}
		return cv.Importable(ctx)
	})
	list := d.Value
	errText := imp.err
	if d.Ready && d.Err != nil && errText == "" {
		errText = nui.ErrText(d.Err)
		if strings.Contains(strings.ToLower(d.Err.Error()), "not supported") {
			errText = nui.T("This Hub cannot import conversations yet.")
		}
	}
	if imp.quiet && d.Ready && len(list) == 0 && errText == "" {
		imp.open = false
		return
	}
	n := 0
	for _, on := range imp.pick {
		if on {
			n++
		}
	}
	// A remote Hub reads its own machine's histories, not this computer's.
	where := ""
	if src := p.App.Backend().Source(); src != nil && src.Kind() == "hub" {
		name := ""
		if w != nil {
			name = w.Hub.Name
		}
		if name == "" {
			name = nui.T("the Hub")
		}
		where = nui.T("Conversations found on {0}", name)
	}
	nui.Modal(c, &imp.open, nui.T("Import external conversations"), 640, func() {
		if where != "" {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				nui.Icon(c, "circle.hexagongrid", 13).TextColor(k.Text3)
				nui.Faint(c, where)
			})
		}
		switch {
		case !d.Ready:
			nui.Faint(c, nui.T("Looking for conversations…"))
		case len(list) == 0 && errText == "":
			nui.Empty(c, nui.T("Nothing new to import"), func() { ui.Text(c, nui.T("Every conversation found is already here.")) })
		default:
			ui.Column(c).Gap(4).Children(func() {
				for _, cand := range list {
					cand := cand
					on := imp.pick[cand.ID]
					row := ui.ButtonBase(c.Key(cand.ID)).Padding(8, 10).Gap(10).Radius(nui.RTile).Justify(ui.Start).Border(1, k.Hairline)
					if on {
						row.Background(k.AccentSoft).BorderColor(k.AccentLine)
					} else if row.Hovered() {
						row.Background(k.Hover)
					}
					row.Children(func() {
						nui.SquareCheck(c, &on, cand.Title)
						nui.Mark(c, cand.Icon, cand.ProgramName, 26)
						ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
							ui.Text(c, cand.Title).FontWeight(600).TextColor(k.Text).SingleLine()
							meta := cand.ProgramName
							if cand.Model != "" {
								meta += " · " + cand.Model
							}
							if cand.Messages > 0 { // the Hub lists files, not their messages: none said is not "0 msgs"
								meta += " · " + nui.T("{0} msgs", cand.Messages)
							}
							meta += " · " + nui.Bytes(cand.Size) + " · " + nui.AgoText(cand.Updated)
							nui.Faint(c, meta).SingleLine()
							nui.Faint(c, cand.Path).Font(nui.Mono).SingleLine().Tooltip(cand.Path)
						})
						proj := ""
						if w != nil {
							for _, pr := range w.Projects {
								if pr.ID == cand.Project && cand.Project != "" {
									proj = pr.Name
								}
							}
						}
						if proj == "" {
							proj = nui.T("New project {0}", path.Base(cand.Dir))
						}
						ui.Row(c).Height(20).Padding(0, 7).Gap(4).Radius(nui.RTag).Background(k.Well).Shrink(0).MaxWidth(180).Tooltip(cand.Dir).Children(func() {
							nui.Icon(c, "folder", 11).TextColor(k.Text3)
							ui.Text(c, proj).FontSize(nui.FS2xs).TextColor(k.Text2).SingleLine()
						})
					})
					if row.Clicked() {
						on = !on
					}
					imp.pick[cand.ID] = on
				}
			})
		}
		if errText != "" {
			nui.ErrorText(c, errText)
		}
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			imp.open = false
		}
		if len(list) > 1 {
			label := nui.T("Select all")
			if n == len(list) {
				label = nui.T("Select none")
			}
			if nui.Btn(c, label, "", nui.BtnGhost, nui.BtnMd).Clicked() {
				all := n != len(list)
				for _, cand := range list {
					imp.pick[cand.ID] = all
				}
			}
		}
		ui.Spacer(c)
		label := nui.T("Import")
		if n > 0 {
			label = nui.T("Import {0}", n)
		}
		if nui.Btn(c, label, "", nui.BtnPrimary, nui.BtnMd).Disabled(imp.busy || n == 0).Clicked() && n > 0 {
			var ids []string
			for _, cand := range list {
				if imp.pick[cand.ID] {
					ids = append(ids, cand.ID)
				}
			}
			imp.busy, imp.err = true, ""
			gen := imp.gen
			var got []string
			var failed error
			p.App.Do(func(ctx context.Context, s client.Source) error {
				// The error shows in the dialog, not as a toast.
				cv, ok := s.(client.Conversations)
				if !ok {
					failed = client.ErrUnsupported
					return nil
				}
				got, failed = cv.Import(ctx, ids)
				return nil
			}, func() {
				if imp.gen != gen {
					return
				}
				if failed != nil {
					imp.busy, imp.err = false, nui.ErrText(failed)
					return
				}
				{
					imp.open, imp.busy = false, false
					imported = got
				}
			})
		}
	}, nui.Busy(len(imp.pick) > 0))
	if !imp.open {
		imp.busy = false
	}
}
