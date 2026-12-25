package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// PlanKind is what a plan's item is (SPEC §5), its bar's color: blue a
// time it was set to run at, red a deadline, orange a quota resetting,
// purple an event it waits for.
type PlanKind int

const (
	PlanScheduled PlanKind = iota
	PlanDeadline
	PlanQuota
	PlanEvent
)

// planPurple is the event's bar (the prototype's #8e5cf7); the tokens
// have no purple of their own.
var planPurple = s.LightDark(s.Hex("#8e5cf7"), s.Hex("#a682ff"))

// PlanColor is a kind's color.
func PlanColor(kind PlanKind) s.Color {
	k := nui.Tok()
	switch kind {
	case PlanDeadline:
		return k.Red
	case PlanQuota:
		return k.Orange
	case PlanEvent:
		return planPurple
	}
	return k.Accent
}

// PlanBar is an item's bar at its left (.ev .k): 3 wide, its row's
// height, rounded, in the kind's color. Put it in a row that stretches
// its children across.
func PlanBar(kind PlanKind) ui.Element {
	col := PlanColor(kind)
	return ui.Box().Style(s.Width(3), s.MinHeight(18), s.NoShrink(true), s.AlignSelf(s.Stretch)).Draw(func(p *ui.Painter, r ui.Rect) {
		p.Fill(r, col, 1.5)
	})
}
