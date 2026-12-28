package board

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// The phone's timeline (SPEC §9): a card a team, a lane an agent, its name
// over its bar, so that the bar has the page's whole width. The range is
// the last two hours unless another is chosen; every bar shares one axis,
// from where it starts to now.

// phoneRanges are the ranges a phone offers, the first by itself.
var phoneRanges = []string{"2h", "today", "week"}

// tlLane is an agent's lane: its stretches of work and of waiting for the
// person, as parts of the range.
type tlLane struct {
	id, name, doing string
	icon, program   string
	mark            nui.StateKind
	bars            []tlBar
}

type tlBar struct {
	from, to float32
	waits    bool
}

type tlTeam struct {
	id, title string
	lanes     []tlLane
}

// phoneLanes are the teams with something in the range, and their agents
// that have.
func phoneLanes(w *client.Workspace, agents []client.Agent, from, now time.Time, mark func(client.Agent) nui.StateKind) []tlTeam {
	if w == nil {
		return nil
	}
	of := map[string][]tlLane{}
	whole := now.Sub(from).Seconds()
	for _, a := range agents {
		if nui.InProgram(a) {
			continue
		}
		l := tlLane{id: a.ID, name: nui.RoleName(a), icon: a.Icon, program: a.ProgramName, mark: mark(a)}
		for _, sp := range client.StateSpans(a, from, now) {
			if sp.State != client.StateWorking && sp.State != client.StateWaiting {
				continue
			}
			at := func(t time.Time) float32 { return float32(t.Sub(from).Seconds() / whole) }
			l.bars = append(l.bars, tlBar{at(sp.Start), at(sp.End), sp.State == client.StateWaiting})
			if sp.State == client.StateWorking && sp.Label != "" {
				l.doing = sp.Label
			}
		}
		if len(l.bars) > 0 {
			of[a.TaskID] = append(of[a.TaskID], l)
		}
	}
	var out []tlTeam
	for _, t := range nui.SortTasks(w) {
		if lanes := of[t.ID]; len(lanes) > 0 {
			slices.SortStableFunc(lanes, func(a, b tlLane) int { // the lead first
				if (a.id == t.Lead) == (b.id == t.Lead) {
					return 0
				}
				if a.id == t.Lead {
					return -1
				}
				return 1
			})
			out = append(out, tlTeam{t.ID, nui.TeamName(w, t.ID), lanes})
		}
	}
	return out
}

// phoneAxis are the axis's three words: where it starts, its middle, now.
func phoneAxis(rng string, from, now time.Time) [3]string {
	mid := from.Add(now.Sub(from) / 2)
	switch rng {
	case "today":
		return [3]string{from.Format("15:04"), mid.Format("15:04"), nui.T("now")}
	case "week":
		return [3]string{nui.T(from.Weekday().String()), nui.T(mid.Weekday().String()), nui.T("now")}
	}
	return [3]string{nui.T("2 hours ago"), nui.T("1 hour ago"), nui.T("now")}
}

