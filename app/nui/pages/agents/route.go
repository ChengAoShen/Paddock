package agents

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// switchable are the agents whose own accounts the gateway can switch
// between (agentd's switchKinds): Claude Code and Codex.
var switchable = map[string]bool{"claude": true, "codex": true}

// Ways a new session of an agent reaches its models (the defaults'
// Direct and Switch).
const (
	wayPool   = "pool"
	wayOnly   = "only"
	wayDirect = "direct"
)

func wayOf(d client.AgentDefault, id string) string {
	switch {
	case !d.Direct:
		return wayPool
	case d.Switch && switchable[id]:
		return wayOnly
	}
	return wayDirect
}

// setWay sets agent id's defaults d to way: leaving direct clears Switch
// too, which alone would hold sessions to the vendor's accounts; leaving
// the pool puts a model of the pool's back to the program's own name for
// it, or its own default (the program's own sign-in cannot run the
// others, and the Hub would send such a default through the pool).
func setWay(d *client.AgentDefault, id, way string) {
	d.Direct, d.Switch = way != wayPool, way == wayOnly
	if way != wayPool {
		d.Model = client.OwnModel(id, d.Model)
	}
}

// defaultModels are the models the default-model picker of agent id
// offers: through the pool every one it can run (client.RunnableModels),
// otherwise only the program's own.
func defaultModels(w *client.Workspace, id string, d client.AgentDefault) []client.ModelInfo {
	if wayOf(d, id) == wayPool {
		return client.RunnableModels(w, id)
	}
	return client.OwnModels(w, id)
}

// routeChoice is the three ways a new session of agent id can reach its
// models, with one honest line under the one chosen: the quota pool, the
// vendor's own accounts through the gateway (Claude Code and Codex), or
// direct on the agent's own sign-in. On a phone it is one 44pt field, like
// the editor's others.
func routeChoice(c *ui.Context, p *nui.Page, w *client.Workspace, id string, cur client.AgentDefault, save func(func(*client.AgentDefault))) {
	name := id
	for _, pr := range w.Programs {
		if pr.ID == id {
			name = pr.Name
		}
	}
	vendor := nui.VendorName(id, name)
	opts := []nui.Option{{Value: wayPool, Label: nui.T("Quota pool")}}
	if switchable[id] {
		opts = append(opts, nui.Option{Value: wayOnly, Label: nui.T("{0} accounts only", vendor)})
	}
	opts = append(opts, nui.Option{Value: wayDirect, Label: nui.T("Direct sign-in")})
	way := wayOf(cur, id)
	col := ui.Column(c).Gap(4).MaxWidth(420)
	if p.Phone {
		col.WidthPercent(100).MaxWidth(1e5)
	}
	col.Children(func() {
		var changed bool
		if p.Phone {
			changed = fit(p, nui.Dropdown(c, &way, opts, nui.DropdownOpts{Field: true})).Changed()
		} else {
			changed = nui.Seg(c, &way, opts).Label(nui.T("Models through")).Changed()
		}
		if changed {
			save(func(d *client.AgentDefault) { setWay(d, id, way) })
		}
		nui.Faint(c, wayLine(way, vendor))
	})
}

// wayLine says what a way means, honestly.
func wayLine(way, vendor string) string {
	switch way {
	case wayOnly:
		return nui.T("Only your own {0} accounts, the next when one runs out", vendor)
	case wayDirect:
		return nui.T("Uses its own sign-in, not the pool")
	}
	return nui.T("Uses the pool, switching when an account runs out")
}
