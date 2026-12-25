package session

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The line under the name: machine · account · context use, with Compact
// now from 80% (B22). What it leaves out is in its tooltip: the usage, the
// secrets masked, the branch, how it reaches its models.

func (cv *convo) metaLine() {
	k, p := nui.Tok(), cv.p
	small := s.Of(s.FontSize(nui.FSXs), s.TextColor(k.Text3), s.SingleLine(true))
	tip := nui.Pick(p, func(w *client.Workspace) string {
		d := cv.d()
		machine, here := nui.AgentMachine(w, d.Agent.Device)
		return metaTip(d, machine, here)
	})
	// Its height with or without Compact now: split headers stay level.
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0), s.Shrink(1), s.Height(metaH)).Children(func() {
		ui.Text(nui.Pick(p, func(w *client.Workspace) string {
			text, _ := nui.AgentMachine(w, cv.ag.Get().Device)
			if acc := accountOf(cv.d()); acc != "" {
				text += " · " + acc
			}
			return text
		})).Style(small, s.Shrink(1), s.MinWidth(0)).Tooltip(tip)
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			cv.contextUse()
			cv.compactButton()
		})
	})
}

// accountOf is the account the gateway used last for the conversation, as
// the header names it ("ChatGPT Pro"); "" when there is none to say.
func accountOf(d *client.SessionDetail) string {
	a := d.Agent
	if a.Role == client.RoleSubagent || a.Direct || a.Only != "" || !client.RoutesByModel(a.Program) {
		return ""
	}
	if _, name, ok := strings.Cut(d.Account, " · "); ok {
		return name // "codex · ChatGPT Pro": the provider says the program again
	}
	return d.Account
}

// metaTip is the meta line's tooltip: where it runs, its usage, and what
// the line leaves out (the secrets masked, the branch, the account, how it
// reaches its models and what it used of the pool).
func metaTip(d *client.SessionDetail, machine string, here bool) string {
	a := d.Agent
	where := machine
	if here {
		where += " · " + nui.T("This machine")
	}
	lines := []string{where + " · " + usageTip(a)}
	if a.Branch != "" {
		lines = append(lines, nui.T("Branch")+": "+a.Branch)
	}
	if d.Account != "" {
		lines = append(lines, nui.T("Account")+": "+d.Account)
	}
	if d.Masked > 0 {
		lines = append(lines, nui.T("{0} secrets went to the vendor as placeholders (Settings › Network & privacy)", d.Masked))
	}
	if a.Role != client.RoleSubagent {
		lines = append(lines, nui.RouteLabel(a)+" · "+routeTip(d))
	}
	return strings.Join(lines, "\n") + poolTip(d.PoolUse)
}

// routeTip is how the session reaches its models, what that means for its
// usage, and whose sign-in it began on when that is known.
func routeTip(d *client.SessionDetail) string {
	return signInTip(nui.RouteTip(d.Agent), d.Agent)
}

// usageTip is the agent's usage in full: input (and how the cache split
// it, as the context card does), output, cost, turns.
func usageTip(a client.Agent) string {
	in := nui.TokensText(a.TokensIn) + " " + nui.T("Input")
	if s := client.SplitTokens(a.TokensIn, a.TokensCached, a.TokensCacheWrite, a.TokensOut); s.Read+s.Write > 0 {
		in += " (" + nui.CacheText(s) + ")"
	}
	return fmt.Sprintf("%s · %s %s · $%.2f · %d %s", in, nui.TokensText(a.TokensOut), nui.T("Output"), a.CostUSD, a.Turns, nui.T("turns"))
}

// poolTip is, for a pooled session, what it used of each account of the
// pool: its share of each of the account's windows ("this session used
// 23% of Claude Max's 5h window"), the gateway's estimate.
func poolTip(uses []client.PoolUse) string {
	var lines []string
	for _, u := range uses {
		for _, w := range u.Windows {
			name := nui.QuotaWindowName(client.QuotaWindow{Kind: w.Kind, Scope: w.Scope})
			lines = append(lines, nui.T("This conversation used {0} of {1} ({2}), {3} in all",
				percent(w.Share), u.Account, name, percent(w.Used)))
		}
		if len(u.Windows) == 0 && u.Requests > 0 {
			lines = append(lines, nui.T("This conversation used {0} tokens of {1}", nui.TokensText(u.TokensIn+u.TokensOut), u.Account))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n" + strings.Join(lines, "\n")
}

// percent is a share as people read it: a tenth below 10 %, whole above.
func percent(p float64) string {
	if p > 0 && p < 10 {
		return fmt.Sprintf("%.1f%%", p)
	}
	return fmt.Sprintf("%.0f%%", p)
}

// contextTip is the context meter's tooltip: the tokens used, and where
// Paddock compacts when it does that itself (the agent has no threshold of
// its own).
func contextTip(a client.Agent) string {
	tip := nui.T("{0} of {1} tokens of context used", nui.TokensText(a.ContextUsed), nui.TokensText(a.ContextSize))
	if n := a.AutoCompact.Percent(a.ContextSize); n > 0 {
		tip += "\n" + nui.T("Compacts at {0}%", n)
	}
	return tip
}

// windowUsed is how much of the model's window is used, in per cent; -1
// while its size is unknown.
func windowUsed(a client.Agent) float32 {
	if a.ContextSize > 0 {
		return float32(a.ContextUsed) * 100 / float32(a.ContextSize)
	}
	return -1
}

// contextUse is how full the model's window is: faint, orange from 80%, red
// from 95%; nothing while the size is unknown.
func (cv *convo) contextUse() {
	k := nui.Tok()
	used := ui.NewMemo(func() float32 { return windowUsed(cv.ag.Get()) })
	tone := func(calm s.Color) func() s.Color {
		return func() s.Color {
			switch pct := used.Get(); {
			case pct >= 95:
				return k.Red
			case pct >= 80:
				return k.Orange
			}
			return calm
		}
	}
	ui.Show(func() bool { return used.Get() >= 0 }, func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Tooltip(func() string { return contextTip(cv.ag.Get()) }).Children(func() {
			ui.Text(func() string { return nui.T("Context") + fmt.Sprintf(" %.0f%%", used.Get()) }).Style(s.FontSize(nui.FSXs), s.TextColor(tone(k.Text3)), s.SingleLine(true))
			nui.FillBar(func() float64 { return float64(used.Get()) / 100 }, tone(k.Accent), 3).Style(s.Width(40))
		})
	})
}
