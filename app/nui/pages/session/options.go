package session

import (
	"context"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── The agent's own settings ────────────────────────────────

// effortPill is the agent's reasoning effort (its thought_level config
// option), beside the model and the mode; nothing for an agent that
// reports none. What the agent says of the option, when it says
// anything, is the pill's tooltip and the menu's last line.
func effortPill(c *ui.Context, p *nui.Page, d *client.SessionDetail, may bool) {
	o, ok := client.EffortOption(d.Options)
	levels := client.EffortLevels(o)
	if !ok || len(levels) == 0 {
		return
	}
	// The level in force: what the agent reports, else what the session
	// started with, else Paddock's default for the agent. Never "default".
	def := ""
	if w := p.App.Workspace(); w != nil {
		def = w.Defaults[d.Agent.Program].Effort
	}
	cur, known := client.EffortInForce(o, d.Agent.Effort, def)
	label := nui.AgentChoice(cur.Value, cur.Name)
	if !known {
		label = nui.T("Auto") // none chosen and the agent does not tell its own: short, the tooltip says more
	}
	tip := nui.T("Reasoning effort")
	if !known {
		tip += " · " + nui.T("Set by the agent")
	}
	note := nui.T(o.Description)
	if note != "" {
		tip += " · " + note
	}
	b := pill(c, nui.T("Effort: {0}", label), false).Disabled(!may).Tooltip(tip)
	if p.Phone {
		b.Shrink(0)
	}
	b.Children(func() {
		nui.Icon(c, "psychology", 13)
		if !p.Phone { // a phone shows the icon: the row has the model to fit
			ui.Text(c, label).FontSize(nui.FSSm).SingleLine().Shrink(1)
		}
		nui.Icon(c, "chevron.down", 12)
	})
	if !may {
		return
	}
	id := d.Agent.ID
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, ch := range levels {
			if m.Item(nui.AgentChoice(ch.Value, ch.Name)).Radio(known && ch.Value == cur.Value).Chosen() {
				setConfig(p, id, o.ID, ch.Value)
			}
		}
		if note != "" {
			m.Separator()
			m.Item(note).Disabled(true)
		}
	}, nui.MenuLook(c))
}

// optionsPill is the "⋯" of the agent's remaining settings, listed as the
// agent reports them: a select opens its choices, a boolean toggles (fast
// mode, Codex's collaboration mode…). Nothing when there are none.
func optionsPill(c *ui.Context, p *nui.Page, d *client.SessionDetail, may bool) {
	opts := client.OtherOptions(d.Options)
	if len(opts) == 0 {
		return
	}
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Size(28, 28).Radius(14).Border(1, k.Hairline).Center().TextColor(k.Text2).Shrink(0).
		Disabled(!may).Label(nui.T("Agent options")).Tooltip(nui.T("Agent options"))
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	id := d.Agent.ID
	menu := func(m *ui.Menu) {
		for _, o := range opts {
			o := o
			if o.Type == "boolean" {
				if m.Item(o.Name).Checked(o.On).Subtitle(o.Description).Chosen() {
					setConfig(p, id, o.ID, !o.On)
				}
				continue
			}
			m.Submenu(o.Name, func(m *ui.Menu) {
				for _, ch := range o.Choices {
					if m.Item(nui.AgentChoice(ch.Value, ch.Name)).Radio(ch.Value == o.Value).Trailing(ch.Group).Chosen() {
						setConfig(p, id, o.ID, ch.Value)
					}
				}
			}).Trailing(nui.AgentChoice(o.Value, o.Label()))
		}
	}
	if pillPhone {
		// 44 square to touch, the 28 circle to see.
		b.Size(44, 44).Border(0, k.Hairline).Margin(-8, -8).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Stroke(ui.Rect{X: r.X + (r.W-28)/2 + .5, Y: r.Y + (r.H-28)/2 + .5, W: 27, H: 27}, k.Hairline, 14, 1)
		})
	}
	b.Children(func() {
		nui.Icon(c, "more", 14)
		if may {
			pillMenu(c, b, "options", menu)
		}
	})
}

// setConfig sets one of the agent's config options on the session.
func setConfig(p *nui.Page, id, option string, value any) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		co, ok := s.(client.ConfigOps)
		if !ok {
			return client.ErrUnsupported
		}
		return co.SetConfig(ctx, id, option, value)
	}, func() { p.App.Reload("session:" + id) })
}

// ownsModel reports whether the session's agent offers model itself and
// runs, so the model can be switched in place (the agent's own model
// option) instead of by a handoff.
func ownsModel(d *client.SessionDetail, model string) bool {
	if !agentRuns(d) {
		return false
	}
	for _, m := range d.Models {
		if m.Value == model {
			return true
		}
	}
	return false
}

// agentRuns reports whether the session's agent is there to switch.
func agentRuns(d *client.SessionDetail) bool {
	switch d.Agent.Status {
	case client.StatusStopped, client.StatusError, client.StatusDone, client.StatusQueued:
		return false
	}
	return true
}

// switchesInPlace reports whether the running session switches to model
// in place: a row of its own, the row that runs one of the pool's models
// (client.ModelRowFor), or any pool model through a built-in driver
// (client.PoolModelInPlace). Any other model is a handoff to a new
// session started on it, which an adapter takes at launch.
func switchesInPlace(d *client.SessionDetail, model string) bool {
	if !agentRuns(d) {
		return false
	}
	if ownsModel(d, model) {
		return true
	}
	if _, ok := client.ModelRowFor(d.Models, model); ok {
		return true
	}
	if _, ok := client.SameModelRow(d.Models, model); ok && client.PoolModelInPlace(d.Agent) {
		return true
	}
	return strings.Contains(model, "/") && client.PoolModelInPlace(d.Agent)
}

// handedOff reports whether the session was handed off: its work goes on
// in another, and it is not switched, resumed or handed off again.
func handedOff(d *client.SessionDetail) bool { return d.Agent.HandedTo != "" }
