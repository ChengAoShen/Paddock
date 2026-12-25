package board

import (
	"fmt"
	"slices"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// row is a timeline's row: its track, then its head, stuck to the left and
// painted over the track. pad is the head's left padding, bg the row's.
func (v *tlView) row(label func() string, pad float32, bg style.Attr, track, head func()) ui.Element {
	k := nui.Tok()
	var h ui.Element
	ui.Row().Style(style.Height(tlRow), style.NoShrink(true), style.Reverse(true), style.Justify(style.End)).Style(bg).Children(func() {
		ui.Box().Style(style.Width(v.total), style.Height(tlRow), style.NoShrink(true), style.ZIndex(-1), style.BorderColor(faintLine()), style.BorderWidth(0, 0, 1, 0)).Children(track)
		h = ui.ButtonBase().Style(style.Width(tlHead), style.Height(tlRow), style.NoShrink(true), style.Padding(0, 12, 0, pad), style.Gap(6), style.Justify(style.Start), style.Position(style.Sticky), style.Left(0), style.ZIndex(3),
			style.Background(headBG()), style.BorderColor(k.Hairline), style.BorderWidth(0, 1, 0, 0), style.Hover(style.Background(k.Hover.Over(headBG())))).Label(label).Children(head)
	})
	return h
}

func bare() {}

func chevron(open func() bool, size float32, col style.Color) {
	nui.Icon(func() string {
		if open() {
			return "chevron.down"
		}
		return "chevron.right"
	}, size).Style(style.TextColor(col))
}

// segRow is a project's head, which folds it.
func (v *tlView) segRow(r tlRowT) {
	k, key := nui.Tok(), "tl:"+r.key
	v.row(func() string { return r.title }, 12, style.Attr{}, bare, func() {
		chevron(func() bool { return !v.st.tlFold.Get()[key] }, 12, k.Text2)
		nui.Icon("folder", 14).Style(style.TextColor(k.Text3))
		ui.Text(r.title).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		ui.Text(fmt.Sprint(r.n)).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text3))
	}).OnClick(func() { v.st.flip(v.p.App, key) })
}

