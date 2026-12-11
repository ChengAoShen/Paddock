package newtask

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The new project's folder is a path on the machine the agents run on (the
// Hub's, or a node's): the picker is the one nui.FolderPicker the Graph's
// "＋ New" shares. A typed path is always taken, listed or not.

// pickMachine is the machine the new project's folder is on: the first
// agent's device, else the Hub.
func pickMachine(w *client.Workspace, f *form) (device, name string) {
	if ms := f.flat(); len(ms) > 0 {
		device = ms[0].Device
	}
	return device, nui.FolderMachine(w, device)
}

// browseButton opens the picker beside the path's field.
func browseButton(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	dev, _ := pickMachine(w, f)
	f.pick.Buttons(c, p, w, dev, f.newPath, func(path string) { f.newPath = path })
}

// pickerDialog is the folder picker over the page.
func pickerDialog(c *ui.Context, p *nui.Page, w *client.Workspace, f *form) {
	f.pick.Dialog(c, p, w)
}

// folderErrText says in one plain line why a folder of machine could not
// be listed or used.
func folderErrText(err error, machine string) string { return nui.FolderErrText(err, machine) }
