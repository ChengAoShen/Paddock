package routing

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// Try it: where a request of a sample shape would go now through a
// group, and why, by the gateway's own decision code (nothing is sent,
// counted or remembered).

// shapeNames are the sample requests, English.
var shapeNames = map[string]string{"short": "Short question", "heavy": "Long, high effort", "tools": "Tool-heavy turn"}

type tryState struct {
	model, shape string
	res          *client.TryResult
	err          string
}

func trySection(c *ui.Context, p *nui.Page, w *client.Workspace, ts *tryState) {
	k := nui.Tok(c)
	if ts.model == "" {
		ts.model = "group/auto"
		if !hasModel(w, ts.model) && len(w.Models) > 0 {
			ts.model = w.Models[0].ID
		}
	}
	if ts.shape == "" {
		ts.shape = "heavy"
	}
	if _, ok := p.App.Backend().Source().(client.RouteTrier); !ok || len(w.Models) == 0 {
		return
	}
	model, shape := ts.model, ts.shape
	d := nui.Load(p.App, "routing:try:"+model+"|"+shape, func(ctx context.Context, s client.Source) (*client.TryResult, error) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		return s.(client.RouteTrier).TryRoute(ctx, model, shape)
	})
	ts.res, ts.err = d.Value, ""
	if d.Err != nil {
		ts.res, ts.err = nil, nui.ErrText(d.Err)
	}
	nui.Card(c).Padding(14, 16).Gap(10).Margin(0, 0, 22, 0).Children(func() {
		ui.Text(c, nui.T("Try it")).FontWeight(600).TextColor(k.Text)
		ui.Text(c, nui.T("See where a request would go now, and why. Nothing is sent.")).FontSize(nui.FSSm).TextColor(k.Text3)
		ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			nui.ModelPicker(c, &ts.model, w.Models, nui.T("Choose a model"), 220)
			nui.Seg(c, &ts.shape, nui.Opts("short", nui.T(shapeNames["short"]), "heavy", nui.T(shapeNames["heavy"]), "tools", nui.T(shapeNames["tools"])))
		})
		switch r := ts.res; {
		case ts.err != "":
			ui.Text(c, ts.err).FontSize(nui.FSSm).TextColor(k.RedFG)
		case r == nil:
		case r.Nothing != "":
			ui.Text(c, nui.T(r.Nothing)).FontSize(nui.FSSm).TextColor(k.RedFG)
		default:
			if r.Decision != "" {
				ui.Text(c, w.Unmask(r.Decision)).FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text)
			} else if len(r.Seats) > 0 {
				ui.Text(c, nui.T("{0} on {1}, first by {2}", r.Seats[0].Model, w.Unmask(r.Seats[0].Account), nui.T(strategyName[r.Strategy]))).
					FontSize(nui.FSSm).FontWeight(550).TextColor(k.Text)
			}
			ui.Column(c).Gap(3).Children(func() {
				for i, s := range r.Seats[:min(len(r.Seats), 4)] {
					ui.Row(c.Key(fmt.Sprint("s", i))).Gap(6).AlignItems(ui.Center).Children(func() {
						nui.Faint(c, fmt.Sprint(i+1)).Width(14).Shrink(0)
						nui.Logo(c, client.IconFor(s.Provider, s.Model), "", 13)
						ui.Text(c, s.Model).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(1).MinWidth(0)
						nui.Faint(c, w.Unmask(s.Account)).SingleLine().Shrink(1).MinWidth(0)
						if s.Used >= 0 {
							nui.Faint(c, nui.T("{0}% used", int(s.Used))).Shrink(0)
						}
					})
				}
				if n := len(r.Seats) - 4; n > 0 {
					nui.Faint(c, nui.T("then {0} more", n))
				}
				for i, s := range r.Skipped {
					ui.Row(c.Key(fmt.Sprint("x", i))).Gap(6).Children(func() {
						nui.Faint(c, nui.T("Skipped, resting or used up: {0} · {1}", s.Model, w.Unmask(s.Account))).SingleLine()
					})
				}
			})
		}
	})
}

func hasModel(w *client.Workspace, id string) bool {
	for _, m := range w.Models {
		if m.ID == id {
			return true
		}
	}
	return false
}
