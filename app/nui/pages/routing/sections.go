package routing

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The Quotas page shows this page's parts as its sections ③ and ④
// (0.0.22: "额度" and "路由" are one page; the sidebar has one entry).
// /routing still opens this page by itself, for the links that name it.

func init() {
	nui.RegisterPart("routing.borrowing", Borrowing)
	nui.RegisterPart("routing.borrowing.menu", BorrowingMenu)
	nui.RegisterPart("routing.flow", FlowChart)
}

// stateOf is this page's state, shared with the Quotas page's sections.
func stateOf(p *nui.Page) *state {
	return nui.StateOf(p.App, "pages.routing", func() *state { return &state{} })
}

// Borrowing is the Quotas page's ③: a conversation that picks another
// vendor's model or an automatic group goes through the gateway; these
// are the groups it picks by and the recent requests it sent.
func Borrowing(c *ui.Context, p *nui.Page, w *client.Workspace) {
	st := stateOf(p)
	edit := canEdit(w)
	if edit {
		importDialog(c, p, w, &st.im)
	}
	ui.Row(c).Wrap().Gap(16).AlignItems(ui.Start).Children(func() {
		ui.Column(c).Grow(1).Basis(320).MinWidth(0).Children(func() { groupsSection(c, p, w, st, edit) })
		ui.Column(c).Grow(1.4).Basis(460).MinWidth(0).Children(func() { recentRequests(c, p, w, st) })
	})
}

// BorrowingMenu is the ⋯ of section ③: import and export the routing.
func BorrowingMenu(c *ui.Context, p *nui.Page, w *client.Workspace) {
	if canEdit(w) {
		moreMenu(c, p, w, &stateOf(p).im)
	}
}

// FlowChart is the Quotas page's ④: who asks → what → the model → the
// account, direct conversations drawn straight to their accounts.
func FlowChart(c *ui.Context, p *nui.Page, w *client.Workspace) {
	flowView(c, p, w, &stateOf(p).flow)
}
