package routing

import (
	"context"
	"errors"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The groups: the automatic ones first (each can be customised, a tier
// or a model pinned, and reset), then the person's own, which are made,
// edited and deleted here. A group is members with one of the gateway's
// strategies, or difficulty tiers: there is no other strategy language.

// groupRow is a group as its row says it.
type groupRow struct {
	id, line              string
	automatic, customised bool
}

// groups is the groups' card (SPEC §7): a row each, the automatic ones
// first. Hovering a row lights its path in the flow; clicking it opens the
// drawer, where it is changed, tried and deleted. New group opens the same
// drawer.
func (p *page) groups() {
	k := nui.Tok()
	rows := nui.PickList(p.Page, func(w *client.Workspace) []groupRow {
		var out []groupRow
		for _, g := range w.Groups {
			out = append(out, groupRow{g.ID, groupLine(g), g.Automatic, g.Customised})
		}
		return out
	})
	kit.Card().Style(s.Gap(2)).Children(func() {
		kit.Row().Children(func() {
			ui.Text(nui.T("Groups")).Style(s.FontWeight(600), s.TextColor(k.Text))
			nui.Info(nui.T("Groups"), nui.T("One name for several models. Open one to set its candidates, how to pick and when to move on"))
			ui.Spacer()
			ui.Show(p.edit, func() {
				nui.Btn(nui.T("New group"), "plus", nui.BtnDefault, nui.BtnSm).OnClick(func() { p.openGroup(newEditor()) })
			})
		})
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() { nui.Faint(nui.T("No groups")) })
		ui.For(rows, func(r groupRow) string { return r.id }, p.groupRow)
	})
}

// groupRow is one group in the list: its name, what kind it is and how
// many candidates it has. Without full permission the row only lights its
// path: it opens nothing.
func (p *page) groupRow(r groupRow) {
	k := nui.Tok()
	name := r.id
	ui.ButtonBase().Style(s.Padding(8), s.Gap(10), s.Radius(8), s.Justify(s.Start), s.Align(s.Center), s.Hover(s.Background(k.Hover))).
		Label(func() string {
			if p.edit() {
				return nui.T("Open {0}", name)
			}
			return name
		}).
		OnHover(func(in bool) {
			if in {
				p.lit.Set(r.id)
			} else if p.lit.Peek() == r.id {
				p.lit.Set("")
			}
		}).
		OnClick(func() {
			for _, g := range p.App.Workspace().Groups {
				if g.ID == r.id && p.edit() {
					p.openGroup(editorFor(g, groupMode(g)))
				}
			}
		}).Children(func() {
		nui.Icon("arrow.triangle.branch", 14).Style(s.TextColor(k.Text3), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Text(name).Style(s.Font(nui.Mono), s.FontSize(nui.FSSm), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
				if r.automatic {
					kit.Chip(nui.T("Automatic"))
				}
				if r.customised {
					kit.Chip(nui.T("Customised"))
				}
			})
			ui.Text(r.line).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text2), s.SingleLine(true))
		})
		ui.Show(p.edit, func() { nui.Icon("chevron.right", 12).Style(s.TextColor(k.Text3), s.NoShrink(true)) })
	})
}

// groupMode is how a group's drawer edits it: an automatic group's pins,
// or the person's own group.
func groupMode(g client.Group) string {
	if g.Automatic {
		return "pin"
	}
	return "edit"
}

// groupLine is a group's row's second line: what it does and how many
// candidates it has.
func groupLine(g client.Group) string {
	var head string
	switch {
	case g.Automatic:
		head = nui.T("Automatic")
		if h := client.AutomaticHints["group/"+g.ID]; h != "" {
			head = nui.T(h)
		}
	case g.Tiers != nil:
		head = nui.T("By difficulty")
	default:
		name := strategyName[g.Strategy]
		if name == "" {
			name = "Smart quota savings"
		}
		head = nui.T(name)
	}
	if n := len(g.Models); n > 0 && g.Tiers == nil && !g.Automatic {
		head += " · " + nui.T("{0} candidates", n)
	}
	return head
}

// usesOf is where a group is chosen in the app: agent programs'
// defaults and conversations running on it.
func usesOf(w *client.Workspace, id string) []string {
	ref := "group/" + id
	var out []string
	for _, pr := range w.Programs {
		if w.Defaults[pr.ID].Model == ref {
			out = append(out, nui.T("{0}'s default", pr.Name))
		}
	}
	n := 0
	for _, a := range w.Agents {
		if a.Model == ref {
			switch a.Status {
			case client.StatusDone, client.StatusStopped, client.StatusError:
			default:
				n++
			}
		}
	}
	if n > 0 {
		out = append(out, nui.T("{0} running conversations", n))
	}
	return out
}

// groupsOf does something with the source as what changes groups.
func groupsOf(src client.Source, do func(client.QuotaRoutingAPI) error) error {
	api, ok := src.(client.QuotaRoutingAPI)
	if !ok {
		return client.ErrUnsupported
	}
	return do(api)
}

// deleteConfirm asks before group id goes, naming what uses it; gone runs
// once it went.
func (p *page) deleteConfirm(id string, cancel, gone func()) {
	k := nui.Tok()
	refused := ui.NewSignal[*client.InUse](nil) // the Hub's own list of what uses it
	uses := func() []string {
		out := usesOf(p.Workspace(), id)
		if x := refused.Get(); x != nil {
			out = append(out, x.UsedBy...)
		}
		return out
	}
	used := func() bool { return len(uses()) > 0 }
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Text(nui.T("Delete group/{0}?", id)).Style(s.FontWeight(600), s.TextColor(k.Text))
		ui.Text(func() string {
			if used() {
				return nui.T("It is in use: {0}. Those requests will find no model.", strings.Join(uses(), ", "))
			}
			return nui.T("Nothing uses it now.")
		}).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2), s.When(used, s.TextColor(k.RedFG)))
		ui.Row().Style(s.Gap(8), s.Justify(s.End)).Children(func() {
			nui.Btn(nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).OnClick(cancel)
			nui.Btn(func() string {
				if refused.Get() != nil {
					return nui.T("Delete anyway")
				}
				return nui.T("Delete group/{0}", id) // not "Delete": the button that asked says that
			}, "trash", nui.BtnDestroy, nui.BtnSm).OnClick(func() {
				force := refused.Peek() != nil
				var inUse *client.InUse
				p.App.Do(func(ctx context.Context, src client.Source) error {
					return groupsOf(src, func(api client.QuotaRoutingAPI) error {
						err := api.DeleteGroup(ctx, id, force)
						if errors.As(err, &inUse) {
							return nil // shown here, not as a toast
						}
						return err
					})
				}, func() {
					if inUse != nil {
						refused.Set(inUse)
						return
					}
					gone()
					p.App.Toast(nui.T("Deleted group/{0}", id))
				})
			})
		})
	})
}