func (b *boardView) phoneTimeline() {
	p, k, rng := b.p, nui.Tok(), b.st.phoneRng
	// The end of the minute going on, so that a read with nothing new in it
	// changes nothing.
	now := func() time.Time { return time.Now().Truncate(time.Minute).Add(time.Minute) }
	from := func(now time.Time) time.Time {
		if t := tlRange(rng.Get(), nil, now); now.Sub(t) > 15*time.Minute {
			return t
		}
		return now.Add(-15 * time.Minute) // just past midnight
	}
	teams := nui.PickList(p, func(w *client.Workspace) []tlTeam {
		n := now()
		return phoneLanes(w, b.agents.Get(), from(n), n, p.App.MarkOf)
	})
	ui.Row().Style(s.Padding(0, 14), s.Align(s.Center), s.Gap(14), s.Height(24)).Children(func() {
		word := func() string { return rangeWord(rng.Get()) }
		nui.MenuButton(ui.ButtonBase().Style(s.Height(nui.PhoneTap), s.Margin(-10, 0), s.Gap(3), s.TextColor(k.AccentInk)).Label(word).Children(func() {
			kit.PhoneText(word, 14, k.AccentInk).Style(s.FontWeight(600))
			nui.Icon("chevron.down", 13)
		}), func(m *nui.Menu) {
			for _, r := range phoneRanges {
				m.Item(rangeWord(r)).Checked(rng.Get() == r).OnClick(func() { rng.Set(r) })
			}
		})
		ui.Spacer()
		legend := func(col s.Color, text string) {
			ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(12), s.Height(6)).Draw(func(pt *ui.Painter, r ui.Rect) { pt.Fill(r, col, 3) })
				kit.PhoneText(text, 12, k.Text2)
			})
		}
		legend(k.Green, nui.T("Working"))
		legend(k.Orange, nui.T("Waits for you"))
	})
	ui.Show(func() bool { return len(teams.Get()) == 0 }, func() {
		nui.Empty(nui.T("Nobody worked in this time"), nil)
	}, func() {
		words := func() [3]string { n := now(); return phoneAxis(rng.Get(), from(n), n) }
		ui.Row().Style(s.Height(16), s.Padding(0, 14), s.Margin(0, 0, -6, 0), s.Align(s.End)).Children(func() {
			for i, at := range []s.Alignment{s.Start, s.Center, s.End} {
				kit.PhoneText(func() string { return words()[i] }, nui.FSXs, k.Text3).Style(s.Grow(1), s.Basis(0), s.TextAlign(at))
			}
		})
		ui.ForStore(teams, func(t tlTeam) string { return t.id }, func(t *ui.Store[tlTeam]) {
			nui.Card().Style(s.Padding(10, 0, 8, 0)).Children(func() {
				kit.PhoneHead(t.Select(func(t *tlTeam) string { return t.title })).Style(s.Padding(0, 14, 4, 14))
				ui.ForStore(func() []tlLane { return t.Get().lanes }, func(l tlLane) string { return l.id }, b.phoneLane)
			})
		})
	})
}

// phoneLane is an agent's lane; it opens its conversation.
func (b *boardView) phoneLane(st *ui.Store[tlLane]) {
	k, p := nui.Tok(), b.p
	l := st.Peek()
	kit.PhoneRow(l.name).Style(s.Direction(s.Vertical), s.Padding(4, 14), s.Gap(5), s.Justify(s.Center), s.Align(s.Stretch)).OnClick(func() { p.Go("/session/" + l.id) }).Children(func() {
		ui.Row().Style(s.Gap(7), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			nui.Mark(l.icon, l.program, 16)
			kit.PhoneText(st.Select(func(l *tlLane) string { return l.name }), kit.PhoneSub, k.Text).Style(s.FontWeight(600), s.MaxWidth(s.Percent(60)), s.NoShrink(true))
			kit.PhoneText(st.Select(func(l *tlLane) string { return l.doing }), 12, k.Text2).Style(s.Grow(1), s.Basis(0))
			ui.Row().Style(s.Width(14), s.NoShrink(true), s.Justify(s.Center)).Children(func() {
				ui.DynamicOn(st.Select(func(l *tlLane) nui.StateKind { return l.mark }).Get, func(m nui.StateKind) { nui.StateMark(m, 8) })
			})
		})
		line := ui.Box().Style(s.Height(8), s.Width(s.Fill))
		line.Draw(func(pt *ui.Painter, r ui.Rect) {
			pt.Fill(ui.Rect{X: r.X, Y: r.Y + 3.5, W: r.W, H: 1}, k.Hairline, 0)
			pt.Fill(ui.Rect{X: r.X + r.W/2, Y: r.Y, W: 1, H: r.H}, k.Hairline, 0)
			for _, x := range st.Peek().bars {
				col := k.Green
				if x.waits {
					col = k.Orange
				}
				w := max(4, (x.to-x.from)*r.W) // a moment still shows
				pt.Fill(ui.Rect{X: min(r.X+x.from*r.W, r.X+r.W-w), Y: r.Y, W: w, H: r.H}, col, 2.5)
			}
		})
		ui.Effect(func() { st.Get(); line.Repaint() })
	})
}
