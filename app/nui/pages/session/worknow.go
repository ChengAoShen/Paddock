package session

import (
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// While the agent works, the composer's bottom row says so, small and
// quiet, between its pills and its button: a pulsing dot and "Working for
// 4 min 42 s · Running go test", cut to the room there; the whole line is
// its tooltip. The round button is Stop then (while the draft is empty).
// No bar of its own lies between the conversation and the composer.

// composerWork is the working line in the composer's row; it takes the
// row's spare room (it is the row's spacer). On a phone the row has no
// room for words beside its pills: the pulsing dot alone (the line is its
// label), the round Stop beside it.
func composerWork(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	k := nui.Tok(c)
	items := d.Items
	c.After(time.Second)
	now := time.Now()
	text := workText(st.dir, items, now)
	col := k.Text3
	if retryText(items, now) != "" {
		col = k.OrangeFG
	}
	// Basis 0: the line takes only the room the pills leave.
	box := ui.Row(c).Gap(6).AlignItems(ui.Center).Justify(ui.End).MinWidth(0).Basis(0).Grow(1).Shrink(1).Label(nui.T("Work"))
	if p.Phone {
		box.Basis(-1).Grow(0).Shrink(0).Label(text)
	}
	box.Children(func() {
		line := ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Shrink(1).Tooltip(text)
		line.Children(func() {
			dot := ui.Box(c).Size(6, 6).Radius(3).Background(k.Accent).Shrink(0)
			if col == k.OrangeFG {
				dot.Background(k.Orange)
			}
			dot.Opacity(0.35 + 0.65*dot.Loop("pulse", 1400*time.Millisecond, ui.Bounce(ui.EaseInOut)))
			if !p.Phone {
				ui.Text(c, text).FontSize(nui.FSXs).TextColor(col).SingleLine().Shrink(1).MinWidth(0)
			}
		})
		// With a draft the round button is Send: Stop is a small one here.
		if !st.comp.empty() {
			b := nui.IconBtn(c, "stop", nui.T("Stop"), 13).Shrink(0)
			if !p.Phone {
				b.Tooltip(nui.T("Stop") + " (Esc)")
			}
			if b.Clicked() {
				control(p, d.Agent.ID, "cancel")
			}
		}
	})
}

// stopBtn is the composer's round Stop while the agent works and nothing
// is typed (Esc does the same).
func stopBtn(c *ui.Context, p *nui.Page, d *client.SessionDetail) {
	b := roundBtn(c, "stop", nui.T("Stop"), false)
	if !p.Phone {
		b.Tooltip(nui.T("Stop") + " (Esc)")
	}
	if b.Clicked() {
		control(p, d.Agent.ID, "cancel")
	}
}
