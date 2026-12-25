package session

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The composer's pills: the program and the model (nui.SeatPicker), the
// permission mode (mode.go), the effort and the "…" of the rest
// (options.go). A row too short for them all says less, a step at a time
// (kit.Fold): on a desktop the program is its logo alone, then the mode and
// the effort their icons, then the model its icon, then the effort and the
// mode go into the "…" menu. Bypass never folds away: it is the one sign
// that nothing asks, and it keeps its words to the last. A phone says them
// in a line (settingsLine).

// pillLook is how the pills show at a level of the row's fold.
type pillLook struct {
	logo             bool // the program by its logo alone
	mode, effort     bool // the mode's and the effort's icons alone
	model            bool // the model by its icon alone
	noEffort, noMode bool // in the "…" menu
}

func pillsAt(bypass bool, level int) pillLook {
	return pillLook{logo: level >= 1, mode: level >= 2 && (!bypass || level >= 6), effort: level >= 3, model: level >= 4, noEffort: level >= 5, noMode: level >= 6 && !bypass}
}

// mostFold is the last level of the row's fold.
const mostFold = 6

// foldChanges has the row measured again when what it says changes.
func (cv *convo) foldChanges(f *kit.Fold) {
	ui.WatchFunc(func() string {
		d, cp := cv.d(), cv.st.comp
		a := cv.modeAgent()
		prog, model := nui.SeatNames(cv.w(), cv.seat())
		_, mode, _ := modeLook(a)
		effort, _ := cv.effortText()
		_, waits := nui.SeatWaiting(cv.id)
		return fmt.Sprintln(prog, model, a.Mode, mode, effort, len(client.OtherOptions(d.Options)), cv.working(), bgRuns(d), cp.empty(), cv.workingDelivery(false), waits)
	}, func(_, _ string) { f.Changed() }, func(a, b string) bool { return a == b })
}

// pillsRow is the pills in a row of their own.
func (cv *convo) pillsRow(f *kit.Fold) {
	look := ui.NewMemo(func() pillLook { return pillsAt(cv.modeAgent().Mode == "bypass", f.Level.Get()) })
	// Folded all it can and still too wide (a draft while the agent works, in
	// a window under 400): the pills give up some of their width.
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0), s.Shrink(1)).Children(func() {
		cv.modelPill(look)
		cv.modePill(look)
		cv.effortPill(look)
		cv.optionsPill(look)
	})
}

// seat is the program and model of the conversation, as the picker takes it.
func (cv *convo) seat() nui.Seat {
	d := cv.d()
	return nui.Seat{Agent: d.Agent, Own: d.Models, Busy: d.Busy}
}

// modelPill is the agent and its model; it opens the models grouped by
// vendor, with search, each vendor's quota left, and whether a model comes
// from a subscription or a pool. Choosing one of the agent's own models
// switches it in place; any other continues the conversation there (the
// same agent with the full history, or another agent with a summary): the
// control the Graph's panel and a workflow step share (nui.SeatPicker).
func (cv *convo) modelPill(look *ui.Memo[pillLook]) {
	type shape struct{ logo, bare bool }
	ui.DynamicOn(func() shape { l := look.Get(); return shape{l.logo, l.model} }, func(l shape) {
		nui.SeatPicker(cv.p, cv.seat, nui.SeatOpts{Pill: true, Compact: l.logo, Bare: l.bare, ModelOpen: cv.st.comp.modelOpen}, cv.applySeat)
	})
}

// pill is the composer's pill button (.pillpick): 28 high, round, a hairline
// rim, in gold while gold.
func (cv *convo) pill(label string, gold bool) ui.Element {
	k := nui.Tok()
	b := ui.ButtonBase().Style(s.Height(28), s.Padding(0, 10), s.Gap(6), s.Radius(14), s.BorderWidth(1), s.BorderColor(k.Hairline), s.TextColor(k.Text2), s.MinWidth(0), s.MaxWidth(280),
		s.Hover(s.Background(k.Hover), s.TextColor(k.Text))).Label(label)
	if gold {
		b.Style(s.BorderColor(k.Gold.Alpha(.6)), s.TextColor(k.GoldFG))
	}
	return b
}

// pillFace is a pill's icon, its word unless short, and the chevron.
func pillFace(icon, label string, short bool) func() {
	return func() {
		nui.Icon(icon, 13)
		if !short {
			ui.Text(label).Style(s.FontSize(nui.FSSm), s.SingleLine(true), s.Shrink(1))
		}
		nui.Icon("chevron.down", 12)
	}
}
