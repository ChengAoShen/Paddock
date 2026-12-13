package home

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The Secretary Bot's widget (SPEC §2.1): at 1×1 how many suggestions
// wait; two rows high what it said last; three and more the conversation
// so far (what it said, what it proposes); four and more its suggestion
// to act on; a line to it at the bottom from two rows up.
func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "bot", Name: func() string { return nui.T("Secretary Bot") },
		Icon: nui.WidgetSecretaryIcon, Color: kit.SecretaryColor,
		Route: func(w *client.Workspace) string { _, r := botRoute(w); return r },
		Sizes: [][2]int{{1, 1}, {2, 2}, {2, 4}, {4, 4}},
		Extra: botExtra,
		Draw:  botWidget,
	})
}

// suggestions is how many of the Bot's suggestions wait for the person.
func suggestions(w *client.Workspace) int {
	if w == nil || w.Secretary == nil || !w.Secretary.Enabled {
		return 0
	}
	return len(w.Secretary.Proposals) + w.Secretary.Unread
}

func botExtra(c *ui.Context, p *nui.Page, w *client.Workspace, _, _ int) {
	sec := w.Secretary
	if sec == nil || !sec.Enabled {
		kit.Faint(c, nui.T("Off"))
		return
	}
	nui.Dot(c, nui.ToneDot(c, nui.ToneOK), 7)
	kit.Faint(c, nui.T("Watching {0} projects", len(w.Projects)))
}

func botWidget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	sec := w.Secretary
	on := sec != nil && sec.Enabled
	k := nui.Tok(c)
	if ww == 1 && hh == 1 {
		if !on {
			kit.Muted(c, nui.T("Off"))
			return
		}
		kit.BigNumber(c, fmt.Sprint(suggestions(w)), ui.Color{})
		kit.Muted(c, nui.T("suggestions for you"))
		return
	}
	st := homeState(p.App)
	session, route := botRoute(w)
	ui.Column(c).Gap(9).Grow(1).MinHeight(0).MinWidth(0).Clip().Children(func() {
		switch {
		case !on:
			nui.Note(c, nui.T("The Secretary Bot is off. Turn it on in Settings to have it watch every team."))
		case sec.Last == "":
			nui.Note(c, nui.T("Tell it what you want done, such as \"finish the login page by Friday\"."))
		default:
			ui.Row(c).Gap(8).AlignItems(ui.Start).MinWidth(0).Children(func() {
				kit.SecretaryAvatar(c, 22)
				lines := 2
				if hh == 1 {
					lines = 1
				} else if hh >= 3 {
					lines = 3 * hh
				}
				ui.Text(c, sec.Last).FontSize(nui.FSSm).LineHeight(1.55).TextColor(k.Text).MaxLines(lines).Shrink(1).MinWidth(0)
			})
		}
		if hh >= 3 {
			proposalCard(c, p, w, st, session, route)
		}
		if hh >= 4 && on && len(sec.Proposals) > 0 {
			pr := sec.Proposals[0]
			kit.Panel(c, k.AccentSoft).Children(func() {
				ui.Text(c, nui.T("Suggestion: {0}", pr.Reason)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).MaxLines(2)
				if pr.Pattern != "" {
					ui.Text(c, pr.Pattern).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine()
				}
				if nui.Btn(c, nui.T("See it"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
					p.Go(route)
				}
			})
		}
	})
	if hh > 1 {
		composer(c, p, w, st)
	}
}
