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
// reports none. What the agent says of the option (Claude Code through
// the built-in driver takes a new effort only when it next starts) is the
// pill's tooltip and the menu's last line.
func effortPill(c *ui.Context, p *nui.Page, d *client.SessionDetail, may bool) {
	o, ok := client.EffortOption(d.Options)
	if !ok || len(o.Choices) == 0 {
		return
	}
	label := o.Label()
	if label == "" {
		label = nui.T("Effort")
	}
	tip := nui.T("Reasoning effort")
	note := nui.T(o.Description)
	if note != "" {
		tip += " · " + note
	}
	b := pill(c, nui.T("Effort")+": "+label, false).Disabled(!may).Tooltip(tip)
	b.Children(func() {
		nui.Icon(c, "psychology", 13)
		ui.Text(c, label).FontSize(nui.FSSm).SingleLine().Shrink(1)
		nui.Icon(c, "chevron.down", 12)
	})
	if !may {
		return
	}
	id := d.Agent.ID
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, ch := range o.Choices {
			if m.Item(ch.Name).Radio(ch.Value == o.Value).Chosen() {
				setConfig(p, id, o.ID, ch.Value)
			}
		}
		if note != "" {
			m.Separator()
			m.Item(note).Disabled(true)
		}
	})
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
	b.Children(func() { nui.Icon(c, "more", 14) })
	if !may {
		return
	}
	id := d.Agent.ID
	b.PopoverMenuButton(func(m *ui.Menu) {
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
					if m.Item(ch.Name).Radio(ch.Value == o.Value).Trailing(ch.Group).Chosen() {
						setConfig(p, id, o.ID, ch.Value)
					}
				}
			}).Trailing(o.Label())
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
	switch d.Agent.Status {
	case client.StatusStopped, client.StatusError, client.StatusDone, client.StatusQueued:
		return false
	}
	for _, m := range d.Models {
		if m.Value == model {
			return true
		}
	}
	return false
}
