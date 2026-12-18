package nui

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// FolderPicker chooses a folder on the machine the agents run on, the one
// picker the "＋ New" menus and the Graph's drafts share.
// That machine is the Hub's or a node's, which this computer's file dialog
// cannot show: Browse… lists its folders, by name, through the source
// (client.WorkspaceAPI): its home, mounted disks and recent projects (the
// machine decides; its keys and sign-ins are never listed). Devices need
// full permission there. When the machine is this computer, Choose… also
// opens the system's own folder dialog (desktop). A typed path is always
// taken, listed or not; a Hub from before the listing leaves the typed
// path alone (NoList).
//
// The zero value is ready; keep it in the page's state. Draw Buttons
// beside the path's field and Dialog once over the page.
type FolderPicker struct {
	NoList bool // the Hub cannot list folders: the path is typed

	open    bool
	device  string // the machine (a member's Device; "" is the Hub)
	machine string // its name, as shown
	list    *client.DirList
	busy    bool
	err     string // why the last folder asked for was not listed
	gen     int    // the listing being waited for
	use     func(path string)
	typed   string // the 输入路径 row's text, until a listing of it answers
}

// pickWait bounds one listing: the machine answers within a few seconds
// even for a folder its system holds, so this is only for a link that
// does not answer.
const pickWait = 12 * time.Second

// FolderLister is the source's folder listing when this device may use
// it.
func FolderLister(p *Page, w *client.Workspace) (client.WorkspaceAPI, bool) {
	if p == nil || !Can(w, "full") {
		return nil, false
	}
	fl, ok := p.App.Backend().Source().(client.WorkspaceAPI)
	return fl, ok
}

// FolderMachine names the machine device is ("" the Hub), as the picker
// shows it.
func FolderMachine(w *client.Workspace, device string) string {
	if device != "" {
		return device
	}
	name := ""
	if w != nil {
		name = w.Hub.Name
		for _, d := range w.Devices {
			if d.Kind == "hub" && name == "" {
				name = d.Name
			}
		}
	}
	if name == "" {
		name = T("the Hub")
	}
	return name
}

// nativeFolders is the system's folder dialog when device is this
// computer and the app has one.
func nativeFolders(p *Page, w *client.Workspace, device string) (FilePicker, bool) {
	if p == nil || p.Phone || !Can(w, "full") {
		return nil, false
	}
	fp, ok := p.App.Backend().(FilePicker)
	if !ok {
		return nil, false
	}
	if _, here := AgentMachine(w, device); !here {
		return nil, false
	}
	return fp, true
}

// IsOpen says whether the listing is open.
func (fp *FolderPicker) IsOpen() bool { return fp != nil && fp.open }

// Close closes the listing.
func (fp *FolderPicker) Close() { fp.open, fp.use = false, nil }

// Machine is the name of the machine the open listing is of.
func (fp *FolderPicker) Machine() string { return fp.machine }

// Available says whether Buttons draws anything for device.
func (fp *FolderPicker) Available(p *Page, w *client.Workspace, device string) bool {
	if _, ok := nativeFolders(p, w, device); ok {
		return true
	}
	_, ok := FolderLister(p, w)
	return ok && !fp.NoList
}

// Buttons draws Browse… (the machine's folders) and, when the machine is
// this computer, Choose… (the system's dialog). use gets the folder chosen;
// start is the folder to open at ("" home).
func (fp *FolderPicker) Buttons(c *ui.Context, p *Page, w *client.Workspace, device, start string, use func(path string)) {
	if _, ok := FolderLister(p, w); ok && !fp.NoList {
		if Btn(c.Key("fp:browse"), T("Browse…"), "folder", BtnDefault, BtnSm).Tooltip(T("Choose a folder on the machine the agents run on")).Shrink(0).Clicked() {
			fp.Open(p, w, device, start, use)
		}
	}
	if nf, ok := nativeFolders(p, w, device); ok {
		if Btn(c.Key("fp:native"), T("Choose…"), "", BtnDefault, BtnSm).Tooltip(T("Choose a folder with this computer's dialog")).Shrink(0).Clicked() {
			title := T("Choose a project folder")
			run := func() {
				d, err := nf.ChooseFolder(title)
				if err != nil || d == "" {
					return
				}
				p.App.Update(func() { use(d) })
			}
			if SyncReads {
				run()
			} else {
				go run()
			}
		}
	}
}

// Choose asks for a folder at once (0.0.23, C10): this computer's own
// dialog when the machine is this computer, else the listing of the
// machine's folders. use gets the folder; cancel runs when none was
// chosen in the system dialog (the listing's own close says so through
// IsOpen). It says false when neither is there to ask with.
func (fp *FolderPicker) Choose(p *Page, w *client.Workspace, device, start string, use func(path string), cancel func()) bool {
	if nf, ok := nativeFolders(p, w, device); ok {
		title := T("Choose a project folder")
		run := func() {
			d, err := nf.ChooseFolder(title)
			p.App.Update(func() {
				if err != nil || d == "" {
					cancel()
					return
				}
				use(d)
			})
		}
		if SyncReads {
			run()
		} else {
			go run()
		}
		return true
	}
	if _, ok := FolderLister(p, w); ok && !fp.NoList {
		fp.Open(p, w, device, start, use)
		return true
	}
	return false
}

