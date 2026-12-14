package home

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/newmenu"
)

// firstRunState is the start card's form.
type firstRunState struct{ form newmenu.FirstTask }

// firstRun is the Overview's start card while there is no conversation at
// all: where to begin, so the first screen is not a grid of empty widgets.
// It takes a first task (a project, a program, a prompt) in place, opens a
// project, or looks at the sample workspace. It draws nothing once a
// conversation exists, and on a device that may not start work.
func firstRun(c *ui.Context, p *nui.Page, w *client.Workspace) {
	if len(w.Tasks) > 0 || !nui.Can(w, "full") {
		return
	}
	st := nui.StateOf(p.App, "home.firstrun", func() *firstRunState { return &firstRunState{} })
	k := nui.Tok(c)
	nui.Card(c.Key("first-run")).Padding(16).Gap(10).MaxWidth(720).Children(func() {
		ui.Text(c, nui.T("Start your first task")).FontSize(nui.FSH2).Bold().TextColor(k.Text)
		nui.Faint(c, nui.T("Pick a project, say what to do, and an agent gets to work. Everything it does shows up here."))
		st.form.Draw(c, p, w, "first-form", func(id string) { p.Go("/session/" + id) })
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if nui.Btn(c, nui.T("Open a project"), "folder", nui.BtnDefault, nui.BtnSm).Clicked() {
				p.App.OpenNew(nui.NewAt{Pane: "folder"})
			}
			if p.App.Platform().Sample {
				if nui.Btn(c, nui.T("Look around a sample workspace first"), "", nui.BtnGhost, nui.BtnSm).Clicked() {
					p.App.SetSource("mock")
				}
			}
		})
	})
}
