package graph

import (
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// ── Small pieces ──

// panelFS is the size of a pill in the side card, where nothing zooms.
func panelFS() float32 { return nui.FSXs }

// pill is a card's pill: one size from the small text, h high.
func pill(v pillVM, fs, h func() float32) ui.Element {
	k := nui.Tok()
	fg, bg := k.GrayFG, k.GrayBG
	switch v.tone {
	case nui.ToneOK:
		fg, bg = k.GreenFG, k.GreenBG
	case nui.ToneWarn:
		fg, bg = k.OrangeFG, k.OrangeBG
	case nui.ToneError:
		fg, bg = k.RedFG, k.RedBG
	case nui.ToneAccent:
		fg, bg = k.BlueFG, k.BlueBG
	case nui.ToneGold:
		fg, bg = k.GoldFG, k.Gold.Alpha(.2)
	}
	e := kit.Fill(ui.Row().Style(style.Height(h), style.Padding(sides(fs, .65))), bg, 999).Style(style.NoShrink(true), style.Align(style.Center))
	if v.tip != "" {
		e.Tooltip(v.tip).Label(v.tip)
	}
	return e.Children(func() {
		ui.Text(v.text).Style(style.FontSize(fs), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true))
	})
}

// sides is a padding of by times fs left and right, followed.
func sides(fs func() float32, by float32) func() style.Edges {
	return func() style.Edges { return style.Pad(0, fs()*by) }
}

// panelPill is a pill in the side card.
func panelPill(text string, tone nui.Tone) ui.Element {
	return pill(pillVM{text: text, tone: tone}, panelFS, times(panelFS, 1.8))
}

// pillH is the height of a card's pill: 1.8em, down to 1.45em while the
// cards are tight (zoomed out towards the smallest size that shows their
// three lines), so that the lines still fit the card.
func (g *gview) pillH(fs func() float32) func() float32 {
	return func() float32 {
		if g.tight() {
			return fs() * (1.45 + .35*g.tightOf())
		}
		return fs() * 1.8
	}
}

// pillOf is a card's pill v, followed.
func (g *gview) pillOf(v func() pillVM, fs func() float32) {
	ui.DynamicOn(v, func(v pillVM) {
		if v.text != "" {
			pill(v, fs, g.pillH(fs))
		}
	})
}

// statePill is an agent's state (board.tsx StatePill).
func (g *gview) statePill(a *client.Agent) pillVM {
	switch {
	case a.Offline:
		return pillVM{text: nui.T("Offline"), tone: nui.ToneWarn}
	case a.Shown() == client.StatusWaiting:
		return pillVM{text: nui.T("Waiting for approval"), tone: nui.ToneWarn}
	case a.Role == client.RoleLead && a.Status == client.StatusRunning:
		for _, x := range g.w().Agents {
			if x.TaskID == a.TaskID && x.Role != client.RoleLead && x.Role != client.RoleSubagent && x.Status == client.StatusRunning {
				return pillVM{text: nui.T("Coordinating"), tone: nui.ToneAccent}
			}
		}
	case a.Asleep:
		return pillVM{text: nui.AsleepText(*a)} // as the sidebar and the conversation's head say, not "Stopped"
	}
	if a.Background {
		return pillVM{text: nui.T("Running in the background"), tone: nui.ToneOK}
	}
	v := pillVM{text: stateWord(string(a.Status))}
	switch a.Status {
	case client.StatusRunning, client.StatusStarting:
		v.tone = nui.ToneOK
	case client.StatusError:
		v.tone = nui.ToneError
	}
	return v
}

// waitingPill is how many approvals wait.
func waitingPill(n int) pillVM {
	return pillVM{text: nui.T("Awaiting approval · {0}", n), tone: nui.ToneWarn}
}

// statusTag is a card's pill.
func (g *gview) statusTag(a *client.Agent) pillVM {
	f := g.f()
	switch n := f.approvals[a.ID]; {
	case a.Planned:
		return pillVM{text: nui.T("Planned")}
	case a.Draft:
		return pillVM{text: nui.T("Draft")}
	case !f.machines.of(a).online:
		return pillVM{text: nui.T("Offline")}
	case len(f.attn[a.ID]) > 0:
		// The orange notice says it, in the pill's place (notice).
		return pillVM{}
	case n > 0:
		return waitingPill(n)
	}
	return g.statePill(a)
}

func bypassTip(a *client.Agent) string {
	if !a.ModeUntil.IsZero() {
		if left := int(math.Round(time.Until(a.ModeUntil).Minutes())); left > 0 {
			return nui.T("Bypass for {0} more min: everything runs without asking", left)
		}
	}
	return nui.T("Bypass: everything runs without asking")
}

// bypass is a card's gold bypass mark, with a one-click revoke.
func (g *gview) bypass(id string, vm *ui.Memo[cardVM], fs func() float32) {
	g.bypassMark(id, func() string { return vm.Get().bypass }, fs, g.pillH(fs))
}

// bypassMark is the bypass mark while tip, its tooltip, says something.
func (g *gview) bypassMark(id string, tip func() string, fs, h func() float32) {
	k := g.k
	ui.Show(func() bool { return tip() != "" }, func() {
		g.tip(kit.Fill(ui.Row().Style(style.Height(h), style.Padding(sides(fs, .65)), style.Gap(3)), k.Gold.Alpha(.2), 999).
			Style(style.Shadow(style.BoxShadow{Spread: 1, Color: k.Gold.Alpha(.45), Inset: true}), style.NoShrink(true), style.Align(style.Center)), tip).Children(func() {
			ui.Text(nui.Bypass()).Style(style.FontSize(fs), style.FontWeight(600), style.TextColor(k.GoldFG), style.SingleLine(true))
			ui.Show(g.full, func() {
				g.tip(ui.ButtonBase().Style(style.Width(fs), style.Height(fs), style.TextColor(k.GoldFG), style.Hover(style.TextColor(k.RedFG))).
					Label(nui.T("Revoke bypass")), words(nui.T("Revoke bypass"))).
					Children(func() { icon("xmark", times(fs, .8)) }).
					OnClick(func() { g.act("revoke", id) })
			})
		})
	})
}

