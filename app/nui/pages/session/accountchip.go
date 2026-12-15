package session

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The account chip in the conversation's header (0.0.22): which account a
// direct conversation runs on and how much its tightest window has left
// ("Claude · A · 5h 38% left"), or, through the gateway, the model, the
// way and the account the gateway used last ("sol · via gateway ·
// ChatGPT C"). A direct conversation's chip opens a menu: move to another
// account of the vendor from the next turn on, or back to automatic.

// accountChipText is the chip's words; "" when there is nothing to say.
func accountChipText(d *client.SessionDetail, w *client.Workspace) string {
	a := d.Agent
	if a.Role == client.RoleSubagent {
		return ""
	}
	if a.Direct {
		acc := a.Account
		if acc == nil {
			return ""
		}
		s := nui.VendorName(a.Program, a.ProgramName) + " · " + chipAccountName(acc.Label, acc.Own)
		if acct := accountOf(w, acc.Key); acct != nil {
			if q, ok := client.TightestQuota(acct, time.Now()); ok {
				left := max(0, 100-int(q.UsedPercent+0.5))
				s += " · " + nui.T("{0} {1}% left", windowShort(q.Kind), left)
			}
		}
		if acc.Pinned {
			s += " · " + nui.T("pinned")
		}
		return s
	}
	if a.Only != "" || !client.RoutesByModel(a.Program) {
		return ""
	}
	s := nui.ProgramModelName(client.ModelLabel(d.Models, a.Model))
	if s == "" {
		s = a.Model
	}
	s += " · " + nui.T("via gateway")
	if d.Account != "" {
		s += " · " + d.Account
	}
	return s
}

// chipAccountName is an account in the chip: its label, 本机登录 for the
// program's own login.
func chipAccountName(label string, own bool) string {
	if own || label == "" {
		return nui.T("Own login")
	}
	return label
}

// windowShort names a window kind in the chip: 5h, week.
func windowShort(kind string) string {
	switch kind {
	case "5h":
		return "5h"
	case "week":
		return nui.T("week")
	}
	return kind
}

// accountOf is w's account with id ("provider/account").
func accountOf(w *client.Workspace, id string) *client.Account {
	if w == nil || id == "" {
		return nil
	}
	for i := range w.Accounts {
		if w.Accounts[i].ID == id {
			return &w.Accounts[i]
		}
	}
	return nil
}

// accountChip draws the chip; on a direct conversation of a vendor with
// several accounts it opens the account menu.
func accountChip(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace) {
	text := accountChipText(d, w)
	if text == "" {
		return
	}
	a := d.Agent
	if a.Direct && a.Account != nil {
		nui.WatchUsage(c, p.App) // its percent left stays fresh while shown
	}
	if p.Phone {
		// words of the line, no taller than it: the choice is the
		// desktop's
		ui.Text(c.Key("acct-chip"), text).FontSize(nui.FSXs).TextColor(nui.Tok(c).Text3).SingleLine().Shrink(1).MinWidth(0)
		return
	}
	b := ui.ButtonBase(c.Key("acct-chip")).Gap(2).Shrink(1).MinWidth(0).Label(text).Tooltip(text)
	b.Children(func() {
		nui.Chip(c, "", text).Shrink(1).MinWidth(0)
	})
	acc := a.Account
	if !a.Direct || acc == nil || (acc.Kind != "claude" && acc.Kind != "codex") {
		return
	}
	pick, ok := client.DirectFor(w, acc.Kind)
	chooser, can := p.App.Backend().Source().(client.AccountChooser)
	if !ok || !can || len(pick.Accounts) < 2 || !nui.Can(w, "full") {
		return
	}
	id := a.ID
	choose := func(key string) {
		p.App.Do(func(ctx context.Context, s client.Source) error {
			return chooser.SetSessionAccount(ctx, id, key)
		}, nil)
	}
	b.PopoverMenuButton(func(m *ui.Menu) {
		for _, x := range pick.Accounts {
			name := chipAccountName(x.Label, x.Own)
			label := nui.T("Next turn: {0}", name)
			if x.Key() == acc.Key {
				label = nui.T("Keep {0}", name)
			}
			if !x.Usable {
				label += " · " + nui.T("used up")
			}
			if m.Item(label).Checked(acc.Pinned && x.Key() == acc.Key || acc.Next == x.Key()).Chosen() {
				choose(x.Key())
			}
		}
		m.Separator()
		if m.Item(nui.T("Automatic")).Checked(!acc.Pinned && acc.Next == "").Chosen() {
			choose("auto")
		}
	}, nui.MenuLook(c, ui.PopoverMenuButtonOptions{}))
}
