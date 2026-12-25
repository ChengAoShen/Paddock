package session

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// splitState is the conversation's splits (refreshed with the workspace; nil
// when the source can't split).
func splitState(p *nui.Page, id string) *nui.Loaded[*client.SplitState] {
	return nui.Load(p, "split:"+id, func(ctx context.Context, src client.Source) (*client.SplitState, error) {
		sp, ok := src.(client.SessionAPI)
		if !ok {
			return nil, nil
		}
		return sp.SplitState(ctx, id)
	})
}

func splitter(s client.Source) (client.SessionAPI, error) {
	if sp, ok := s.(client.SessionAPI); ok {
		return sp, nil
	}
	return nil, client.ErrUnsupported
}

// failText is a split's error for people.
func failText(err error) string {
	s := nui.ErrText(err)
	if strings.Contains(strings.ToLower(err.Error()), "not supported") {
		return nui.T("This Hub cannot split conversations yet.")
	}
	return s
}

// ── In the conversation ─────────────────────────────────────

// hasRest tells whether splits are anchored to none of the items shown.
func hasRest(ss *client.SplitState, ids map[string]bool) bool {
	for _, o := range ss.Outs {
		if o.Anchor == "" || !ids[o.Anchor] {
			return true
		}
	}
	return ss.Hint != nil && (ss.Hint.Anchor == "" || !ids[ss.Hint.Anchor])
}

// splitFold is a line folded where it left the conversation: its name,
// agent, status and progress; it opens the line.
func splitFold(p *nui.Page, o client.SplitOut) {
	k := nui.Tok()
	nui.Frost(ui.ButtonBase()).Style(s.Padding(10, 14), s.Gap(12), s.Radius(nui.RCard), s.Justify(s.Start), s.Hover(s.Shadow(s.BoxShadow{Spread: 1, Color: k.AccentLine})), s.When(o.Rejoined, s.Opacity(.7))).
		Label(o.Name).Tooltip(o.Goal).OnClick(func() { p.Go("/session/" + o.Session) }).Children(func() {
		kit.Fill(ui.Box().Style(s.Width(22), s.Height(22)), k.AccentSoft, 6).Style(s.TextColor(k.AccentInk), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() { nui.Icon("split", 13) })
		nui.Mark(o.Icon, o.Program, 24)
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Gap(8), s.MinWidth(0), s.Align(s.Center)).Children(func() {
				ui.Text(o.Name).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.NoShrink(true))
				sub := nui.T("Split into lines")
				if o.Device != "" {
					sub += " · " + o.Device
				}
				nui.Faint(sub).Style(s.SingleLine(true), s.Shrink(1))
			})
			nui.FillBar(min(max(o.Progress, 0), 1), k.Accent, 4)
		})
		if o.Rejoined {
			nui.Chip("", nui.T("Joined back"))
		} else {
			nui.Status(o.Status, "")
		}
		nui.Icon("chevron.right", 13).Style(s.TextColor(k.Text3))
	})
}

// splitInline goes after an item: what split off there (folded cards, then
// the results of finished lines) and the agent's suggestion anchored there.
// rest shows what is anchored to none of the items shown.
func (cv *convo) splitInline(item string, rest bool) {
	type here struct {
		Outs []client.SplitOut
		Hint *client.SplitHint
	}
	now := ui.NewMemoFunc(func() here {
		ss := cv.splits.Value()
		if ss == nil {
			return here{}
		}
		at := func(a string) bool { return a == item }
		if rest {
			shown := cv.tl.Get().anchors
			at = func(a string) bool { return a == "" || !shown[a] }
		}
		var h here
		for _, o := range ss.Outs {
			if at(o.Anchor) {
				h.Outs = append(h.Outs, o)
			}
		}
		if ss.Hint != nil && !cv.p.Phone && at(ss.Hint.Anchor) { // splitting is a computer's
			h.Hint = ss.Hint
		}
		return h
	}, func(a, b here) bool { return reflect.DeepEqual(a, b) })
	joinable := func() bool {
		// Joining back needs no report: a line that stopped without one can
		// be brought back too (the dialog has every line, so once a report's
		// card offers it, a second button would only repeat it).
		pending := false
		for _, o := range now.Get().Outs {
			switch {
			case o.Rejoined:
			case o.Result != nil:
				return false
			default:
				pending = true
			}
		}
		return pending
	}
	byLine := func(o client.SplitOut) string { return o.Session }
	ui.Show(func() bool { h := now.Get(); return len(h.Outs) > 0 || h.Hint != nil }, func() {
		ui.Column().Style(s.Gap(10)).Children(func() {
			ui.Show(func() bool { return len(now.Get().Outs) > 0 }, func() {
				ui.Column().Style(s.Gap(6)).Children(func() {
					ui.For(func() []client.SplitOut { return now.Get().Outs }, byLine, func(o client.SplitOut) { splitFold(cv.p, o) })
				})
			})
			ui.For(func() []client.SplitOut {
				return slices.DeleteFunc(slices.Clone(now.Get().Outs), func(o client.SplitOut) bool { return o.Result == nil })
			}, byLine, cv.splitResult)
			ui.Show(joinable, func() { ui.Row().Children(func() { cv.joinButton() }) })
			ui.DynamicOnFunc(func() *client.SplitHint { return now.Get().Hint }, func(h *client.SplitHint) {
				if h != nil {
					cv.splitHint(h)
				}
			}, func(a, b *client.SplitHint) bool { return reflect.DeepEqual(a, b) })
		})
	})
}

