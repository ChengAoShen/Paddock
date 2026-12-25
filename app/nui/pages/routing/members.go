package routing

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// memberDrag is the value a candidate row drags: its index.
type memberDrag int

// members is the candidates in order (SPEC §7): each a model and an
// account of it (any, or one), dragged into place or moved up and down,
// removed; one more added.
func (d *drawer) members() {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.For(func() []int {
			out := make([]int, len(d.get().members))
			for i := range out {
				out[i] = i
			}
			return out
		}, func(i int) int { return i }, d.member)
		nui.Btn(nui.T("Add a model"), "plus", nui.BtnGhost, nui.BtnSm).Style(s.AlignSelf(s.Start)).OnClick(func() {
			d.set(func(e *editor) { e.members, e.accts = append(e.members, ""), append(e.accts, "") })
		})
	})
}

func (d *drawer) member(i int) {
	k := nui.Tok()
	part := func(of func(e editor) []string) func() string {
		return func() string {
			if l := of(d.get()); i < len(l) {
				return l[i]
			}
			return ""
		}
	}
	model, acct := part(func(e editor) []string { return e.members }), part(func(e editor) []string { return e.accts })
	accounts := func() []nui.Option { return accountOpts(model(), d.p.Workspace().Accounts) }
	last := func() bool { return i >= len(d.get().members)-1 }
	move := func(from, to int) { d.set(func(e *editor) { e.move(from, to) }) }
	dragging, over := ui.NewSignal(false), ui.NewSignal(false)
	row := ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Radius(6), s.When(dragging, s.Opacity(.5)), s.When(over, s.Shadow(s.BoxShadow{Y: -2, Color: k.Accent}))).
		Label(nui.T("Candidate {0}", i+1)).Drag(memberDrag(i)).OnDragging(dragging.Set).
		OnDragOver(func(f memberDrag, in bool) { over.Set(in && int(f) != i) }).
		OnDrop(func(f memberDrag, _ ui.Point) { move(int(f), i) })
	// Up and down keep their places in every row (the first has no up, the
	// last no down), so the rows line up.
	step := func(icon, label string, to int, shown func() bool) {
		ui.Show(shown, func() { nui.IconBtn(icon, label, 12).OnClick(func() { move(i, to) }) }, func() { ui.Box().Style(s.Width(26), s.Height(26), s.NoShrink(true)) })
	}
	row.Children(func() {
		nui.Icon("drag", 14).Style(s.TextColor(k.Text3), s.NoShrink(true))
		nui.ModelPicker(model, d.models, nui.T("Choose a model"), 190, func(v string) {
			d.set(func(e *editor) {
				e.members[i] = v
				if !slices.ContainsFunc(accountOpts(v, d.p.App.Workspace().Accounts), func(o nui.Option) bool { return o.Value == e.accts[i] }) {
					e.accts[i] = "" // its model changed: any account
				}
			})
		}).Style(s.NoShrink(false), s.MinWidth(0))
		// The account keeps its words ("任一账号" was cut to "任—…"); the
		// model's name gives way instead.
		ui.Show(func() bool { return len(accounts()) > 1 }, func() {
			nui.Dropdown(acct, accounts, nui.DropdownOpts{Small: true, Width: 118}, func(v string) { d.set(func(e *editor) { e.accts[i] = v }) }).Style(s.NoShrink(true))
		})
		step("chevron.up", nui.T("Move up"), i-1, func() bool { return i > 0 && len(d.get().members) > 0 })
		step("chevron.down", nui.T("Move down"), i+1, func() bool { return !last() })
		ui.Show(func() bool { return len(d.get().members) > 1 }, func() {
			nui.IconBtn("xmark", nui.T("Remove"), 12).OnClick(func() {
				d.set(func(e *editor) { e.members, e.accts = slices.Delete(e.members, i, i+1), slices.Delete(e.accts, i, i+1) })
			})
		})
	})
}

// accountOpts are the accounts a candidate of model ref can be held to:
// any, then each account of its provider. A group has none to choose.
func accountOpts(ref string, accounts []client.Account) []nui.Option {
	pid, _, ok := strings.Cut(ref, "/")
	if !ok || pid == "group" {
		return nil
	}
	out := []nui.Option{{Value: "", Label: nui.T("Any account")}}
	for _, a := range accounts {
		if a.Provider != pid {
			continue
		}
		id := strings.TrimPrefix(a.ID, pid+"/")
		label := a.Label
		if a.Mask != "" {
			label += " " + a.Mask
		}
		if label == "" {
			label = id
		}
		out = append(out, nui.Option{Value: id, Label: label})
	}
	return out
}
