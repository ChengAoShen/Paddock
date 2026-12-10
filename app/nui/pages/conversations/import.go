package conversations

import (
	"context"
	"errors"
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
	// done of total chosen conversations are through (the import runs a
	// batch at a time); stopped says how a failed import ended.
	done, total int
	stopped     string
	cancel      context.CancelFunc
	gen         int // a new opening reads the histories again
	// quiet: opened by itself after setting up this machine; with
	// nothing to import it closes rather than greet a new person with an
	// empty sheet.
	quiet bool
}

var imp importState

func openImport(p *nui.Page, quiet bool) {
	if imp.cancel != nil {
		imp.cancel() // an import left running by a closed dialog
	}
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
	for _, cand := range list {
		if imp.pick[cand.ID] {
			n++ // what an earlier batch imported is gone from the list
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
		// What the person must see comes first: the list below may be long.
		importStatus(c, k, errText)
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
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
			if imp.cancel != nil {
				imp.cancel() // what is imported stays; the rest is not tried
			}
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
			imp.busy, imp.err, imp.stopped = true, "", ""
			imp.done, imp.total = 0, len(ids)
			gen := imp.gen
			ictx, cancel := context.WithCancel(context.Background())
			imp.cancel = cancel
			var got []string
			var failed error
			p.App.Do(func(_ context.Context, s client.Source) error {
				// The error shows in the dialog, not as a toast.
				got, failed = runImport(ictx, s, ids, func(done, total int) {
					p.App.Update(func() {
						if imp.gen == gen {
							imp.done, imp.total = done, total
						}
					})
				})
				return nil
			}, func() {
				cancel()
				imported = append(imported, got...) // kept even when a later batch failed
				if imp.gen != gen {
					return
				}
				imp.cancel = nil
				if failed != nil {
					imp.busy = false
					imp.err, imp.stopped = importFailure(failed, len(got), len(ids))
					p.App.Reload("convs:importable") // what was imported leaves the list
					return
				}
				imp.open, imp.busy = false, false
			})
		}
	}, nui.Busy(len(imp.pick) > 0))
	if !imp.open {
		imp.busy = false
	}
}

// runImport imports ids, a batch at a time where the source can say how far
// it is, else in one go. What was imported before a failure is returned with
// it.
func runImport(ctx context.Context, s client.Source, ids []string, progress client.ImportProgress) ([]string, error) {
	if b, ok := s.(client.BatchImporter); ok {
		return b.ImportBatched(ctx, ids, progress)
	}
	cv, ok := s.(client.Conversations)
	if !ok {
		return nil, client.ErrUnsupported
	}
	return cv.Import(ctx, ids)
}

// importFailure is what the dialog says of an import that failed: the
// cause, and (when some were imported before it) how far it got and that
// they stay.
func importFailure(err error, got, total int) (cause, stopped string) {
	cause = nui.ErrText(err)
	var st *client.ImportStopped
	if errors.As(err, &st) {
		got, total = st.Imported, st.Total
	}
	if got > 0 {
		stopped = nui.T("Imported {0} of {1} before it stopped. They stay imported; select the rest to try again.", got, total)
	}
	return cause, stopped
}

// importStatus is the line at the top of the dialog: how far a running
// import is, or what stopped it.
func importStatus(c *ui.Context, k *nui.Tokens, errText string) {
	switch {
	case imp.busy && imp.total > 0:
		nui.Faint(c, nui.T("Imported {0} of {1}", imp.done, imp.total))
	case errText != "" || imp.stopped != "":
		ui.Column(c).Gap(2).Children(func() {
			if imp.stopped != "" {
				ui.Text(c, imp.stopped).TextColor(k.Text)
			}
			if errText != "" {
				nui.ErrorText(c, errText)
			}
		})
	}
}
