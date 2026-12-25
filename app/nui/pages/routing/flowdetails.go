package routing

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// details is the frame of the diagram's readout.
func details(title string, body func()) ui.Element {
	k := nui.Tok()
	return nui.Glass(ui.Column().Style(s.Width(320), s.Padding(10, 12), s.Gap(6), s.Radius(12))).Style(s.Background(k.SheetBG.Alpha(.97)), s.Position(s.Absolute), s.ZIndex(5)).
		IgnoreInput(true).Children(func() {
		ui.Text(title).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true))
		body()
	})
}

func say(size float32, col s.Color, text string) {
	ui.Text(text).Style(s.FontSize(size), s.TextColor(col))
}

func numbers(req int, tokens int64, usd float64) {
	line := nui.T("{0} requests", req)
	if tokens > 0 {
		line += " · " + nui.T("{0} tokens", nui.TokensText(tokens))
	}
	if usd > 0 {
		line += " · " + nui.Money(usd)
	}
	say(nui.FSSm, nui.Tok().Text2, line)
}

// lastDecisions lists the last decisions with their reasons.
func lastDecisions(w *client.Workspace, rs []client.RouteEntry) {
	k := nui.Tok()
	if len(rs) == 0 {
		return
	}
	ui.Text(nui.T("Last decisions")).Style(s.FontSize(nui.FS2xs), s.FontWeight(600), s.TextColor(k.Text3), s.Margin(4, 0, 0, 0))
	for _, r := range rs {
		why := whyOf(r)
		if r.DecisionCode == nil && r.Decision == "" {
			why = r.Model + " · " + accountName(w, r) + " · " + why
		}
		ui.Row().Style(s.Gap(6), s.Align(s.Start)).Children(func() {
			ui.Text(nui.Clock(r.Time)).Style(s.FontSize(nui.FS2xs), s.TextColor(k.Text3), s.NoShrink(true))
			ui.Text(why).Style(s.FontSize(nui.FS2xs), s.TextColor(k.Text2), s.MaxLines(2), s.MinWidth(0))
		})
	}
}

// plainName is a node's name as the readout says it.
func plainName(n client.FlowNode) string {
	if n.ID == "a:" {
		return nui.T("Other conversations")
	}
	if n.Group != "" {
		return n.Group
	}
	return n.Label
}

func nodeDetails(w *client.Workspace, g *client.FlowGraph, n client.FlowNode) ui.Element {
	k := nui.Tok()
	return details(plainName(n), func() {
		if n.Sub != "" {
			say(nui.FSXs, k.Text3, n.Sub)
		}
		if g.Configured {
			say(nui.FSSm, k.Text3, nui.T("Nothing routed here yet"))
		} else {
			numbers(n.Requests, n.Tokens, n.CostUSD)
		}
		if n.Refused > 0 {
			say(nui.FSSm, k.RedFG, nui.T("Passed {0} on to another account", n.Refused))
		}
		if n.Account != nil {
			// every window, its bars and when each resets
			nui.QuotaBars(*n.Account, false)
		}
		if n.Session != "" {
			say(nui.FS2xs, k.Text3, nui.T("Click to open the conversation"))
		} else if n.Account != nil {
			say(nui.FS2xs, k.Text3, nui.T("Click to show its details"))
		}
		lastDecisions(w, client.Decisions(w, n.ID, 3))
	})
}

func linkDetails(w *client.Workspace, g *client.FlowGraph, l client.FlowLink) ui.Element {
	k := nui.Tok()
	name := func(id string) string {
		if n := g.Node(id); n != nil {
			return plainName(*n)
		}
		return id
	}
	return details(name(l.From)+" → "+name(l.To), func() {
		switch {
		case l.Faint:
			say(nui.FSSm, k.Text3, nui.T("Nothing routed here yet"))
		case l.Refused:
			say(nui.FSSm, k.RedFG, nui.T("{0} requests passed on: {1}", l.Requests, translateReasons(l.Reasons)))
		default:
			numbers(l.Requests, l.Tokens, l.CostUSD)
		}
		if len(l.Tiers) > 0 {
			var parts []string
			for _, t := range tiers {
				if n := l.Tiers[t[0]]; n > 0 {
					parts = append(parts, nui.T(t[1])+" "+fmt.Sprint(n))
				}
			}
			say(nui.FSXs, k.Text2, strings.Join(parts, " · "))
		}
		if !l.Faint {
			lastDecisions(w, client.LinkDecisions(w, l, 3))
		}
	})
}

// refusalNames are the gateway's refusal reasons, English.
var refusalNames = map[string]string{"used up": "used up", "rate limited": "rate limited", "lacks the model": "lacks the model", "sign-in refused": "sign-in refused"}

func translateReasons(rs []string) string {
	var out []string
	for _, r := range rs {
		if n, ok := refusalNames[r]; ok {
			r = nui.T(n)
		}
		out = append(out, r)
	}
	return strings.Join(out, ", ")
}
