package nui

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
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
// Make one with NewFolderPicker, in the component with the path's field:
// Buttons beside it. The listing is a dialog of the window's.
type FolderPicker struct {
	p *Page
	// NoList: the Hub cannot list folders, the path is typed.
	NoList *ui.Signal[bool]
	open   *ui.Signal[bool]
}

// NewFolderPicker makes a picker.
func NewFolderPicker(p *Page) *FolderPicker {
	return &FolderPicker{p: p, NoList: ui.NewSignal(false), open: ui.NewSignal(false)}
}

// dirPick is one listing, while it is open.
type dirPick struct {
	fp      *FolderPicker
	device  string // the machine (a member's Device; "" is the Hub)
	machine string // its name, as shown
	list    *ui.Signal[*client.DirList]
	busy    *ui.Signal[bool]
	err     *ui.Signal[string] // why the last folder asked for was not listed
	typed   *ui.Signal[string] // the 输入路径 row's text, until a listing of it answers
	gen     int                // the listing being waited for
	use     func(path string)
	done    func()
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

// IsOpen says, followed, whether the listing is open.
func (fp *FolderPicker) IsOpen() bool { return fp.open.Get() }

// canList: the machine's folders can be listed. Followed.
func (fp *FolderPicker) canList() bool {
	_, ok := FolderLister(fp.p, fp.p.Workspace())
	return ok && !fp.NoList.Get()
}

func (fp *FolderPicker) canNative(device string) bool {
	_, ok := nativeFolders(fp.p, fp.p.Workspace(), device)
	return ok
}

// Available says, followed, whether Buttons draws anything for device.
func (fp *FolderPicker) Available(device string) bool { return fp.canNative(device) || fp.canList() }

// Buttons draws Browse… (the machine's folders) and, when the machine is
// this computer, Choose… (the system's dialog). use gets the folder chosen;
// start is the folder to open at ("" home).
func (fp *FolderPicker) Buttons(device, start func() string, use func(path string)) {
	ui.Show(fp.canList, func() {
		Btn(T("Browse…"), "folder", BtnDefault, BtnSm).Tooltip(T("Choose a folder on the machine the agents run on")).OnClick(func() {
			fp.Open(device(), start(), use)
		})
	})
	ui.Show(func() bool { return fp.canNative(device()) }, func() {
		Btn(T("Choose…"), "", BtnDefault, BtnSm).Tooltip(T("Choose a folder with this computer's dialog")).OnClick(func() {
			fp.native(device(), use, func() {})
		})
	})
}

// native asks with this computer's own dialog.
func (fp *FolderPicker) native(device string, use func(path string), cancel func()) {
	nf, ok := nativeFolders(fp.p, fp.p.Workspace(), device)
	if !ok {
		return
	}
	title := T("Choose a project folder")
	Async(func() {
		d, err := nf.ChooseFolder(title)
		fp.p.App.Update(func() {
			if err != nil || d == "" {
				cancel()
				return
			}
			use(d)
		})
	})
}

// Choose asks for a folder at once (0.0.23, C10): this computer's own
// dialog when the machine is this computer, else the listing of the
// machine's folders. use gets the folder; cancel runs when none was
// chosen in the system dialog (the listing's own close says so through
// IsOpen). It says false when neither is there to ask with.
func (fp *FolderPicker) Choose(device, start string, use func(path string), cancel func()) bool {
	if fp.canNative(device) {
		fp.native(device, use, cancel)
		return true
	}
	if fp.canList() {
		fp.Open(device, start, use)
		return true
	}
	return false
}

// Open opens the listing of device's folders at start.
func (fp *FolderPicker) Open(device, start string, use func(path string)) {
	fp.open.Set(true)
	fp.p.App.OpenDialog(func(open *ui.Signal[bool]) {
		d := &dirPick{fp: fp, device: device, machine: FolderMachine(fp.p.App.ws.Peek(), device), use: use, done: func() { open.Set(false) },
			list: ui.NewSignal[*client.DirList](nil), busy: ui.NewSignal(true), err: ui.NewSignal(""), typed: ui.NewSignal("")}
		ui.Watch(open.Get, func(on, _ bool) {
			if fp.open.Set(on); on {
				d.listDir(strings.TrimSpace(start))
			}
		})
		d.view(open)
	})
}

// listDir loads a folder's listing. One that cannot be listed says why in
// one line and leaves the folder shown before, which stays usable; on
// opening (nothing shown yet) home is shown under the line.
func (d *dirPick) listDir(dir string) {
	fl, ok := FolderLister(d.fp.p, d.fp.p.App.ws.Peek())
	if !ok {
		return
	}
	d.gen++
	gen, first := d.gen, d.list.Peek() == nil
	d.busy.Set(true)
	d.err.Set("")
	Async(func() {
		ctx, cancel := context.WithTimeout(context.Background(), pickWait)
		defer cancel()
		l, err := fl.ListDirs(ctx, d.device, dir)
		var home *client.DirList
		if err != nil && first && dir != "" && !errors.Is(err, client.ErrOldHub) {
			if l2, err2 := fl.ListDirs(ctx, d.device, ""); err2 == nil {
				home = l2
			}
		}
		d.fp.p.App.Update(func() {
			if d.gen != gen {
				return
			}
			d.busy.Set(false)
			switch {
			case errors.Is(err, client.ErrOldHub):
				// An older Hub: the path stays typed, as before.
				d.fp.NoList.Set(true)
				d.done()
			case err != nil:
				d.err.Set(FolderErrText(err, d.machine))
				if home != nil {
					d.list.Set(home)
				}
			default:
				d.list.Set(l)
				d.typed.Set("")
			}
		})
	})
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

// view is the listing's dialog. Paths go to the machine as they are, "/"
// joined: its agentd cleans them in its own system's way (a Windows node's
// included).
func (d *dirPick) view(open *ui.Signal[bool]) {
	size := ui.Current().Size()
	narrow := func() bool {
		l := d.list.Get()
		return size.Get().Width < 560 || l == nil || len(l.Places) == 0
	}
	shown := func() bool { return d.list.Get() != nil }
	path := func() string {
		if l := d.list.Get(); l != nil {
			return l.Path
		}
		return ""
	}
	up := func() string {
		if l := d.list.Get(); l != nil {
			return l.UpPath()
		}
		return ""
	}
	Modal(open, T("Folders on {0}", d.machine), 560, func(func()) {
		ui.Column().Style(style.Gap(8)).Children(func() {
			ui.Row().Style(style.Gap(6), style.Align(style.Start)).Children(func() {
				IconBtn("arrow.up", T("Up"), 12).Disabled(func() bool { return up() == "" || d.busy.Get() }).OnClick(func() { d.listDir(up()) })
				ui.Row().Style(style.Wrap(true), style.Grow(1), style.MinWidth(0), style.Gap(0), style.Align(style.Center)).Children(func() {
					ui.DynamicOn(path, d.crumbs)
				})
				ui.Show(d.busy, func() { ui.Spinner().Style(style.Width(14), style.Height(14)) })
			})
			// The small 输入路径 row: a path typed is listed on Enter, and is
			// the one chosen if its listing does not answer.
			TextBox(d.typed, T("Type a path")).OnSubmit(func() {
				if v := strings.TrimSpace(d.typed.Peek()); v != "" && !d.busy.Peek() {
					d.listDir(v)
				}
			}).Style(style.Font(Mono))
			shownText(d.err.Get, func() ui.Element { return ErrorText(d.err) })
			ui.Show(shown, func() {
				ui.Show(narrow, func() {
					ui.Column().Children(func() {
						d.places()
						ui.Box().Style(style.Height(1), style.Background(tokens.Hairline), style.Margin(4, 0))
						d.folders()
					})
				}, func() {
					ui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
						ui.Column().Style(style.Width(150), style.NoShrink(true), style.Gap(2)).Children(d.places)
						ui.Column().Style(style.Grow(1), style.MinWidth(0)).Children(d.folders)
					})
				})
			})
		})
	}, func(done func()) {
		if ui.Untrack(func() bool { return d.fp.canNative(d.device) }) {
			// This computer's own dialog, the secondary way in.
			Btn(T("Choose…"), "", BtnDefault, BtnSm).Tooltip(T("Choose a folder with this computer's dialog")).OnClick(func() {
				done()
				d.fp.native(d.device, d.use, func() {})
			})
			ui.Spacer()
		}
		Btn(T("Cancel"), "", BtnDefault, BtnSm).OnClick(done)
		// A typed path is always taken, listed or not.
		choice := func() string { return firstOf(strings.TrimSpace(d.typed.Get()), path()) }
		Btn(T("Choose this folder"), "", BtnPrimary, BtnSm).Disabled(func() bool { return d.busy.Get() || choice() == "" }).OnClick(func() {
			v := choice()
			done()
			d.use(v)
		})
	})
}

