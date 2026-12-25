package newmenu

import (
	"context"
	"path"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The ways to a new project.
const (
	wayFolder = "folder"
	wayEmpty  = "empty"
	wayClone  = "clone"
)

type way struct{ key, icon, label, hint string }

var projectWays = []way{
	{wayFolder, "folder", "Open a folder…", "A folder on the Hub's machine"},
	{wayEmpty, "plus", "New empty folder…", "Optionally a git repository"},
	{wayClone, "arrow.down.circle", "Clone a git URL…", "A copy of a repository"},
}

// newProject gets a new project's folder in place, wherever a project is
// chosen: one of three ways, its fields unfolded where it was picked, the
// rest of the form left as it is. use gets the folder.
type newProject struct {
	p         *nui.Page
	use       func(dir string)
	way       *ui.Signal[string] // unfolded, "" none
	path, url *ui.Signal[string]
	git, busy *ui.Signal[bool]
	err       *ui.Signal[string]
	fp        *nui.FolderPicker
	asking    *ui.Signal[bool] // Open a folder waits on this computer's folder dialog
}

func newNewProject(p *nui.Page, use func(dir string)) *newProject {
	n := &newProject{p: p, use: use, way: ui.NewSignal(""), path: ui.NewSignal(""), url: ui.NewSignal(""), git: ui.NewSignal(false),
		busy: ui.NewSignal(false), err: ui.NewSignal(""), fp: nui.NewFolderPicker(p), asking: ui.NewSignal(false)}
	ui.Watch(n.fp.IsOpen, func(on, was bool) {
		if was && !on && n.way.Peek() == wayFolder && !n.fp.NoList.Peek() {
			n.fold() // closed without a folder (0.0.23, C10)
		}
	})
	return n
}

// list are the ways this Hub has. Followed.
func (n *newProject) list() []way {
	if _, ok := n.p.App.Backend().Source().(client.WorkspaceAPI); ok {
		return projectWays
	}
	return projectWays[:1]
}

// fold puts the ways' fields away.
func (n *newProject) fold() {
	n.way.Set("")
	n.asking.Set(false)
	n.err.Set("")
}

// pick unfolds one of the ways (again: folds it). Open a folder asks
// straight away, with this computer's own dialog or the Hub's folder
// browser, and the folder picked is the project, with no Add to press after
// it (0.0.23, C10); its path is typed only for a Hub whose folders can be
// neither listed nor chosen with this computer's dialog.
func (n *newProject) pick(key string) {
	was := n.way.Peek()
	n.fold()
	if was == key {
		return
	}
	n.path.Set("")
	n.way.Set(key)
	if key == wayFolder {
		n.asking.Set(true)
		n.asking.Set(n.fp.Choose("", "", n.done, n.fold) && n.asking.Peek())
	}
}

// done gives the folder over.
func (n *newProject) done(dir string) {
	if dir = strings.TrimSpace(dir); dir == "" {
		return
	}
	n.fold()
	n.use(dir)
}

// make makes the folder on the Hub's machine, or takes the one typed.
func (n *newProject) make() {
	key, dir, url, git := n.way.Peek(), strings.TrimSpace(n.path.Peek()), strings.TrimSpace(n.url.Peek()), n.git.Peek()
	if key == wayFolder {
		n.done(dir)
		return
	}
	if key == wayClone && dir == "" {
		dir = cloneDest(url)
	}
	n.busy.Set(true)
	n.err.Set("")
	n.p.App.DoErr(func(ctx context.Context, src client.Source) (err error) {
		pf, ok := src.(client.WorkspaceAPI)
		switch {
		case !ok:
			return client.ErrUnsupported
		case key == wayEmpty:
			dir, err = pf.MakeFolder(ctx, "", dir, git)
		default:
			dir, err = pf.CloneRepo(ctx, "", url, dir)
		}
		return err
	}, func(err error) {
		n.busy.Set(false)
		if err != nil {
			n.err.Set(nui.ErrText(err))
			return
		}
		n.done(dir)
	})
}

// cloneDest is the folder a clone goes to when none is given: the
// repository's name under ~/Projects.
func cloneDest(url string) string {
	name := strings.TrimSuffix(path.Base(strings.TrimRight(strings.TrimSpace(url), "/")), ".git")
	if name == "" || name == "." || name == "/" {
		name = "repo"
	}
	return "~/Projects/" + name
}

// ways are the three, the one picked unfolded under its row.
func (n *newProject) ways() {
	k := nui.Tok()
	ui.For(n.list, func(w way) string { return w.key }, func(w way) {
		on := func() bool { return n.way.Get() == w.key }
		ui.ButtonBase().Style(s.MinWidth(0), s.MinHeight(40), s.Padding(4, 10), s.Gap(10), s.Radius(nui.RBtn), s.Justify(s.Start), s.Align(s.Center), s.Hover(s.Background(k.Hover))).
			Label(nui.T(w.label)).Expanded(on).Children(func() {
			nui.Icon(w.icon, 16).Style(s.TextColor(k.Text2))
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Text(nui.T(w.label)).Style(s.FontSize(nui.FSSm), s.FontWeight(500), s.TextColor(k.Text), s.SingleLine(true))
				ui.Text(nui.T(w.hint)).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true))
			})
		}).OnClick(func() { n.pick(w.key) })
		ui.Show(on, n.fields)
	})
}

