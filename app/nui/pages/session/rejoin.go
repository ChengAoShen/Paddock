package session

import (
	"context"
	"reflect"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// openRejoin opens the Join lines back dialog: which lines, whether their
// code is merged and whether a digest of their conversations joins this one.
func (cv *convo) openRejoin() {
	cv.app.Reload("split:" + cv.id)
	pick, chosen := ui.NewSet[string](), false // until the person chooses: the lines that reported back
	code, digest := ui.NewSignal(true), ui.NewSignal(true)
	busy, said := ui.NewSignal(false), ui.NewSignal("")
	cv.app.OpenDialog(func(open *ui.Signal[bool]) {
		k := nui.Tok()
		splits := splitState(cv.p, cv.id)
		outs := ui.NewMemoFunc(func() []client.SplitOut {
			var l []client.SplitOut
			if ss := splits.Value(); ss != nil {
				for _, o := range ss.Outs {
					if !o.Rejoined {
						l = append(l, o)
					}
				}
			}
			return l
		}, func(a, b []client.SplitOut) bool { return reflect.DeepEqual(a, b) })
		ui.WatchFunc(outs.Get, func(l, _ []client.SplitOut) {
			for _, o := range l {
				if !chosen && o.Result != nil {
					pick.Add(o.Session)
				}
			}
		}, nil)
		ok := func() bool { return !busy.Get() && pick.Len() > 0 && (code.Get() || digest.Get()) }
		nui.Modal(open, nui.T("Join lines back"), 500, func(func()) {
			nui.ShownLine(func() string {
				switch {
				case splits.Value() == nil:
					return nui.T("Loading…")
				case len(outs.Get()) == 0:
					return nui.T("No lines to join back.")
				}
				return ""
			}, nil, faintLine)
			ui.For(outs, func(o client.SplitOut) string { return o.Session }, func(o client.SplitOut) {
				on := func() bool { return pick.Has(o.Session) }
				ui.ButtonBase().Style(s.Padding(8, 10), s.Gap(10), s.Radius(nui.RTile), s.Justify(s.Start), s.BorderWidth(1), s.BorderColor(k.Hairline), s.Hover(s.Background(k.Hover)),
					s.When(on, s.Background(k.AccentSoft), s.BorderColor(k.AccentLine), s.Hover(s.Background(k.AccentSoft)))).Label(o.Name).Checked(on).OnClick(func() { chosen = true; pick.Toggle(o.Session) }).Children(func() {
					check(on)
					nui.Mark(o.Icon, o.Program, 22)
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
						ui.Text(o.Name).Style(s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true))
						sub := o.Goal
						if o.Result != nil {
							sub = o.Result.Summary
						}
						nui.Faint(sub).Style(s.SingleLine(true))
					})
					nui.Status(o.Status, "")
				})
			})
			nui.SettingRow(nui.T("Merge the code"), nui.T("The lead compares the branches and merges them"), func() { nui.Toggle(code, nil).Label(nui.T("Merge the code")) }).Style(s.Padding(8, 0))
			nui.SettingRow(nui.T("Add a digest of the conversations"), nui.T("A merged summary joins this conversation."), func() { nui.Toggle(digest, nil).Label(nui.T("Add a digest of the conversations")) }).Style(s.Padding(8, 0))
			ui.Show(func() bool { return said.Get() != "" }, func() { nui.ErrorText(said) })
		}, nui.DialogFoot(nui.T("Join back"), nui.BtnPrimary, func() bool { return !ok() }, func() {
			in := client.RejoinInput{Code: code.Peek(), Digest: digest.Peek()}
			for _, o := range outs.Peek() {
				if pick.PeekHas(o.Session) {
					in.Lines = append(in.Lines, o.Session)
				}
			}
			busy.Set(true)
			said.Set("")
			cv.splitDo(busy, said, open, func(ctx context.Context, api client.SessionAPI) error {
				_, err := api.Rejoin(ctx, cv.id, in)
				return err
			})
		}))
	})
}

// check is a check box's look, in a row that ticks as a whole.
func check(on func() bool) {
	k := nui.Tok()
	ui.Box().Style(s.Width(16), s.Height(16), s.Radius(4), s.BorderWidth(1), s.BorderColor(k.BtnBorder), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.When(on, s.Background(k.Accent), s.BorderColor(k.Accent), s.TextColor(k.AccentFG))).Children(func() {
		ui.Show(on, func() { nui.Icon("check", 12) })
	})
}
