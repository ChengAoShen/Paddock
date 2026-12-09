package session

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// "Fork…" in the header's ⋯: a new conversation with its own copy of the
// files, on the same program and model, or on others chosen with the seat
// picker (what "Fork with another agent…" was).

// forkAsk is the Fork dialog's state (st.bg.fork).
type forkAsk struct {
	open bool
	seat client.Agent // the program and model the fork runs
}

func openFork(st *state, d *client.SessionDetail) {
	a := d.Agent
	st.bg.fork = &forkAsk{open: true, seat: client.Agent{Program: a.Program, ProgramName: a.ProgramName, Icon: a.Icon, Model: a.Model, Status: client.StatusIdle}}
}

// forkInput is what the fork asks for: the program and model only when
// they are not the conversation's.
func forkInput(d *client.SessionDetail, seat client.Agent) client.ForkInput {
	var in client.ForkInput
	if seat.Program != d.Agent.Program {
		in.Agent = seat.Program
	}
	if seat.Program != d.Agent.Program || seat.Model != d.Agent.Model {
		in.Model = seat.Model
	}
	return in
}

// forkDialog asks which program and model the fork runs.
func forkDialog(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail) {
	fa := st.bg.fork
	if fa == nil {
		return
	}
	k := nui.Tok(c)
	title := nui.T("Fork the conversation")
	nui.GuardDialog(c, &fa.open, nil, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.Scrim)
		panel.Width(440).Padding(20).Gap(14).Radius(nui.RCard).Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow).Label(title)
		panel.Children(func() {
			ui.Text(c, title).FontSize(nui.FSH2).FontWeight(600).TextColor(k.Text)
			nui.Faint(c, nui.T("A new conversation with its own copy of the files"))
			if ch := nui.SeatPicker(c.Key("seat"), p, nui.Seat{Agent: fa.seat, Step: true}, nui.SeatOpts{Fill: true}); ch.Action == nui.SeatWrite {
				fa.seat = client.Agent{Program: ch.Program, Model: ch.Model, Status: client.StatusIdle}
			}
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
					fa.open = false
				}
				if nui.Btn(c, nui.T("Fork"), "", nui.BtnPrimary, nui.BtnMd).Clicked() {
					fa.open = false
					in, id := forkInput(d, fa.seat), d.Agent.ID
					goTo(p, func(ctx context.Context, s client.Source) (string, error) {
						t, err := teamOps(s)
						if err != nil {
							return "", err
						}
						return t.Fork(ctx, id, in)
					})
				}
			})
		})
	})
	if !fa.open {
		st.bg.fork = nil
	}
}
