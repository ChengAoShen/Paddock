package reports

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The report page on the Overview (SPEC §2, PLAN-0.0.22 二.8): its
// largest widget. In one cell, how many reports wait; wider, the newest
// reports as short cards (who, the outcome, the first line), the ones
// waiting first, with Accept on a done one.

func init() {
	nui.RegisterWidgetKind(nui.WidgetKind{
		Kind: "reports", Name: func() string { return nui.T("Reports") },
		Icon: "task_alt", Color: ui.Hex("#34c759"), Page: "/reports",
		Sizes: [][2]int{{4, 3}, {2, 3}, {2, 4}, {2, 2}, {4, 4}, {6, 4}, {1, 1}},
		Draw:  widget,
	})
}

// bodyH is how tall w×h cells are, less the card's head and padding.
func bodyH(h int) float32 { return float32(h)*86 + float32(h-1)*14 - 54 }

func widget(c *ui.Context, p *nui.Page, w *client.Workspace, ww, hh int) {
	k := nui.Tok(c)
	rs, ok := Load(p, w)
	if !ok {
		nui.Loading(c)
		return
	}
	var open, rest []client.Report
	for _, r := range rs {
		if r.Open() {
			open = append(open, r)
		} else {
			rest = append(rest, r)
		}
	}
	if ww == 1 && hh == 1 {
		col := ui.Color{}
		if len(open) > 0 {
			col = k.Green
		}
		kit.Stat(c, fmt.Sprint(len(open)), col, nui.T("to read"))
		return
	}
	if len(rs) == 0 {
		nui.Note(c, nui.T("No reports yet"))
		return
	}
	list := append(open, rest...)
	budget := bodyH(hh)
	ui.Column(c).Gap(6).MinWidth(0).Clip().Children(func() {
		for i, r := range list {
			cost := float32(58)
			if budget < cost && i > 0 {
				break
			}
			budget -= cost + 6
			row := kit.ListRow(c.Key(r.ID)).Column().AlignItems(ui.Stretch).Gap(4).Padding(7, 10).Label(r.Agent)
			if row.Clicked() {
				p.Go("/reports")
			}
			row.Children(func() {
				kit.Row(c).Children(func() {
					kit.Avatar(c, r.Icon, r.Agent, 18)
					ui.Text(c, r.Agent).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0).MaxWidth(140)
					if ww >= 3 && r.Task != "" {
						kit.Faint(c, r.Task).Shrink(1)
					}
					ui.Spacer(c)
					outcomePill(c, r)
					if r.State == client.ReportAccepted {
						nui.Icon(c, "check", 13).TextColor(nui.ToneFG(c, nui.ToneOK))
					}
					if r.Acceptable() && nui.Can(w, "full") && ww >= 2 && !p.Phone {
						if nui.Btn(c, nui.T("Accept"), "", nui.BtnDefault, nui.BtnXs).Disabled(stateOf(p.App).busy[r.ID]).Clicked() {
							acceptFromWidget(p, r)
						}
					}
				})
				if lines := r.ShownLines(); len(lines) > 0 {
					kit.Muted(c, lines[0])
				}
			})
		}
	})
}
