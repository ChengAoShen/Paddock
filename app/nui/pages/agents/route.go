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

// setWay sets d to way: leaving direct clears Switch too, which alone
// would hold sessions to the vendor's accounts.
func setWay(d *client.AgentDefault, way string) {
	d.Direct, d.Switch = way != wayPool, way == wayOnly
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
			save(func(d *client.AgentDefault) { setWay(d, way) })
		}
		nui.Faint(c, wayLine(way, vendor))
	})
}

// wayLine says what a way means, honestly.
func wayLine(way, vendor string) string {
	switch way {
	case wayOnly:
		return nui.T("Through the gateway, but only on your own {0} accounts: when one runs out the next takes over. No other vendor is used.", vendor)
	case wayDirect:
		return nui.T("Skips the gateway: the agent's own sign-in, as if Paddock weren't there. No routing, no switching accounts, usage not counted per session.")
	}
	return nui.T("Through the gateway: routed to the pool's accounts and models, switching when one runs out.")
}
