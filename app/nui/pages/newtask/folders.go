package newtask

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The new project's folder is a path on the machine the agents run on (the
// Hub's, or a node's), which this computer's file dialog cannot show. The
// picker lists that machine's folders, by name, under its user's home,
// through the source (client.FolderLister); devices need full permission
// there. A Hub from before the listing leaves the typed path alone.

// folderPicker is the folder picker's state.
type folderPicker struct {
	open    bool
	device  string // the machine (a member's Device; "" is the Hub)
	machine string // its name, as shown
	list    *client.DirList
	busy    bool
	err     string
	gen     int // the listing being waited for
}

// folderLister is the source's folder listing when this device may use
// it.
func folderLister(p *nui.Page, w *client.Workspace) (client.FolderLister, bool) {
	if !nui.Can(w, "full") {
		return nil, false
	}
	fl, ok := p.App.Backend().Source().(client.FolderLister)
	return fl, ok
}

// pickMachine is the machine the new project's folder is on: the first
// agent's device, else the Hub.
func pickMachine(w *client.Workspace, f *form) (device, name string) {
	if ms := f.flat(); len(ms) > 0 {
		device = ms[0].Device
	}
	if device != "" {
		return device, device
	}
	name = w.Hub.Name
	for _, d := range w.Devices {
		if d.Kind == "hub" && name == "" {
			name = d.Name
		}
	}
	if name == "" {
		name = nui.T("the Hub")
	}
	return "", name
}

// browseButton opens the picker beside the path's field.
func browseButton(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	if f.noPicker {
		return
	}
	if _, ok := folderLister(p, w); !ok {
		return
	}
	if nui.Btn(c, nui.T("Browse…"), "folder", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Choose a folder on the computer the agents run on")).Clicked() {
		dev, name := pickMachine(w, f)
		f.pick = &folderPicker{open: true, device: dev, machine: name}
		listDirs(p, w, f, strings.TrimSpace(f.newPath))
	}
}

// listDirs loads a folder's listing into the picker. A path that cannot
// be listed (typed, or gone) falls back to home.
func listDirs(p *nui.Page, w *client.Workspace, f *form, dir string) {
	pk := f.pick
	fl, ok := folderLister(p, w)
	if pk == nil || !ok {
		return
	}
	pk.gen++
	gen := pk.gen
	pk.busy, pk.err = true, ""
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		l, err := fl.ListDirs(ctx, pk.device, dir)
		if err != nil && dir != "" && !errors.Is(err, client.ErrOldHub) {
			if l2, err2 := fl.ListDirs(ctx, pk.device, ""); err2 == nil {
				l, err = l2, nil
			}
		}
		p.App.Update(func() {
			if f.pick != pk || pk.gen != gen {
				return
			}
			pk.busy = false
			switch {
			case errors.Is(err, client.ErrOldHub):
				// An older Hub: the path stays typed, as before.
				f.noPicker, f.pick = true, nil
			case err != nil:
				pk.err = nui.ErrText(err)
			default:
				pk.list = l
			}
		})
	}
	if nui.SyncReads {
		run()
		return
	}
	go run()
}

// pickerDialog is the folder picker over the page. Paths go to the
// machine as they are, "/" joined: its agentd cleans them in its own
// system's way (a Windows node's included).
func pickerDialog(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	pk := f.pick
	if pk == nil {
		return
	}
	if !pk.open {
		f.pick = nil
		return
	}
	k := nui.Tok(c)
	l := pk.list
	nui.SheetDialog(c, &pk.open, nui.T("Folders on {0}", pk.machine), 520, func() {
		ui.Column(c).Gap(6).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				up := nui.IconBtn(c, "arrow.up", nui.T("Up"), 12)
				if l == nil || l.Path == l.Home || pk.busy {
					up.Disabled(true)
				} else if up.Clicked() {
					listDirs(p, w, f, l.Path+"/..")
				}
				where := ""
				if l != nil {
					where = l.Path
				}
				nui.MonoText(c, where).FontSize(nui.FSSm).TextColor(k.Text2).Grow(1).MinWidth(0).SingleLine()
				if pk.busy {
					ui.Spinner(c).Size(14, 14)
				}
			})
			if pk.err != "" {
				nui.ErrorText(c, pk.err)
			}
			if l == nil {
				return
			}
			if len(l.Dirs) == 0 && !pk.busy {
				ui.Text(c, nui.T("No folders here.")).FontSize(nui.FSSm).TextColor(k.Text3).Padding(8, 0)
			}
			for _, name := range l.Dirs {
				row := ui.ButtonBase(c.Key("d:"+name)).Padding(6, 8).Gap(8).Radius(nui.RTab).Justify(ui.Start).Label(name)
				if row.Hovered() {
					row.Background(k.Hover)
				}
				row.Children(func() {
					nui.Icon(c, "folder", 15).TextColor(k.Text3)
					ui.Text(c, name).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
					nui.Icon(c, "chevron.right", 12).TextColor(k.Text3)
				})
				if row.Clicked() && !pk.busy {
					listDirs(p, w, f, l.Path+"/"+name)
				}
			}
		})
	}, func() {
		if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
			pk.open = false
		}
		use := nui.Btn(c, nui.T("Use this folder"), "", nui.BtnPrimary, nui.BtnSm)
		if l == nil || pk.busy {
			use.Disabled(true)
		} else if use.Clicked() {
			f.newPath = l.Path
			pk.open = false
		}
	})
}