// Open opens the listing of device's folders at start.
func (fp *FolderPicker) Open(p *Page, w *client.Workspace, device, start string, use func(path string)) {
	fp.open, fp.device, fp.machine = true, device, FolderMachine(w, device)
	fp.list, fp.err, fp.use, fp.typed = nil, "", use, ""
	fp.listDir(p, w, strings.TrimSpace(start))
}

// listDir loads a folder's listing. One that cannot be listed says why in
// one line and leaves the folder shown before, which stays usable; on
// opening (nothing shown yet) home is shown under the line.
func (fp *FolderPicker) listDir(p *Page, w *client.Workspace, dir string) {
	fl, ok := FolderLister(p, w)
	if !ok || !fp.open {
		return
	}
	fp.gen++
	gen := fp.gen
	fp.busy, fp.err = true, ""
	first := fp.list == nil
	device := fp.device
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), pickWait)
		defer cancel()
		l, err := fl.ListDirs(ctx, device, dir)
		var home *client.DirList
		if err != nil && first && dir != "" && !errors.Is(err, client.ErrOldHub) {
			if l2, err2 := fl.ListDirs(ctx, device, ""); err2 == nil {
				home = l2
			}
		}
		p.App.Update(func() {
			if fp.gen != gen || !fp.open {
				return
			}
			fp.busy = false
			switch {
			case errors.Is(err, client.ErrOldHub):
				// An older Hub: the path stays typed, as before.
				fp.NoList = true
				fp.Close()
			case err != nil:
				fp.err = FolderErrText(err, fp.machine)
				if home != nil {
					fp.list = home
				}
			default:
				fp.list = l
				fp.typed = ""
			}
		})
	}
	if SyncReads {
		run()
		return
	}
	go run()
}

// FolderErrText says in one plain line why a folder of machine could not
// be listed or used.
func FolderErrText(err error, machine string) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "has not allowed Paddock to read"):
		return T("{0} has not let Paddock open this folder: allow it on that machine (System Settings › Privacy & Security › Files and Folders), or pick another.", machine)
	case strings.Contains(s, "is not offered"):
		return T("This folder is not offered here. Pick another, or type its path.")
	case strings.Contains(s, "no folder "):
		return T("{0} has no such folder.", machine)
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(s, "deadline exceeded") || strings.Contains(s, "did not answer in time"):
		return T("{0} did not answer in time. Pick another folder, or type the path.", machine)
	}
	return ErrText(err)
}

// Dialog is the listing over the page, while open. Paths go to the
// machine as they are, "/" joined: its agentd cleans them in its own
// system's way (a Windows node's included).
func (fp *FolderPicker) Dialog(c *ui.Context, p *Page, w *client.Workspace) {
	if fp == nil || !fp.open {
		return
	}
	l := fp.list
	ww, _ := c.Size()
	narrow := ww < 560
	SheetDialog(c, &fp.open, T("Folders on {0}", fp.machine), 560, func() {
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Start).Children(func() {
				up := IconBtn(c, "arrow.up", T("Up"), 12)
				if l == nil || l.UpPath() == "" || fp.busy {
					up.Disabled(true)
				} else if up.Clicked() {
					fp.listDir(p, w, l.UpPath())
				}
				if l != nil {
					fp.crumbs(c, p, w, l.Path)
				} else {
					ui.Box(c).Grow(1)
				}
				if fp.busy {
					ui.Spinner(c).Size(14, 14)
				}
			})
			fp.typedRow(c, p, w)
			if fp.err != "" {
				ErrorText(c, fp.err).Wrap()
			}
			if l == nil {
				return
			}
			if narrow || len(l.Places) == 0 {
				fp.places(c, p, w, l, true)
				fp.folders(c, p, w, l)
				return
			}
			ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Width(150).Shrink(0).Gap(2).Children(func() { fp.places(c, p, w, l, false) })
				ui.Column(c).Grow(1).MinWidth(0).Gap(0).Children(func() { fp.folders(c, p, w, l) })
			})
		})
	}, func() {
		if nf, ok := nativeFolders(p, w, fp.device); ok {
			// This computer's own dialog, the secondary way in.
			if Btn(c, T("Choose…"), "", BtnDefault, BtnSm).Tooltip(T("Choose a folder with this computer's dialog")).Clicked() {
				use, title := fp.use, T("Choose a project folder")
				fp.Close()
				run := func() {
					d, err := nf.ChooseFolder(title)
					if err != nil || d == "" || use == nil {
						return
					}
					p.App.Update(func() { use(d) })
				}
				if SyncReads {
					run()
				} else {
					go run()
				}
			}
			ui.Spacer(c)
		}
		if Btn(c, T("Cancel"), "", BtnDefault, BtnSm).Clicked() {
			fp.Close()
		}
		use := Btn(c, T("Choose this folder"), "", BtnPrimary, BtnSm)
		typed := strings.TrimSpace(fp.typed)
		switch {
		case fp.busy || (l == nil && typed == ""):
			use.Disabled(true)
		case use.Clicked():
			path := typed // a typed path is always taken, listed or not
			if path == "" {
				path = l.Path
			}
			if fp.use != nil {
				fp.use(path)
			}
			fp.Close()
		}
	})
	if !fp.open {
		fp.use = nil
	}
}