func (cv *convo) joinButton() {
	nui.Btn(nui.T("Join back…"), "rejoin", nui.BtnDefault, nui.BtnSm).OnClick(cv.openRejoin)
}

// splitResult is what a finished line sent back.
func (cv *convo) splitResult(o client.SplitOut) {
	k, r := nui.Tok(), o.Result
	add, del := 0, 0
	var paths []string
	for _, f := range r.Files {
		add += f.Added
		del += f.Removed
		paths = append(paths, f.Path)
	}
	tag := func() ui.Element {
		return kit.Well(ui.Row().Style(s.Height(20), s.Padding(0, 7), s.Gap(4), s.Align(s.Center)), nui.RTag)
	}
	mono := func(text string, col s.Color) {
		ui.Text(text).Style(s.Font(nui.Mono), s.FontSize(nui.FS2xs), s.TextColor(col))
	}
	nui.Card().Style(s.Padding(14, 16), s.Gap(8), s.BorderColor(k.Green), s.BorderWidth(1, 1, 1, 3)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			nui.Icon("result", 16).Style(s.TextColor(k.GreenFG))
			nui.Mark(o.Icon, o.Program, 20)
			ui.Text(nui.T("{0} reported back", o.Name)).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Grow(1), s.Shrink(1))
			nui.Faint(cv.p.AgoText(r.Done))
		})
		ui.Text(r.Summary).Style(s.FontSize(nui.FSSm), s.LineHeight(1.5), s.TextColor(k.Text2))
		if len(r.Files) > 0 || len(r.Deliverables) > 0 {
			ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
				if len(r.Files) > 0 {
					tag().Tooltip(strings.Join(paths, "\n")).Children(func() {
						mono(nui.T("{0} files", len(r.Files)), k.Text2)
						mono(fmt.Sprintf("+%d", add), k.DiffAddFG)
						mono(fmt.Sprintf("−%d", del), k.DiffDelFG)
					})
				}
				for _, d := range r.Deliverables {
					tag().Children(func() {
						nui.Icon("image", 11).Style(s.TextColor(k.Text3))
						ui.Text(d).Style(s.FontSize(nui.FS2xs), s.TextColor(k.Text2))
					})
				}
			})
		}
		ui.Row().Style(s.Gap(6)).Children(func() {
			nui.Btn(nui.T("Open the line"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { cv.p.Go("/session/" + o.Session) })
			if !o.Rejoined {
				cv.joinButton()
			}
		})
	})
}

// splitHint is an agent's suggestion to split: inline, never in the way,
// dismissible.
func (cv *convo) splitHint(h *client.SplitHint) {
	k := nui.Tok()
	kit.Fill(ui.Row().Style(s.Gap(12), s.Align(s.Start), s.Padding(12, 14)), k.Gold.Alpha(.07), nui.RTile).Style(s.BorderWidth(1), s.BorderColor(k.Gold.Alpha(.6)), s.BorderStyle(s.Dashed)).Children(func() {
		nui.Icon("suggest", 16).Style(s.TextColor(k.GoldFG), s.MarginTop(-1), s.AlignSelf(s.Start))
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
			ui.Text(h.Text).Style(s.FontSize(nui.FSSm), s.LineHeight(1.5), s.TextColor(k.Text2))
			if len(h.Lines) > 0 {
				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, l := range h.Lines {
						nui.Chip("", l)
					}
				})
			}
		})
		ui.Row().Style(s.Gap(6), s.NoShrink(true), s.Align(s.Center)).Children(func() {
			nui.Btn(nui.T("Split…"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { cv.openSplit(client.SplitSelection{}, "") })
			nui.IconBtn("xmark", nui.T("Dismiss"), 12).OnClick(func() {
				cv.app.Do(func(ctx context.Context, src client.Source) error {
					sp, err := splitter(src)
					if err != nil {
						return err
					}
					return sp.DismissSplitHint(ctx, cv.id)
				}, func() { cv.app.Reload("split:" + cv.id) })
			})
		})
	})
}