// fields are the way's picked: where, and the button that makes it.
func (n *newProject) fields() {
	key := n.way.Peek()
	verb := map[string]string{wayFolder: nui.T("Add"), wayEmpty: nui.T("Create"), wayClone: nui.T("Clone")}[key]
	filled := func() bool {
		return strings.TrimSpace(n.path.Get()) != "" || key == wayClone && strings.TrimSpace(n.url.Get()) != ""
	}
	submit := func() {
		if ui.Untrack(filled) && !n.busy.Peek() {
			n.make()
		}
	}
	// Nothing is typed under a folder dialog.
	ui.Show(func() bool { return !n.asking.Get() && !(key == wayFolder && n.fp.IsOpen()) }, func() {
		ui.Column().Style(s.Gap(6), s.Padding(10, 12), s.Radius(nui.RBtn), s.Background(nui.Tok().Well)).Children(func() {
			ph := func() string { return "~/Projects/my-app" }
			if key == wayClone {
				nui.SectLabel(nui.T("Repository URL"))
				nui.TextBox(n.url, "https://github.com/owner/repo.git").OnSubmit(submit).AutoFocus().Style(s.Font(nui.Mono))
				ph = func() string { return cloneDest(n.url.Get()) }
				nui.SectLabel(nui.T("Into the folder"))
			} else {
				nui.SectLabel(nui.T("Folder"))
			}
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				box := nui.TextBox(n.path, ph).OnSubmit(submit).Style(s.Font(nui.Mono), s.Grow(1), s.MinWidth(0))
				if key != wayClone {
					box.AutoFocus()
				}
				n.fp.Buttons(func() string { return "" }, n.path.Get, func(dir string) { n.path.Set(dir) })
			})
			if key == wayEmpty {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(nui.T("Initialize a git repository")).Style(s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text), s.Grow(1))
					nui.Toggle(n.git, nil).Label(nui.T("Initialize a git repository"))
				})
			}
			errLine(n.err)
			ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
				nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Disabled(n.busy).OnClick(n.fold)
				nui.Btn(verb, "", nui.BtnDefault, nui.BtnSm).Disabled(func() bool { return n.busy.Get() || !filled() }).OnClick(submit)
			})
		})
	})
}

// ProjectField is the project choice every start shares: the projects, and
// at the end the ways to a new one (n), which unfold under the field; with
// no project yet they show there by themselves. proj is the chosen
// project's folder; whatever else is filled in is left alone, and
// cancelling changes nothing.
func ProjectField(p *nui.Page, proj func() string, n *newProject, set func(dir string)) {
	const newWay = "\x00" // before a way's key: not a project, it gets one
	none := func() bool { return proj() == "" && len(Projects(p.Workspace())) == 0 }
	opts := func() []nui.Option {
		var opts []nui.Option
		at, known := proj(), false
		for _, pr := range Projects(p.Workspace()) {
			opts = append(opts, nui.Option{Value: pr.Path, Label: pr.Name, Hint: pr.Path})
			known = known || pr.Path == at
		}
		if at != "" && !known {
			// A folder picked that is not a project yet.
			opts = append(opts, nui.Option{Value: at, Label: filepath.Base(at), Hint: at})
		}
		for _, w := range n.list() {
			opts = append(opts, nui.Option{Value: newWay + w.key, Label: nui.T(w.label), Icon: w.icon})
		}
		return opts
	}
	ui.Show(none, n.ways, func() {
		nui.Dropdown(proj, opts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Choose a project")}, func(v string) {
			if key, ok := strings.CutPrefix(v, newWay); ok {
				n.fold()
				n.pick(key)
				return
			}
			n.fold()
			set(v)
		})
		ui.DynamicOn(n.way.Get, func(way string) {
			if way != "" {
				n.fields()
			}
		})
	})
}
