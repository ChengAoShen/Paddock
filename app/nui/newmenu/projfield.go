package newmenu

import (
	"context"
	"path/filepath"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The project field's two last entries: they are not projects, they get
// one (the first run has none, and must not be a dead end).
const (
	pfOpen  = "\x00open"
	pfEmpty = "\x00empty"
)

// ProjectField is the project choice every start shares: the projects, and
// at the end "Open a folder…" and "New empty folder…", which pick a folder
// in the folder browser (fp) right there. *proj is the chosen project's
// folder; a folder picked becomes the choice, whatever else is filled in
// is left alone; cancelling the browser changes nothing. The caller draws
// fp.Dialog (the New menu's layer does).
func ProjectField(c *ui.Context, p *nui.Page, w *client.Workspace, key string, proj *string, fp *nui.FolderPicker) ui.Element {
	var opts []nui.Option
	known := false
	for _, pr := range Projects(w) {
		opts = append(opts, nui.Option{Value: pr.Path, Label: pr.Name, Hint: pr.Path})
		known = known || pr.Path == *proj
	}
	if *proj != "" && !known {
		// A folder picked that is not a project yet.
		opts = append(opts, nui.Option{Value: *proj, Label: filepath.Base(*proj), Hint: *proj})
	}
	if fp.Available(p, w, "") {
		opts = append(opts,
			nui.Option{Value: pfOpen, Label: nui.T("Open a folder…"), Icon: "folder"},
			nui.Option{Value: pfEmpty, Label: nui.T("New empty folder…"), Icon: "plus"})
	}
	v := *proj
	d := nui.Dropdown(c.Key(key), &v, opts, nui.DropdownOpts{Field: true, Placeholder: nui.T("Choose a project")})
	if !d.Changed() {
		return d
	}
	switch v {
	case pfOpen:
		fp.Open(p, w, "", "", func(dir string) { *proj = dir })
	case pfEmpty:
		fp.Open(p, w, "", "", func(dir string) { makeEmpty(p, dir, proj) })
	default:
		*proj = v
	}
	return d
}

// makeEmpty makes the folder dir on the Hub's machine and makes it the
// choice; an error is the App's toast, the choice stays as it was.
func makeEmpty(p *nui.Page, dir string, proj *string) {
	var made string
	p.App.DoErr(func(ctx context.Context, src client.Source) error {
		pf, ok := src.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		var err error
		made, err = pf.MakeFolder(ctx, "", dir, false)
		return err
	}, func(err error) {
		if err == nil && made != "" {
			*proj = made
		}
	})
}
