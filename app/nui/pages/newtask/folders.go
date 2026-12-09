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
// picker lists that machine's folders, by name, through the source
// (client.FolderLister): its home, mounted disks and recent projects (the
// machine decides; its keys and sign-ins are never listed). Devices need
// full permission there. A typed path is always taken, listed or not; a
// Hub from before the listing leaves the typed path alone.

// pickWait bounds one listing: the machine answers within a few seconds
// even for a folder its system holds, so this is only for a link that
// does not answer.
const pickWait = 12 * time.Second

// folderPicker is the folder picker's state.
type folderPicker struct {
	open    bool
	device  string // the machine (a member's Device; "" is the Hub)
	machine string // its name, as shown
	list    *client.DirList
	busy    bool
	err     string // why the last folder asked for was not listed
	gen     int    // the listing being waited for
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
	if nui.Btn(c, nui.T("Browse…"), "folder", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Choose a folder on the machine the agents run on")).Clicked() {
		dev, name := pickMachine(w, f)
		f.pick = &folderPicker{open: true, device: dev, machine: name}
		listDirs(p, w, f, strings.TrimSpace(f.newPath))
	}
}

// listDirs loads a folder's listing into the picker. One that cannot be
// listed says why in one line and leaves the folder shown before, which
// stays usable; on opening (nothing shown yet) home is shown under the
// line.
func listDirs(p *nui.Page, w *client.Workspace, f *form, dir string) {
	pk := f.pick
	fl, ok := folderLister(p, w)
	if pk == nil || !ok {
		return
	}
	pk.gen++
	gen := pk.gen
	pk.busy, pk.err = true, ""
	first := pk.list == nil
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), pickWait)
		defer cancel()
		l, err := fl.ListDirs(ctx, pk.device, dir)
		var home *client.DirList
		if err != nil && first && dir != "" && !errors.Is(err, client.ErrOldHub) {
			if l2, err2 := fl.ListDirs(ctx, pk.device, ""); err2 == nil {
				home = l2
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
				pk.err = folderErrText(err, pk.machine)
				if home != nil {
					pk.list = home
				}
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

// folderErrText says in one plain line why a folder of machine could not
// be listed or used.
func folderErrText(err error, machine string) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "has not allowed Paddock to read"):
		return nui.T("{0} has not let Paddock open this folder: allow it on that machine (System Settings › Privacy & Security › Files and Folders), or pick another.", machine)
	case strings.Contains(s, "is not offered"):
		return nui.T("This folder is not offered here. Pick another, or type its path.")
	case strings.Contains(s, "no folder "):
		return nui.T("{0} has no such folder.", machine)
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(s, "deadline exceeded") || strings.Contains(s, "did not answer in time"):
		return nui.T("{0} did not answer in time. Pick another folder, or type the path.", machine)
	}
	return nui.ErrText(err)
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
	ww, _ := c.Size()
	narrow := ww < 560
	nui.SheetDialog(c, &pk.open, nui.T("Folders on {0}", pk.machine), 560, func() {
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				up := nui.IconBtn(c, "arrow.up", nui.T("Up"), 12)
				if l == nil || l.UpPath() == "" || pk.busy {
					up.Disabled(true)
				} else if up.Clicked() {
					listDirs(p, w, f, l.UpPath())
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
				nui.ErrorText(c, pk.err).Wrap()
			}
			if l == nil {
				return
			}
			if narrow || len(l.Places) == 0 {
				placeList(c, p, w, f, l, true)
				folderList(c, p, w, f, l)
				return
			}
			ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Width(150).Shrink(0).Gap(2).Children(func() { placeList(c, p, w, f, l, false) })
				ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() { folderList(c, p, w, f, l) })
			})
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

// placeList is the picker's places (home, disks, recent projects); above
// the folders at a narrow width, beside them otherwise.
func placeList(c *ui.Context, p *nui.Page, w *client.Workspace, f *form, l *client.DirList, top bool) {
	if len(l.Places) == 0 {
		return
	}
	k := nui.Tok(c)
	pk := f.pick
	lastKind := ""
	for _, pl := range l.Places {
		if pl.Kind != lastKind && pl.Kind != "home" {
			label := nui.T("Disks")
			if pl.Kind == "recent" {
				label = nui.T("Recent projects")
			}
			ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.Text3).Padding(8, 8, 2, 8)
		}
		lastKind = pl.Kind
		name, icon := pl.Name, "folder"
		switch pl.Kind {
		case "home":
			name, icon = nui.T("Home"), "person.crop.circle"
		case "volume":
			icon = "archive"
		case "recent":
			icon = "restore"
		}
		on := l.Path == pl.Path
		row := ui.ButtonBase(c.Key("p:"+pl.Path)).Padding(5, 8).Gap(8).Radius(nui.RTab).Justify(ui.Start).Label(name).Tooltip(pl.Path)
		if on {
			row.Background(k.AccentSoft)
		} else if row.Hovered() {
			row.Background(k.Hover)
		}
		row.Children(func() {
			nui.Icon(c, icon, 14).TextColor(k.Text3)
			ui.Text(c, name).FontSize(nui.FSSm).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
		})
		if row.Clicked() && !pk.busy && !on {
			listDirs(p, w, f, pl.Path)
		}
	}
	if top {
		ui.Box(c).Height(1).Background(k.Hairline).Margin(4, 0)
	}
}

// folderList is the folders in the folder shown.
func folderList(c *ui.Context, p *nui.Page, w *client.Workspace, f *form, l *client.DirList) {
	k := nui.Tok(c)
	pk := f.pick
	if len(l.Dirs) == 0 && !pk.busy {
		ui.Text(c, nui.T("No folders here.")).FontSize(nui.FSSm).TextColor(k.Text3).Padding(8, 8)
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
}