// stateMark is a card's state mark.
func stateMark(a *client.Agent, pend int, off, unread bool) nui.StateKind {
	st := a.Status
	switch {
	case off:
		return nui.MarkNone
	case pend > 0:
		st = client.StatusWaiting
	case a.Background:
		st = client.StatusRunning
	case a.Asleep && st == client.StatusStopped:
		st = client.StatusIdle
	}
	m := nui.MarkOfStatus(st)
	if unread {
		m = max(m, nui.MarkUnread)
	}
	return m
}

// logo is the program's mark, as large as size says.
func (g *gview) logo(vm *ui.Memo[cardVM], size func() float32) {
	type who struct{ icon, name string }
	scaled(size, 24, func() {
		ui.DynamicOn(func() who { return who{vm.Get().icon, vm.Get().program} }, func(w who) { nui.Mark(w.icon, w.name, 24) })
	})
}

// markDot is the program's mark with its state's mark at the corner.
func (g *gview) markDot(vm *ui.Memo[cardVM], size func() float32) {
	m := func() nui.StateKind { return vm.Get().mark }
	ui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true)).Children(func() {
		g.logo(vm, size)
		ui.Show(func() bool { return m() != nui.MarkNone }, func() {
			side := func() float32 { return size()*.34 + 4/g.kq.Get() }
			off := times(size, -.14)
			kit.Fill(ui.Box().Style(style.Position(style.Absolute), style.Right(off), style.Bottom(off), style.Width(side), style.Height(side)), g.k.SegOn, 999).
				Style(style.Align(style.Center), style.Justify(style.Center)).Children(func() { mark(m, times(size, .34)) })
		})
	})
}

func itoa(n int) string { return strconv.Itoa(n) }

// name is an agent's name, or the field renaming it.
func (g *gview) name(id string, vm *ui.Memo[cardVM], fs func() float32) {
	k, s := g.k, g.s
	ui.Show(func() bool { return s.renaming.Get() == id }, func() {
		was := ""
		if a := ui.Untrack(func() *client.Agent { return g.findAgent(id) }); a != nil {
			was = a.Name
		}
		text := ui.NewSignal(was)
		done := func() { g.rename(id, text.Peek()) }
		in := ui.TextInput(text).MaxLength(40).OnSubmit(done)
		kit.Fill(in.AutoFocus(), k.FieldBG, 6).Style(style.FontSize(fs), style.FontWeight(600), style.Grow(1), style.MinWidth(0), style.Height(times(fs, 1.6)), style.Padding(0, 6),
			style.BorderWidth(1), style.BorderColor(k.Accent), style.Shadow(style.BoxShadow{Spread: 3, Color: k.AccentSoft})).
			Label(nui.T("Rename")).OnShortcut(0, ui.KeyEscape, func() { s.renaming.Set("") }).OnFocusLeave(done)
	}, func() {
		ui.Text(func() string { return vm.Get().name }).Style(one, style.FontSize(fs), style.FontWeight(600), style.TextColor(k.Text), style.Shrink(1), style.Grow(1))
	})
}

// histCount is how many sessions held the place before (hand-off history,
// history.go), a small mark beside the name; nothing when none.
func (g *gview) histCount(vm *ui.Memo[cardVM], fs func() float32) {
	ui.Show(func() bool { return vm.Get().history > 0 }, func() {
		g.tip(ui.Row().Style(style.Gap(times(fs, .3)), style.Align(style.Center), style.NoShrink(true)), func() string {
			return nui.T("{0} earlier sessions in this place", vm.Get().history)
		}).Children(func() {
			icon("arrow.uturn.backward", fs, g.k.Text3)
			ui.Text(func() string { return itoa(vm.Get().history) }).Style(style.FontSize(fs), style.TextColor(g.k.Text3), style.FontFeatures("tnum"))
		})
	})
}

// notice says on a card what needs the person, at the end of its first
// line, in the state's place; where small says the card is, it is the
// number alone, so that the name keeps its room. h is its height. It opens the item, or the
// side card when several wait.
func (g *gview) notice(id string, vm *ui.Memo[cardVM], fs, h func() float32, small func() bool) {
	k, s := g.k, g.s
	label := func() string { return vm.Get().notice }
	ui.Show(func() bool { return label() != "" }, func() {
		words := func() string {
			switch n := vm.Get().needs; {
			case small():
				return itoa(n)
			case n > 1:
				return nui.T("Needs you") + " · " + itoa(n)
			}
			return label()
		}
		g.tip(kit.Fill(ui.ButtonBase().Style(style.Height(h), style.MinWidth(h), style.Padding(sides(fs, .55)), style.NoShrink(true)), k.Orange, 999).
			Style(style.TextColor(style.RGB(255, 255, 255))).Label(label), label).
			Children(func() {
				ui.Text(words).Style(style.FontSize(fs), style.FontWeight(700), style.SingleLine(true), style.FontFeatures("tnum"))
			}).
			OnClick(func() {
				if items := g.f().attn[id]; len(items) == 1 {
					if path := nui.AttentionPath(items[0]); path != "" {
						g.p.Go(path)
						return
					}
				}
				s.lastInput = g.now()
				s.selected.Set(id)
				if g.p.Phone {
					s.sheet.Set(id)
				}
			})
	})
}
