package session

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// A conversation that took over another's work (a hand-off) starts with
// one line, "Handed over from X ›", which opens the earlier conversation:
// it is this one's history, not a teammate (the tree leaves it out).

// from is a conversation handed off to this one.
type from struct{ ID, Name string }

// handedFrom are the conversations handed off to a, oldest first.
func handedFrom(a client.Agent, w *client.Workspace) []from {
	if w == nil {
		return nil
	}
	var out []from
	for _, x := range w.Agents {
		if x.ID != a.ID && (x.HandedTo == a.ID || x.Role == client.RoleHistory && x.ParentID == a.ID) {
			name := nui.RoleName(x)
			if x.ProgramName != "" {
				name += " · " + x.ProgramName
			}
			out = append(out, from{x.ID, name})
		}
	}
	return out
}

// handedLine is the line that opens the conversation handed off to this.
func (cv *convo) handedLine(id string) {
	last := ""
	label := func() string {
		for _, h := range cv.bits.Get().Handed {
			if h.ID == id {
				last = h.Name
			}
		}
		return nui.T("Handed over from {0}", last)
	}
	ui.Row().Style(s.Justify(s.Center)).Children(func() {
		quietLink("history", label).Tooltip(nui.T("Open the earlier conversation")).OnClick(func() {
			// Beside, as a column of its own: this one stays in view.
			if cv.p.Phone {
				cv.p.Go("/session/" + id)
			} else {
				openBeside(cv.app, id)
			}
		})
	})
}

// quietLink is a quiet line that goes somewhere.
func quietLink(icon string, label func() string) ui.Element {
	k := nui.Tok()
	return ui.ButtonBase().Style(s.Gap(4), s.Padding(2, 10), s.Radius(nui.RBtn), s.Shrink(1), s.MinWidth(0), s.TextColor(k.Text3), s.FontSize(nui.FSXs), s.Hover(s.Background(k.Hover))).Label(label).Children(func() {
		nui.Icon(icon, 12)
		ui.Text(label).Style(s.SingleLine(true), s.Shrink(1))
		nui.Icon("chevron.right", 11)
	})
}

// handedOn takes the composer's place in a conversation handed off: one
// line, "Handed off to X: continue there ›", which opens X.
func (cv *convo) handedOn() {
	to := func() string {
		a := cv.ag.Get()
		if a.HandedTo == "" && a.Role == client.RoleHistory {
			return a.ParentID // the Hub's history sits under its successor
		}
		return a.HandedTo
	}
	ui.Row().Style(s.Justify(s.Center), s.Width(s.Fill)).Children(func() {
		quietLink("arrow.right", func() string {
			if name := cv.ag.Get().HandedToName; name != "" {
				return nui.T("Handed off to {0}: continue there", name)
			}
			return nui.T("Handed off: continue in the conversation that took it over")
		}).Style(s.Padding(6, 12), s.FontSize(nui.FSSm), s.TextColor(nui.Tok().Text2)).OnClick(func() {
			if id := to(); id != "" {
				cv.p.Go("/session/" + id)
			}
		})
	})
}
