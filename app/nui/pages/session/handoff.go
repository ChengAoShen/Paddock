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
		// Beside, as a column of its own: this one stays in view.
		if b.Clicked() && !openBesideOrGo(p, id) {
			p.Go("/session/" + id)
		}
		b.Children(func() {
			nui.Icon(c, "history", 12).TextColor(k.Text3)
			ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1)
			ui.Box(c).TextColor(k.Text3).Children(func() { nui.Icon(c, "chevron.right", 11) })
		})
	})
}

// openBesideOrGo opens id in a column beside the one shown, where the
// conversations are columns (the desktop), and reports whether it did.
func openBesideOrGo(p *nui.Page, id string) bool {
	if p.Phone || nui.OpenBeside == nil {
		return false
	}
	nui.OpenBeside(p.App, id)
	return true
}

// handedOn takes the composer's place in a conversation handed off: one
// line, "Handed off to X: continue there ›", which opens X.
func handedOn(c *ui.Context, p *nui.Page, a client.Agent) {
	k := nui.Tok(c)
	label := nui.T("Handed off: continue in the conversation that took it over")
	if a.HandedToName != "" {
		label = nui.T("Handed off to {0}: continue there", a.HandedToName)
	}
	to := a.HandedTo
	if to == "" && a.Role == client.RoleHistory {
		to = a.ParentID // the Hub's history sits under its successor
	}
	ui.Row(c).Justify(ui.Center).FillWidth().Children(func() {
		b := ui.ButtonBase(c).Gap(4).Padding(6, 12).Radius(nui.RBtn).Shrink(1).MinWidth(0).Label(label)
		if b.Hovered() && to != "" {
			b.Background(k.Hover)
		}
		if b.Clicked() && to != "" {
			p.Go("/session/" + to)
		}
		b.Children(func() {
			nui.Icon(c, "arrow.right", 12).TextColor(k.Text3)
			ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text2).Shrink(1)
			if to != "" {
				ui.Box(c).TextColor(k.Text3).Children(func() { nui.Icon(c, "chevron.right", 11) })
			}
		})
	})
}