// teamRow is a team's summary: its title and its deadline.
func (v *tlView) teamRow(r tlRowT) {
	k := nui.Tok()
	t := ui.NewMemo(func() teamLineVM { return v.d.Get().team(r.key) })
	title := func() string { return t.Get().title }
	v.row(title, 16, style.Attr{}, bare, func() {
		ui.Text(title).Style(style.FontSize(nui.FSSm), style.FontWeight(600), style.TextColor(k.Text2), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
		nui.ShownLine(func() string { return t.Get().due }, nil, style.FontSize(nui.FSSm), style.SingleLine(true), style.NoShrink(true), style.TextColor(func() style.Color {
			if t.Get().soon {
				return k.OrangeFG
			}
			return k.Text3
		}))
	}).Tooltip(func() string { return t.Get().tip }).OnClick(func() {
		if lead := t.Peek().lead; lead != "" {
			nui.OpenAgentID(v.p.App, lead, nui.CmdClick())
		}
	})
}

// quietRow folds a team's agents with nothing in the range.
func (v *tlView) quietRow(r tlRowT) {
	k, key := nui.Tok(), "quiet:"+r.key
	open := func() bool { return v.st.tlFold.Get()[key] }
	label := func() string {
		if open() {
			return nui.T("Fold the agents with no activity")
		}
		return nui.T("{0} with no activity in this range", nui.AgentsText(r.n))
	}
	v.row(label, 32, style.Attr{}, bare, func() {
		chevron(open, 10, k.Text3)
		ui.Text(label).Style(style.FontSize(nui.FSSm), style.TextColor(k.Text3), style.SingleLine(true), style.Shrink(1), style.MinWidth(0))
	}).OnClick(func() { v.st.flip(v.p.App, key) })
}

// lane is one agent's row: its head, its states and its marks.
func (v *tlView) lane(r tlRowT) {
	k, a, id := nui.Tok(), v.p.App, r.key
	vm := ui.NewMemo(func() laneVM { return v.d.Get().lane(a, id) })
	d := ui.Untrack(vm.Get).depth
	name := func() string { return vm.Get().name }
	weight := style.FontWeight(400)
	if d == 0 {
		weight = style.FontWeight(600) // the lead a little bolder, the indent says the rest
	}
	h := v.row(name, float32(16+16*d), style.Attr{}, func() { v.track(id, vm) }, func() {
		type who struct{ icon, name string }
		ui.Box().Style(style.NoShrink(true), style.When(func() bool { return vm.Get().offline }, style.Opacity(.6))).Children(func() {
			ui.DynamicOn(func() who { return who{vm.Get().icon, vm.Get().program} }, func(w who) { nui.Mark(w.icon, w.name, 20) })
		})
		ui.Text(func() string { return nui.ClipName(name()) }).Style(style.SingleLine(true), style.Grow(1), style.MinWidth(0), style.FontSize(nui.FSSm), style.TextColor(k.Text), weight)
		if r.ended > 0 {
			nui.Faint(fmt.Sprintf("+%d", r.ended)).Tooltip(nui.SubAgents(r.ended))
		}
		ui.DynamicOn(func() laneVM { return laneVM{offline: vm.Get().offline, mark: vm.Get().mark} }, func(m laneVM) {
			if m.offline {
				nui.Dot(k.Gray, 7)
			} else {
				nui.StateMark(m.mark, 7)
			}
		})
	}).Style(style.Gap(8)).Tooltip(func() string {
		if vm.Get().offline {
			return vm.Get().tip + "\n" + nui.T("Its machine is offline")
		}
		return vm.Get().tip
	}).OnClick(func() { nui.OpenAgent(a, v.d.Get().agents[id], nui.CmdClick()) })
	if vm.Peek().menu {
		nui.ContextMenu(h, func(m *nui.Menu) { // right-click: the sidebar's menu, with its Delete…
			d := v.d.Get()
			a.NodeMenu(nui.NodeOfAgent(d.w, d.agents[id]))(m)
		})
	}
}

// track is an agent's states and marks along the time.
func (v *tlView) track(id string, vm *ui.Memo[laneVM]) {
	k := nui.Tok()
	bars := ui.NewMemoFunc(func() []barVM { return v.d.Get().bars(id) }, slices.Equal)
	ui.For(bars, func(b barVM) string { return fmt.Sprint(b.start, b.state) }, func(b barVM) {
		end := func() float64 {
			if b.end == 0 {
				return ms(v.d.Get().now)
			}
			return b.end
		}
		left := v.x(func() float64 { return b.start })
		wide := func() float32 { return max(tlMinBar, v.s.Get().x(end())-left()) }
		tip := func() string {
			from, to := time.UnixMilli(int64(b.start)), time.UnixMilli(int64(end()))
			s := stateWord(b.state) + " · " + nui.Clock(from) + "–" + nui.Clock(to) + " (" + elapsed(to.Sub(from)) + ")"
			if b.label != "" {
				return b.label + "\n" + s
			}
			return s
		}
		bar := func(top, high float32, col func() style.Color) ui.Element {
			return kit.Fill(ui.Row().Style(style.Position(style.Absolute), style.Left(left), style.Top(top), style.Width(wide), style.Height(high)), col, high/2).Tooltip(tip)
		}
		if b.state == client.StateIdle {
			bar(tlRow/2-1, 2, func() style.Color { return k.Text3.Alpha(.35) })
			return
		}
		off := func() bool { return vm.Get().offline }
		bar(8, 16, func() style.Color {
			switch {
			case off():
				return k.Gray
			case b.state == client.StateWaiting:
				return k.Orange
			}
			return nui.VendorColor(vm.Get().icon, k.Accent)
		}).Style(style.Padding(0, 8), style.Align(style.Center), style.Overflow(style.Clip), style.When(off, style.Opacity(.5))).Children(func() {
			ui.Show(func() bool { return b.label != "" && wide() >= 56 }, func() {
				ui.Text(nui.ShortPaths(b.label)).Style(style.FontSize(nui.FSXs), style.TextColor(k.AccentFG), style.SingleLine(true), style.MinWidth(0))
			})
		})
	})
	ui.For(func() []client.TimelineEvent { return v.d.Get().events[id] }, func(e client.TimelineEvent) string { return fmt.Sprint(e.T.UnixNano(), e.Kind, e.Text) }, func(e client.TimelineEvent) {
		col, word := eventLook(k, e.Kind)
		tip := nui.T(word) + " · " + nui.Clock(e.T)
		if e.Text != "" {
			tip += "\n" + e.Text
		}
		x := v.x(func() float64 { return ms(e.T) })
		kit.Fill(ui.ButtonBase().Style(style.Position(style.Absolute), style.Left(func() float32 { return x() - 5 }), style.Top(2), style.Width(10), style.Height(10)), col, 5).
			Style(style.BorderWidth(1.5), style.BorderColor(headBG()), style.ZIndex(2)).Label(nui.T(word)).Tooltip(tip).
			OnClick(func() { nui.OpenAgentID(v.p.App, e.AgentID, nui.CmdClick()) })
	})
}
