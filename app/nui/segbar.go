package nui

import (
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// SegItem is a segment of a SegBar: its value, its name, and what else it
// shows.
type SegItem struct {
	Value, Label, Icon string
	Tip                string     // its tooltip ("" its name)
	Count              func() int // a badge after the name while above 0
}

// SegBarOpts shape a SegBar.
type SegBarOpts struct {
	Label string      // names the group
	Words func() bool // false: the segments show their icons alone (nil: always their names)
	Fill  bool        // the bar takes the room of its row, each segment its name at least
}

// SegBar is Seg for a toolbar's or a panel's switch, whose segments have an
// icon, a tooltip or a count of their own: what value says is chosen, a
// click on another runs set.
func SegBar(value func() string, items []SegItem, o SegBarOpts, set func(string)) ui.Element {
	words := o.Words
	if words == nil {
		words = func() bool { return true }
	}
	at, changed := controlled(nil, func() int {
		v := value()
		for i, it := range items {
			if it.Value == v {
				return i
			}
		}
		return -1
	}, func(i int) { set(items[i].Value) })
	seg := ui.SegmentedBase(at)
	Frost(seg.Group.Style(style.Padding(2), style.Gap(2), style.Radius(10), style.NoShrink(true)))
	if o.Fill {
		seg.Group.Style(style.Padding(3), style.Grow(1), style.Shrink(1), style.MinWidth(0))
	}
	if o.Label != "" {
		seg.Group.Label(o.Label)
	}
	return seg.Group.OnChange(changed).Children(func() {
		for i, it := range items {
			tip := it.Tip
			if tip == "" {
				tip = it.Label
			}
			sg := seg.Segment().Label(it.Label).Tooltip(tip).Style(segOf)
			if it.Icon == "" {
				sg.Style(style.Padding(0, 10))
			}
			if o.Fill {
				// as wide as its word at least: one cut to "Team" (团队)
				// names nothing
				sg.Style(style.Grow(1), style.NoShrink(true), style.Padding(0, 2), style.Gap(4), style.Justify(style.Center))
			}
			if o.Words != nil {
				sg.Style(style.When(func() bool { return !words() }, style.Padding(0, 10)))
			}
			sg.Style(SegOn(func() bool { return at.Get() == i })).Children(func() {
				if it.Icon != "" {
					Icon(it.Icon, 15)
				}
				ui.Show(words, func() { ui.Text(it.Label).Style(style.SingleLine(true)) })
				if it.Count != nil {
					ui.Show(func() bool { return it.Count() > 0 }, func() { Badge(it.Count, 17) })
				}
			})
		}
	})
}