var folderRow = style.Of(style.Gap(8), style.Radius(RTab), style.Justify(style.Start), style.FontSize(FSSm), style.TextColor(tokens.Text), style.Hover(style.Background(tokens.Hover)))

func (d *dirPick) goTo(path string) func() {
	return func() {
		if !d.busy.Peek() {
			d.listDir(path)
		}
	}
}

// places is the listing's places (home, disks, recent projects); above
// the folders at a narrow width, beside them otherwise.
func (d *dirPick) places() {
	k := Tok()
	type place struct {
		client.DirPlace
		head string
	}
	list := func() []place {
		var out []place
		last := ""
		for _, pl := range d.list.Get().Places {
			p := place{DirPlace: pl}
			if pl.Kind != last && pl.Kind != "home" {
				p.head = T("Disks")
				if pl.Kind == "recent" {
					p.head = T("Recent projects")
				}
			}
			last = pl.Kind
			out = append(out, p)
		}
		return out
	}
	ui.For(list, func(p place) string { return p.Kind + p.Path }, func(p place) {
		if p.head != "" {
			Faint(p.head).Style(style.Padding(8, 8, 2, 8))
		}
		name, icon := p.Name, "folder"
		switch p.Kind {
		case "home":
			name, icon = T("Home"), "person.crop.circle"
		case "volume":
			icon = "archive"
		case "recent":
			icon = "restore"
		}
		on := func() bool { return d.list.Get().Path == p.Path }
		ui.ButtonBase().Style(folderRow, style.Padding(5, 8), style.When(on, style.Background(k.AccentSoft), style.Hover(style.Background(k.AccentSoft)))).Label(name).Tooltip(p.Path).Children(func() {
			Icon(icon, 14).Style(style.TextColor(k.Text3))
			ui.Text(name).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
		}).OnClick(d.goTo(p.Path))
	})
}

