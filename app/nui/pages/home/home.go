// Package home renders the workspace Overview.
package home

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "home", Title: "Overview", View: view})
}

// state is the Overview's, which its widgets share, kept while the app
// runs.
type state struct {
	// comp is the line to the Secretary Bot (the shared compact composer).
	comp *nui.MiniComposer
	// sent are the messages its conversation does not show yet; sending:
	// one is on its way (botsend.go).
	sent    *ui.Signal[[]botSent]
	sending bool
	seq     int
	toEnd   func()           // shows the end of the Bot widget's messages
	nudged  *ui.Signal[bool] // the quota reminder was dismissed
}

func homeState(a *nui.App) *state {
	return nui.StateOf(a, "home", func() *state {
		return &state{comp: nui.NewMiniComposer(), sent: ui.NewSignalFunc([]botSent(nil), nil), toEnd: func() {}, nudged: ui.NewSignal(false)}
	})
}

func view(p *nui.Page) {
	ui.Column().Style(style.Gap(14)).Children(func() {
		ui.Show(func() bool { return p.Workspace() == nil }, func() { nui.Loading() }, func() {
			gs := gridStateOf(p.App)
			head(p, gs)
			quotaNudge(p)
			firstRun(p)
			widgetGrid(p, gs)
		})
	})
}

// head is the page's title, Edit, and in edit mode the bar: add a widget,
// reset to the default, done.
func head(p *nui.Page, gs *gridState) {
	edit := func() { gs.editing.Set(true) }
	buttons := func() {
		ui.Show(gs.editing, func() { editButtons(p, gs) }, func() {
			nui.Btn(nui.T("Edit"), "edit", nui.BtnDefault, nui.BtnSm).OnClick(edit)
		})
	}
	if !p.Phone {
		nui.PageHead(nui.T("Overview"), "", buttons)
		return
	}
	// The system's bar shows the title (the tab's name): the page does not
	// draw it again. Edit is the bar's button; the editing buttons stay in
	// the page.
	row := func(end func()) {
		ui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(8)).Children(func() {
			nui.PhoneTitle(p, nui.T("Overview"))
			ui.Spacer()
			end()
		})
	}
	ui.Show(gs.editing, func() { row(func() { editButtons(p, gs) }) }, func() {
		if p.BarAction(nui.T("Edit"), "edit", edit) {
			nui.PhoneTitle(p, nui.T("Overview"))
			return
		}
		row(func() { nui.Btn(nui.T("Edit"), "edit", nui.BtnDefault, nui.BtnSm).OnClick(edit) })
	})
}

func editButtons(p *nui.Page, gs *gridState) {
	if !p.Phone {
		// How to move and resize floats from the bar, not a grey line
		// under the title (SPEC §11.3).
		kit.HowItWorks(nui.T("Drag to move (widgets of the same size swap) · drag the corner to resize"))
	}
	btn := func(label, icon string, kind nui.BtnKind) ui.Element {
		b := nui.Btn(label, icon, kind, nui.BtnSm)
		if p.Phone {
			b.Style(style.Height(nui.PhoneTap))
		}
		return b
	}
	btn(nui.T("Add widget"), "plus", nui.BtnDefault).OnClick(func() { gallery(p) })
	btn(nui.T("Reset to default"), "", nui.BtnDefault).OnClick(func() {
		p.App.SaveSettings(func(s *nui.Settings) { resetLayout(s, p.Phone) })
	})
	btn(nui.T("Done"), "", nui.BtnPrimary).OnClick(func() {
		gs.editing.Set(false)
		gs.drag.Set(nil)
	})
}
