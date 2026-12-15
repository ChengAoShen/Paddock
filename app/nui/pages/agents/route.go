package agents

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// switchable are the agents whose direct conversations move between
// their vendor's accounts (agentd accounts.go): Claude Code and Codex.
var switchable = map[string]bool{"claude": true, "codex": true}

// Ways a new session of an agent reaches its models (the defaults' Pool
// and Direct). Since 0.0.22 there are two: direct, where for Claude Code,
// Codex and Antigravity the model decides (their own vendor's models
// direct, the rest through the gateway), and the quota pool for every
// model. "only" (the vendor's accounts through the gateway) is no more:
// a direct conversation moves between them by itself.
const (
	wayPool   = "pool"
	wayDirect = "direct"
)

func wayOf(d client.AgentDefault, id string) string {
	switch {
	case d.Pool && !d.Direct:
		return wayPool
	case d.Direct, client.RoutesByModel(id):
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
	direct := nui.T("Direct sign-in")
	if client.RoutesByModel(id) {
		direct = nui.T("By model")
	}
	opts := []nui.Option{{Value: wayDirect, Label: direct}, {Value: wayPool, Label: nui.T("Quota pool")}}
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
		nui.Faint(c, wayLineFor(id, way, vendor))
	})
}

// wayLineFor is wayLine for agent id: a program the model routes says so.
func wayLineFor(id, way, vendor string) string {
	if way == wayDirect && client.RoutesByModel(id) {
		if switchable[id] {
			return nui.T("Its own models direct, on your {0} accounts, the next when one runs out; other vendors' models through the gateway", vendor)
		}
		return nui.T("Its own models direct, on this machine's sign-in; other vendors' models through the gateway")
	}
	return wayLine(way, vendor)
}

// wayLine says what a way means, honestly.
func wayLine(way, vendor string) string {
	switch way {
	case wayDirect:
		return nui.T("Uses its own sign-in, not the pool")
	}
	return nui.T("Uses the pool, switching when an account runs out")
}