// folders is the folders in the folder shown.
func (d *dirPick) folders() {
	k := Tok()
	ui.Show(func() bool { return len(d.list.Get().Dirs) == 0 && !d.busy.Get() }, func() {
		ui.Text(T("No folders here.")).Style(style.FontSize(FSSm), style.TextColor(k.Text3), style.Padding(8, 8))
	})
	ui.For(func() []string { return d.list.Get().Dirs }, func(name string) string { return name }, func(name string) {
		ui.ButtonBase().Style(folderRow, style.Padding(6, 8)).Label(name).Children(func() {
			Icon("folder", 15).Style(style.TextColor(k.Text3))
			ui.Text(name).Style(style.Grow(1), style.MinWidth(0), style.SingleLine(true))
			Icon("chevron.right", 12).Style(style.TextColor(k.Text3))
		}).OnClick(func() { d.goTo(d.list.Peek().Path + "/" + name)() })
	})
}

// crumbs is the path as a trail of folders, each a button to list it.
func (d *dirPick) crumbs(path string) {
	crumb := func(name, path string) {
		ui.ButtonBase().Style(style.Padding(2, 5), style.Radius(RBtn), style.Hover(style.Background(tokens.Hover))).Label(name).Tooltip(path).Children(func() {
			Note(name).Style(style.Font(Mono))
		}).OnClick(d.goTo(path))
	}
	acc := ""
	if strings.HasPrefix(path, "/") {
		acc = "/"
		crumb("/", "/")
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
		Icon("chevron.right", 10).Style(style.TextColor(tokens.Text3))
		crumb(part, acc)
	}
}