// places is the listing's places (home, disks, recent projects); above
// the folders at a narrow width, beside them otherwise.
func (fp *FolderPicker) places(c *ui.Context, p *Page, w *client.Workspace, l *client.DirList, top bool) {
	if len(l.Places) == 0 {
		return
	}
	k := Tok(c)
	lastKind := ""
	for _, pl := range l.Places {
		if pl.Kind != lastKind && pl.Kind != "home" {
			label := T("Disks")
			if pl.Kind == "recent" {
				label = T("Recent projects")
			}
			ui.Text(c, label).FontSize(FSXs).TextColor(k.Text3).Padding(8, 8, 2, 8)
		}
		lastKind = pl.Kind
		name, icon := pl.Name, "folder"
		switch pl.Kind {
		case "home":
			name, icon = T("Home"), "person.crop.circle"
		case "volume":
			icon = "archive"
		case "recent":
			icon = "restore"
		}
		on := l.Path == pl.Path
		row := ui.ButtonBase(c.Key("p:"+pl.Path)).Padding(5, 8).Gap(8).Radius(RTab).Justify(ui.Start).Label(name).Tooltip(pl.Path)
		if on {
			row.Background(k.AccentSoft)
		} else if row.Hovered() {
			row.Background(k.Hover)
		}
		row.Children(func() {
			Icon(c, icon, 14).TextColor(k.Text3)
			ui.Text(c, name).FontSize(FSSm).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
		})
		if row.Clicked() && !fp.busy && !on {
			fp.listDir(p, w, pl.Path)
		}
	}
	if top {
		ui.Box(c).Height(1).Background(k.Hairline).Margin(4, 0)
	}
}

// folders is the folders in the folder shown.
func (fp *FolderPicker) folders(c *ui.Context, p *Page, w *client.Workspace, l *client.DirList) {
	k := Tok(c)
	if len(l.Dirs) == 0 && !fp.busy {
		ui.Text(c, T("No folders here.")).FontSize(FSSm).TextColor(k.Text3).Padding(8, 8)
	}
	for _, name := range l.Dirs {
		row := ui.ButtonBase(c.Key("d:"+name)).Padding(6, 8).Gap(8).Radius(RTab).Justify(ui.Start).Label(name)
		if row.Hovered() {
			row.Background(k.Hover)
		}
		row.Children(func() {
			Icon(c, "folder", 15).TextColor(k.Text3)
			ui.Text(c, name).FontSize(FSSm).TextColor(k.Text).Grow(1).MinWidth(0).SingleLine()
			Icon(c, "chevron.right", 12).TextColor(k.Text3)
		})
		if row.Clicked() && !fp.busy {
			fp.listDir(p, w, l.Path+"/"+name)
		}
	}
}

// crumbs is the path as a trail of folders, each a button to list it.
func (fp *FolderPicker) crumbs(c *ui.Context, p *Page, w *client.Workspace, path string) {
	k := Tok(c)
	ui.Row(c).Wrap().Grow(1).MinWidth(0).Gap(0).AlignItems(ui.Center).Children(func() {
		acc := ""
		if strings.HasPrefix(path, "/") {
			acc = "/"
			fp.crumb(c, p, w, "/", "/", k)
		}
		for _, part := range strings.Split(strings.Trim(path, "/"), "/") {
			if part == "" {
				continue
			}
			if acc == "" || acc == "/" {
				acc += part
			} else {
				acc += "/" + part
			}
			Icon(c, "chevron.right", 10).TextColor(k.Text3)
			fp.crumb(c, p, w, part, acc, k)
		}
	})
}

func (fp *FolderPicker) crumb(c *ui.Context, p *Page, w *client.Workspace, name, path string, k *Tokens) {
	b := ui.ButtonBase(c.Key("c:"+path)).Padding(2, 5).Radius(RBtn).Label(name).Tooltip(path)
	if b.Hovered() {
		b.Background(k.Hover)
	}
	b.Children(func() { MonoText(c, name).FontSize(FSSm).TextColor(k.Text2) })
	if b.Clicked() && !fp.busy {
		fp.listDir(p, w, path)
	}
}

// typedRow is the small 输入路径 row: a path typed is listed on Enter, and
// is the one chosen if its listing does not answer.
func (fp *FolderPicker) typedRow(c *ui.Context, p *Page, w *client.Workspace) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
		in := TextBox(c.Key("fp:typed"), &fp.typed, T("Type a path")).Font(Mono).Grow(1).MinWidth(0)
		if in.Submitted() && strings.TrimSpace(fp.typed) != "" && !fp.busy {
			fp.listDir(p, w, strings.TrimSpace(fp.typed))
		}
	})
}
