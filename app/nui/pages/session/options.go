package session

import (
	"context"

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
	if pageStateOf(p.App).pillFold >= 1 {
		return // in the "…" menu (optionsPill)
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
	if pageStateOf(p.App).pillNarrow {
		tip = nui.T("Effort: {0}", label) // only the icon shows: the tooltip names the level
	}
	if !known {
		tip += " · " + nui.T("Set by the agent")
	}
	note := nui.T(o.Description)
	if note != "" {
		tip += " · " + note
	}
	b := pill(p.App, c, nui.T("Effort: {0}", label), false).Disabled(!may).Tooltip(tip)
	if p.Phone {
		pillAt(p.App, b, d.Agent.ID, "effort")
	}
	b.Children(func() {
		nui.Icon(c, "psychology", 13)
		if !pageStateOf(p.App).pillNarrow { // narrow, the icon: the row has the model to fit
			ui.Text(c, label).FontSize(nui.FSSm).SingleLine().Shrink(1)
		}
		nui.Icon(c, "chevron.down", 12)
	})
	if !may {
		return
	}
	menu, _, _ := effortMenu(p, d)
	b.PopoverMenuButton(menu, nui.MenuLook(c))
}

// effortMenu is the effort levels' menu and the level in force as the
// pill says it; false for an agent that reports none. The effort pill's,
// and a phone's "…" menu's when the pill is folded into it.
func effortMenu(p *nui.Page, d *client.SessionDetail) (func(m *ui.Menu), string, bool) {
	o, ok := client.EffortOption(d.Options)
	levels := client.EffortLevels(o)
	label, shows := effortText(p, d)
	if !ok || !shows {
		return nil, "", false
	}
	def := ""
	if w := p.App.Workspace(); w != nil {
		def = w.Defaults[d.Agent.Program].Effort
	}
	cur, known := client.EffortInForce(o, d.Agent.Effort, def)
	note := nui.T(o.Description)
	id := d.Agent.ID
	return func(m *ui.Menu) {
		for _, ch := range levels {
			if m.Item(nui.AgentChoice(ch.Value, ch.Name)).Radio(known && ch.Value == cur.Value).Chosen() {
				setConfig(p, id, o.ID, ch.Value)
			}
		}
		if note != "" {
			m.Separator()
			m.Item(note).Disabled(true)
		}
	}, label, true
}

// optionsPill is the "⋯" of the agent's remaining settings, listed as the
// agent reports them: a select opens its choices, a boolean toggles (fast
// mode, Codex's collaboration mode…). Nothing when there are none. On a
// phone it has first the pills its row had no room for (pillFold): the
// permission mode and the effort, each opening its own menu.
func optionsPill(c *ui.Context, p *nui.Page, d *client.SessionDetail, may bool) {
	opts := client.OtherOptions(d.Options)
	var folded []func(m *ui.Menu)
	if pageStateOf(p.App).pillFold >= 2 && !bypassOn(p, d) {
		a := withPending(p.App, d.Agent)
		_, label, _ := modeLook(a)
		build := modeMenu(p, a)
		folded = append(folded, func(m *ui.Menu) {
			m.Submenu(nui.T("Permission mode"), build).Trailing(label)
		})
	}
	if pageStateOf(p.App).pillFold >= 1 {
		if build, label, ok := effortMenu(p, d); ok {
			folded = append(folded, func(m *ui.Menu) {
				m.Submenu(nui.T("Reasoning effort"), build).Trailing(label)
			})
		}
	}
	if len(opts) == 0 && len(folded) == 0 {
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
		for _, f := range folded {
			f(m)
		}
		if len(folded) > 0 && len(opts) > 0 {
			m.Separator()
		}
		for _, o := range opts {
			o := o
			if o.Type == "boolean" {
				if m.Item(nui.T(o.Name)).Checked(o.On).Subtitle(nui.T(o.Description)).Chosen() {
					setConfig(p, id, o.ID, !o.On)
				}
				continue
			}
			m.Submenu(nui.T(o.Name), func(m *ui.Menu) {
				for _, ch := range o.Choices {
					if m.Item(nui.AgentChoice(ch.Value, ch.Name)).Radio(ch.Value == o.Value).Trailing(ch.Group).Chosen() {
						setConfig(p, id, o.ID, ch.Value)
					}
				}
			}).Trailing(nui.AgentChoice(o.Value, o.Label()))
		}
	}
	if pageStateOf(p.App).pillPhone {
		// 44 square to touch, the 28 circle to see.
		b.Size(44, 44).Border(0, k.Hairline).Margin(-8, -4).Draw(func(p *ui.Painter, r ui.Rect) {
			p.Stroke(ui.Rect{X: r.X + (r.W-28)/2 + .5, Y: r.Y + (r.H-28)/2 + .5, W: 27, H: 27}, k.Hairline, 14, 1)
		})
	}
	b.Children(func() {
		nui.Icon(c, "more", 14)
		if may {
			buttonMenu(p.App, c, b, "options:"+d.Agent.ID, menu) // above the button, right-aligned (SPEC §4)
		}
	})
}

// setConfig sets one of the agent's config options on the session.
func setConfig(p *nui.Page, id, option string, value any) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		co, ok := s.(client.SessionAPI)
		if !ok {
			return client.ErrUnsupported
		}
		return co.SetConfig(ctx, id, option, value)
	}, func() { p.App.Reload("session:" + id) })
}

// handedOff reports whether the session was handed off: its work goes on
// in another, and it is not switched, resumed or handed off again.
func handedOff(d *client.SessionDetail) bool { return d.Agent.HandedTo != "" }
