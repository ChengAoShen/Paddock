package session

import (
	"context"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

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

// openFork asks which program and model the fork runs.
func (cv *convo) openFork() {
	d := cv.d()
	a := d.Agent
	seat := ui.NewSignalFunc(client.Agent{Program: a.Program, ProgramName: a.ProgramName, Icon: a.Icon, Model: a.Model, Status: client.StatusIdle}, nil)
	cv.app.OpenDialog(func(open *ui.Signal[bool]) {
		nui.Modal(open, nui.T("Fork the conversation"), 440, func(func()) {
			nui.Faint(nui.T("A new conversation with its own copy of the files"))
			seatFields(cv.p, seat)
		}, nui.DialogFoot(nui.T("Fork"), nui.BtnPrimary, nil, func() {
			open.Set(false)
			in := forkInput(d, seat.Peek())
			goTo(cv.p, func(ctx context.Context, src client.Source) (string, error) {
				t, err := teamOps(src)
				if err != nil {
					return "", err
				}
				return t.Fork(ctx, cv.id, in)
			})
		}))
	})
}
