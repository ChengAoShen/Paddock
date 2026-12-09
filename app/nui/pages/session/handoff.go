package session

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A conversation that took over another's work (a hand-off) starts with
// one line, "Handed over from X ›", which opens the earlier conversation:
// it is this one's history, not a teammate (the tree leaves it out).

// from is a conversation handed off to this one.
type from struct{ ID, Name string }

// handedFrom are the conversations handed off to this one, oldest first.
func handedFrom(d *client.SessionDetail, w *client.Workspace) []from {
	if w == nil {
		return nil
	}
	var out []from
	for _, a := range w.Agents {
		if a.ID != d.Agent.ID && (a.HandedTo == d.Agent.ID || a.Role == client.RoleHistory && a.ParentID == d.Agent.ID) {
			name := nui.RoleName(a)
			if a.ProgramName != "" {
				name += " · " + a.ProgramName
			}
			out = append(out, from{a.ID, name})
		}
	}
	return out
}

// handedLine is the line that opens the conversation handed off to this.
func handedLine(c *ui.Context, p *nui.Page, id, name string) {
	k := nui.Tok(c)
	label := nui.T("Handed over from {0}", name)
	ui.Row(c).Justify(ui.Center).Children(func() {
		b := ui.ButtonBase(c).Gap(4).Padding(2, 10).Radius(nui.RBtn).Shrink(1).MinWidth(0).Label(label).Tooltip(nui.T("Open the earlier conversation"))
		if b.Hovered() {
			b.Background(k.Hover)
		}
		if b.Clicked() {
			p.Go("/session/" + id)
		}
		b.Children(func() {
			nui.Icon(c, "history", 12).TextColor(k.Text3)
			ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1)
			ui.Box(c).TextColor(k.Text3).Children(func() { nui.Icon(c, "chevron.right", 11) })
		})
	})
}
