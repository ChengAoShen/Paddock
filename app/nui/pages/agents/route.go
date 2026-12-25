package agents

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Ways a new session of an agent reaches its models (the defaults' Pool
// and Direct). Claude Code and Codex always go through the quota pool
// (0.0.23); any other program runs on its own sign-in (direct) unless
// the person wired it to the pool.
const (
	wayPool   = "pool"
	wayDirect = "direct"
)

func wayOf(d client.AgentDefault, id string) string {
	switch {
	case client.RoutesByModel(id): // Claude Code and Codex: always the pool (0.0.23)
		return wayPool
	case d.Pool && !d.Direct:
		return wayPool
	case d.Direct:
		return wayDirect
	}
	return wayPool
}

// setWay sets agent id's defaults d to way: leaving the pool puts a model
// of the pool's back to the program's own name for it, or its own default
// (the program's own sign-in cannot run the others).
func setWay(d *client.AgentDefault, id, way string) {
	d.Direct, d.Pool, d.Switch = way == wayDirect, way == wayPool, false
	if way != wayPool && !client.RoutesByModel(id) {
		d.Model = client.OwnModel(id, d.Model)
	}
}

// defaultModels are the models the default-model picker of agent id
// offers: through the pool every one it can run (client.RunnableModels),
// otherwise only the program's own.
func defaultModels(w *client.Workspace, id string, d client.AgentDefault) []client.ModelInfo {
	if wayOf(d, id) == wayPool || client.RoutesByModel(id) {
		return client.RunnableModels(w, id) // the model decides the way
	}
	return client.OwnModels(w, id)
}

// routeChoice is the two ways a new session of the program (not Claude
// Code or Codex: they always go through the pool) can reach its models,
// with one honest line under the one chosen: the quota pool, or direct on
// the agent's own sign-in.
func (d *panel) routeChoice() {
	ui.Column().Style(s.Gap(4), s.MaxWidth(420)).Children(func() {
		nui.Seg(d.way, wayOpts(), d.takeWay).Label(nui.T("Models through"))
		nui.Faint(func() string { return wayLine(d.way()) })
	})
}

func wayOpts() []nui.Option {
	return []nui.Option{{Value: wayDirect, Label: nui.T("Own sign-in")}, {Value: wayPool, Label: nui.T("Quota pool")}}
}

func (d *panel) takeWay(way string) { d.save(func(x *client.AgentDefault) { setWay(x, d.pr.ID, way) }) }

// way is how the program reaches its models.
func (d *panel) way() string { return wayOf(d.cur(), d.pr.ID) }

// wayLine says what a way means, honestly.
func wayLine(way string) string {
	if way == wayDirect {
		return nui.T("Uses its own sign-in, not the pool")
	}
	return nui.T("Uses the pool, switching when an account runs out")
}

func setupKey(id string) string { return "agent-setup:" + id }

// wiring says how a program other than Claude Code and Codex is wired: not
// yet to the pool it is to use, or still to the pool it left (the 恢复 of
// PLAN-0.0.23 A5, with what putting it back does); and Set up, the sheet
// that wires it.
func (d *panel) wiring() {
	id, busy := d.pr.ID, ui.NewSignal(false)
	at := nui.Load(d.p.Page, setupKey(id), func(ctx context.Context, src client.Source) (*client.AgentSetup, error) {
		ops, ok := src.(client.LocalAgents)
		if !ok {
			return nil, client.ErrUnsupported
		}
		return ops.AgentSetup(ctx, id)
	})
	putBack := func() { // 恢复: Paddock's wiring of its settings put back
		busy.Set(true)
		d.failed.Set("")
		d.p.App.DoErr(func(ctx context.Context, src client.Source) error {
			ops, ok := src.(client.LocalAgents)
			if !ok {
				return client.ErrUnsupported
			}
			_, err := ops.SetUpAgent(ctx, id, "restore", "")
			return err
		}, func(err error) {
			busy.Set(false)
			if err != nil {
				d.failed.Set(nui.ErrText(err))
			}
			d.p.App.Reload(setupKey(id))
		})
	}
	left := func() bool { v := at.Value(); return v != nil && d.way() == wayDirect && v.Wired }
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		nui.ShownLine(func() string {
			switch v := at.Value(); {
			case v == nil:
			case left():
				return restoreLine(v.Restore)
			case d.way() == wayPool && v.Wireable && !v.Gateway:
				return nui.T("Not wired to the pool yet")
			case d.way() == wayPool && !v.Wireable:
				return v.Note
			}
			return ""
		}, nil, s.FontSize(nui.FSXs), s.TextColor(nui.Tok().Text3))
		ui.Show(left, func() {
			fit(d.p, nui.Btn(nui.T("Put back"), "", nui.BtnDefault, nui.BtnSm)).Disabled(busy).OnClick(putBack)
		})
		fit(d.p, nui.Btn(nui.T("Set up"), "", nui.BtnDefault, nui.BtnSm)).OnClick(func() { openSetup(d.p.Page, d.pr, nil) })
	})
}

// restoreLine is what putting a wiring back does, by AgentSetup.Restore.
func restoreLine(state string) string {
	switch state {
	case "safe":
		return nui.T("Its settings still point at the pool; putting them back restores them as they were")
	case "changed":
		return nui.T("Its settings still point at the pool and were changed since; only Paddock's part goes back")
	case "incomplete":
		return nui.T("Its settings still point at the pool; Paddock's record is incomplete, so only its part goes back")
	}
	return nui.T("Its settings still point at the pool")
}
