package session

import (
	"context"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// effortNow is the agent's reasoning effort option, its levels, and the
// level in force: what the agent reports, else what the session started
// with, else Paddock's default for the agent. Never "default"; known is
// false when none tells it.
func (cv *convo) effortNow() (o client.ConfigOption, levels []client.ConfigChoice, cur client.ConfigChoice, known, ok bool) {
	d := cv.d()
	o, ok = client.EffortOption(d.Options)
	if levels = client.EffortLevels(o); !ok || len(levels) == 0 {
		return o, nil, cur, false, false
	}
	def := ""
	if w := cv.w(); w != nil {
		def = w.Defaults[d.Agent.Program].Effort
	}
	cur, known = client.EffortInForce(o, d.Agent.Effort, def)
	return o, levels, cur, known, true
}

// effortText is the effort pill's label, and whether it shows.
func (cv *convo) effortText() (string, bool) {
	_, _, cur, known, ok := cv.effortNow()
	switch {
	case !ok:
		return "", false
	case !known:
		return nui.T("Auto"), true // none chosen and the agent does not tell its own: short, the tooltip says more
	}
	return nui.AgentChoice(cur.Value, cur.Name), true
}

// effortPill is the agent's reasoning effort (its thought_level config
// option), beside the model and the mode; nothing for an agent that reports
// none. What the agent says of the option, when it says anything, is the
// pill's tooltip and the menu's last line.
func (cv *convo) effortPill(look *ui.Memo[pillLook]) {
	type face struct {
		label, tip string
		short      bool
	}
	ui.DynamicOn(func() face {
		l := look.Get()
		o, _, _, known, ok := cv.effortNow()
		if !ok || l.noEffort {
			return face{}
		}
		label, _ := cv.effortText()
		tip := nui.T("Reasoning effort")
		if l.effort {
			tip = nui.T("Effort: {0}", label) // only the icon shows: the tooltip names the level
		}
		if !known {
			tip += " · " + nui.T("Set by the agent")
		}
		if note := nui.T(o.Description); note != "" {
			tip += " · " + note
		}
		return face{label, tip, l.effort}
	}, func(f face) {
		if f.label == "" {
			return // none, or in the "…" menu (optionsPill)
		}
		nui.MenuButton(cv.pill(nui.T("Effort: {0}", f.label), false).Tooltip(f.tip).Children(pillFace("psychology", f.label, f.short)), cv.effortMenu)
	})
}

// effortMenu is the effort levels' menu: the effort pill's, and the "…"
// menu's when the pill is folded into it.
func (cv *convo) effortMenu(m *nui.Menu) {
	o, levels, cur, known, _ := cv.effortNow()
	for _, ch := range levels {
		m.Item(nui.AgentChoice(ch.Value, ch.Name)).Checked(known && ch.Value == cur.Value).OnClick(func() { cv.setConfig(o.ID, ch.Value) })
	}
	if note := nui.T(o.Description); note != "" {
		m.Separator()
		m.Item(note).Disabled(true)
	}
}

// optionsPill is the "⋯" of the agent's remaining settings, listed as the
// agent reports them: a select opens its choices, a boolean toggles (fast
// mode, Codex's collaboration mode…). Nothing when there are none. It has
// first the pills the row had no room for: the permission mode and the
// effort, each opening its own menu.
func (cv *convo) optionsPill(look *ui.Memo[pillLook]) {
	k := nui.Tok()
	folded := func() (mode, effort bool) {
		l := look.Get()
		_, has := cv.effortText()
		return l.noMode, l.noEffort && has
	}
	ui.Show(func() bool {
		mode, effort := folded()
		return mode || effort || len(client.OtherOptions(cv.d().Options)) > 0
	}, func() {
		b := ui.ButtonBase().Style(s.Width(28), s.Height(28), s.Radius(14), s.BorderWidth(1), s.BorderColor(k.Hairline), s.Align(s.Center), s.Justify(s.Center), s.TextColor(k.Text2), s.NoShrink(true),
			s.Hover(s.Background(k.Hover), s.TextColor(k.Text))).Label(nui.T("Agent options")).Tooltip(nui.T("Agent options")).Children(func() { nui.Icon("more", 14) })
		// Above the button, right-aligned (SPEC §4).
		nui.MenuButton(b, func(m *nui.Menu) {
			if mode, effort := folded(); mode || effort {
				if mode {
					_, label, _ := modeLook(cv.modeAgent())
					m.Submenu(nui.T("Permission mode"), cv.modeMenu).Trailing(label)
				}
				if effort {
					label, _ := cv.effortText()
					m.Submenu(nui.T("Reasoning effort"), cv.effortMenu).Trailing(label)
				}
				if len(client.OtherOptions(cv.d().Options)) > 0 {
					m.Separator()
				}
			}
			for _, o := range client.OtherOptions(cv.d().Options) {
				cv.optionItem(m, o)
			}
		}, nui.MenuOpts{Placement: ui.Placement{Side: ui.SideTop, Align: s.End}})
	})
}

func (cv *convo) optionItem(m *nui.Menu, o client.ConfigOption) {
	if o.Type == "boolean" {
		m.Item(nui.T(o.Name)).Checked(o.On).Sub(nui.T(o.Description)).OnClick(func() { cv.setConfig(o.ID, !o.On) })
		return
	}
	m.Submenu(nui.T(o.Name), func(m *nui.Menu) {
		for _, ch := range o.Choices {
			m.Item(nui.AgentChoice(ch.Value, ch.Name)).Checked(ch.Value == o.Value).Trailing(ch.Group).OnClick(func() { cv.setConfig(o.ID, ch.Value) })
		}
	}).Trailing(nui.AgentChoice(o.Value, o.Label()))
}

// setConfig sets one of the agent's config options on the session.
func (cv *convo) setConfig(option string, value any) {
	cv.session(func(ctx context.Context, api client.SessionAPI) error {
		return api.SetConfig(ctx, cv.id, option, value)
	})
}
