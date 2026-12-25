// Package routing is the native Routing & groups page: where requests
// go (the flow), the groups, the automatic ones first, a dry run of a
// request, when the gateway switches accounts, and its recent decisions.
package routing

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

func init() {
	nui.Register(nui.PageDef{Head: "routing", Title: "Routing", MaxWidth: 100000, PhoneLeadRow: true, View: view})
}

// strategyName are the strategies' names, English.
var strategyName = map[string]string{"": "Smart quota savings", "smart": "Smart quota savings", "order": "Strict order", "rotate": "Round robin", "usage": "Least used first", "pace": "Steady quota usage"}

// tiers are the difficulty tiers, in order, with their names.
var tiers = [][2]string{{"light", "Light tier"}, {"standard", "Standard tier"}, {"heavy", "Heavy tier"}}

var tierName = map[string]string{"light": "Light tier", "standard": "Standard tier", "heavy": "Heavy tier"}

// page is the page while it shows.
type page struct {
	*nui.Page
	window *ui.Signal[string] // the flow's time range, kept between visits
	lit    *ui.Signal[string] // the group hovered in the list (SPEC §7): its path is lit
}

// canEdit: this machine is the Hub, or a device with full permission on
// one that has the routing routes. Otherwise the page only shows.
func canEdit(w *client.Workspace) bool {
	return (w.Hub.Perm == "" || w.Hub.Perm == "full") && !w.Hub.OldRouting
}

func (p *page) edit() bool { w := p.Workspace(); return w != nil && canEdit(w) }

// now is the workspace as it is, for what is made of it once.
func (p *page) now() *client.Workspace { return ui.Untrack(p.App.Workspace) }

func view(np *nui.Page) {
	p := &page{Page: np, lit: ui.NewSignal(""),
		window: nui.StateOf(np.App, "pages.routing.window", func() *ui.Signal[string] { return ui.NewSignal("1h") })}
	ui.Column().Children(p.draw)
}

func (p *page) draw() {
	np := p.Page
	k := nui.Tok()
	menu := p.portMenu() // the import and export ⋯, nil when the source has none
	more := func() {
		if menu != nil {
			ui.Show(p.edit, func() { nui.MenuButton(nui.IconBtn("more", nui.T("More"), 18), menu, nui.MenuEnd) })
		}
	}
	if !p.Phone {
		head := nui.PageHeadTip(nui.T("Routing"), nui.T("One name for several models; the right one is picked for you"), nil, more)
		if menu != nil {
			ui.Show(p.edit, func() { nui.ContextMenu(head, menu) }) // right-click: the ⋯ menu
		}
	}
	ui.Show(func() bool { return p.Workspace() == nil }, func() { nui.Loading() }, func() {
		if p.Phone {
			// The import / export ⋯ on the title's row, not alone under
			// the flow.
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				nui.LeadChip(np)
				nui.PhoneTitle(np, nui.T("Routing"))
				ui.Spacer()
				more()
			})
		}
		nui.ShownLine(func() string {
			switch w := p.Workspace(); {
			case w.Hub.OldRouting:
				return nui.T("Update Paddock on {0} to manage routing from here", w.Hub.Name)
			case !canEdit(w):
				return nui.T("Changing routing needs full permission on {0}", w.Hub.Name)
			}
			return ""
		}, nil, s.FontSize(nui.FSSm), s.TextColor(k.Text3), s.Margin(0, 0, 12, 0))
		// The sections (SPEC §7): where requests go, the groups, the
		// recent requests. The accounts are the Quotas page's.
		ui.Show(nui.Pick(np, func(w *client.Workspace) bool { return len(w.Accounts) == 0 }), func() {
			kit.Card().Style(s.Margin(0, 0, 22, 0)).Children(func() {
				ui.Row().Style(s.Wrap(true), s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.Text(nui.T("Add a subscription and requests are routed to it automatically.")).Style(s.TextColor(k.Text), s.Grow(1), s.Basis(240))
					ui.Show(p.edit, func() {
						nui.Btn(nui.T("Add subscription"), "plus", nui.BtnPrimary, nui.BtnSm).OnClick(func() { p.Go("/quotas?add=1") })
					})
				})
			})
		}, p.flow)
		// The groups and the recent requests side by side (1 : 1.4), one
		// under the other where the page is narrow.
		ui.Row().Style(s.Wrap(true), s.Gap(16), s.Align(s.Start)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Basis(groupsW), s.MinWidth(0)).Children(p.groups)
			ui.Column().Style(s.Grow(1.4), s.Basis(logW), s.MinWidth(0)).Children(p.recent)
		})
	})
}

// The least widths of the groups and of the recent requests side by side.
const (
	groupsW = 320
	logW    = 460
)

// whyText is the gateway's fixed reason for a pick, in the UI language;
// any other text is shown as it came.
func whyText(r string) string {
	var n int
	if _, err := fmt.Sscanf(r, "failover: %d earlier tries failed", &n); err == nil {
		return nui.T("failover: {0} earlier tries failed", n)
	}
	if by, ok := strings.CutPrefix(r, "first by "); ok && by != "" {
		name := strategyName[by]
		if name == "" {
			name = by
		}
		return nui.T("first by {0}", nui.T(name))
	}
	switch r {
	case "session sticky (prompt cache)", "earlier accounts resting or lacking the model":
		return nui.T(r)
	}
	return r
}
