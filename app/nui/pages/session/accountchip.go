package session

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The account chip in the conversation's header: through the gateway, the
// model, the way and the account the gateway used last ("sol · via
// gateway · ChatGPT C"). 0.0.22's chip of a direct conversation, with its
// menu of accounts, is gone with direct conversations (0.0.23).

// accountChipText is the chip's words; "" when there is nothing to say.
func accountChipText(d *client.SessionDetail, w *client.Workspace) string {
	a := d.Agent
	if a.Role == client.RoleSubagent || a.Direct || a.Only != "" || !client.RoutesByModel(a.Program) {
		return ""
	}
	s := nui.ProgramModelName(client.ModelLabel(d.Models, a.Model))
	if s == "" {
		s = a.Model
	}
	// no word for the way: Claude Code and Codex always go through the
	// quota pool (0.0.23)
	if d.Account != "" {
		s += " · " + d.Account
	}
	return s
}

// accountChip draws the chip.
func accountChip(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace) {
	text := accountChipText(d, w)
	if text == "" {
		return
	}
	if p.Phone {
		// words of the line, no taller than it
		ui.Text(c.Key("acct-chip"), text).FontSize(nui.FSXs).TextColor(nui.Tok(c).Text3).SingleLine().Shrink(1).MinWidth(0)
		return
	}
	b := ui.ButtonBase(c.Key("acct-chip")).Gap(2).Shrink(1).MinWidth(0).Label(text).Tooltip(text)
	b.Children(func() {
		nui.Chip(c, "", text).Shrink(1).MinWidth(0)
	})
}
