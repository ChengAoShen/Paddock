package session

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// composer is the composer's state: the draft, what is attached, the menus
// open, the message on its way (send.go).
type composer struct {
	text *ui.Signal[string]
	ats  *nui.Attachments
	// picked are the worktree's files chosen from the mention menu for the
	// draft.
	picked []string
	// dismissed: Escape closed the slash or mention menu for this text.
	dismissed *ui.Signal[string]
	modelOpen *ui.Signal[bool]
	menu      *ui.Signal[bool] // the slash or mention menu shows
	sending   *ui.Signal[bool]
	sent      *ui.Signal[*sentMsg] // the message last sent, until the Hub has it
}

// empty says, followed, that nothing is typed or attached.
func (cp *composer) empty() bool {
	return len(cp.ats.List.Get()) == 0 && strings.TrimSpace(cp.text.Get()) == ""
}

func newComposer() *composer {
	return &composer{text: ui.NewSignal(""), ats: nui.NewAttachments(), dismissed: ui.NewSignal(""), modelOpen: ui.NewSignal(false), menu: ui.NewSignal(false),
		sending: ui.NewSignal(false), sent: ui.NewSignal[*sentMsg](nil)}
}

// clear empties it.
func (cp *composer) clear() {
	cp.text.Set("")
	cp.ats.Clear()
	cp.picked = nil
	cp.dismissed.Set("")
}

// put puts a message back into the composer, before what is typed there.
func (cp *composer) put(text string, ats []nui.Attachment, picked []string) {
	if cur := cp.text.Peek(); strings.TrimSpace(cur) != "" {
		text += "\n\n" + cur
	}
	cp.text.Set(text)
	cp.ats.List.Set(append(slices.Clip(ats), cp.ats.List.Peek()...))
	cp.picked = append(slices.Clip(picked), cp.picked...)
	cp.dismissed.Set("")
}

// composerView is the composer (session.tsx Composer): a large rounded
// glass card at the bottom. The input on top; under it attach, the agent
// and model pill and the permission-mode pill on the left, and a round send
// button on the right that is Stop while the agent works and its draft is
// empty; with a draft, Send then says how it will go (Queue or Steer) and
// has the other ways in a menu.
func (cv *convo) composerView() {
	switch {
	case !cv.composes():
		ui.Column().Style(s.NoShrink(true), s.Padding(16), s.Align(s.Center)).Children(cv.noComposer)
		return
	case cv.p.Phone:
		cv.phoneComposer() // phone.go
		return
	}
	cp := cv.st.comp
	queued := func() bool { return len(cv.d().Queue) > 0 }
	ui.Column().Style(s.NoShrink(true), s.Padding(8, 24, 20, 24), s.Align(s.Center)).Children(func() {
		// The messages queued sit on the composer's top edge, part of it.
		ui.Show(queued, cv.queueOnComposer)
		box := nui.Glass(ui.Column()).Style(s.Radius(22), s.Padding(12, 12, 8, 16), s.Gap(8), s.Width(s.Fill), s.MaxWidth(colW), s.When(queued, s.Radius(0, 0, 22, 22)))
		box.Children(func() {
			nui.AttachmentsView(cp.ats)
			cv.input(box, nil)
			cv.composerRow()
		})
	})
}

// composes tells whether the conversation has its composer: not on a
// hand-off's history nor a sub-agent's, nor on a device that only views or
// approves. Without it the dock keeps the working line and the queue.
func (cv *convo) composes() bool {
	return cv.full && cv.kind != kindHistory && cv.kind != kindSub
}

// noComposer is what stands in the composer's place.
func (cv *convo) noComposer() {
	switch {
	case cv.kind == kindHistory:
		// Hand-off history is read only: the work goes on in the
		// conversation that took it over.
		cv.handedOn()
	case cv.kind == kindSub:
		cv.subReadOnly()
	default:
		nui.Faint(func() string {
			if nui.Can(cv.w(), "approve") {
				return nui.T("This device can view and approve. Sending needs full permission.")
			}
			return nui.T("This device can only view. Sending needs full permission.")
		}).Style(s.TextAlign(s.Center))
	}
}

// composerRow is the row under the input: attach, the pills, the working
// line, Send or Stop. It folds by the room there is (pills.go).
func (cv *convo) composerRow() {
	cp := cv.st.comp
	drafting := func() bool { return cv.working() && !cp.empty() }
	height := func() float32 { return 32 }
	kit.FoldRow(ui.Box().Style(s.Height(height)), mostFold, height, func(f *kit.Fold) ui.Element {
		cv.foldChanges(f)
		return ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
			cv.attachButton(nil)
			cv.pillsRow(f)
			ui.Show(func() bool { return cv.working() || bgRuns(cv.d()) }, cv.composerWork, func() { ui.Spacer() })
			// No Resume: a message brings a stopped conversation back. While
			// a turn runs the button is Stop; with a draft, Send says how
			// what is typed goes (Stop and send in its menu).
			ui.Show(drafting, cv.sendWorking, cv.roundButton)
		})
	})
}

// attachButton attaches files. A phone attaches by one "+": its menu, a
// sheet from the bottom, takes a photo, picks photos and videos, or files;
// open (nil: its own) is whether the menu shows.
func (cv *convo) attachButton(open *ui.Signal[bool]) {
	ats, a := cv.st.comp.ats, cv.app
	if !cv.p.Phone {
		nui.IconBtn("paperclip", nui.T("Attach images or files"), 16).Style(s.Margin(0, 0, 0, -6), s.NoShrink(true)).OnClick(func() { ats.Pick(a, false) })
		return
	}
	nui.MenuButton(kit.PhoneRound("plus", nui.T("Attach"), false), func(m *nui.Menu) {
		m.Item(nui.T("Camera")).ID("camera").Icon("photo_camera").OnClick(func() { ats.Capture(a) })
		m.Item(nui.T("Photos")).ID("photos").Icon("photo_library").OnClick(func() { ats.Pick(a, true) })
		m.Item(nui.T("Files")).ID("files").Icon("folder").OnClick(func() { ats.Pick(a, false) })
	}, nui.MenuOpts{Open: open})
}

// roundButton is the round Send, or Stop while the agent works and nothing
// is typed (Esc does the same). Send turns into Stop under the pointer: a
// second click before the pointer leaves (a double click) does not stop
// the turn.
func (cv *convo) roundButton() {
	cp := cv.st.comp
	hold := false
	ui.Box().OnHover(func(in bool) {
		if !in {
			hold = false
		}
	}).Style(s.NoShrink(true)).Children(func() {
		ui.Show(func() bool { return cv.working() && !cp.sending.Get() }, func() {
			nui.RoundBtn("stop", nui.T("Stop"), func() bool { return false }).Tooltip(nui.T("Stop") + " (Esc)").OnClick(func() {
				if !hold {
					cv.control("cancel")
				}
			})
		}, func() {
			off := func() bool { return cp.sending.Get() || cp.empty() }
			nui.RoundBtn("arrow.up", nui.T("Send"), off).Tooltip(nui.T("Send") + " (⏎)").OnClick(func() {
				if !off() {
					hold = true
					cv.send("")
				}
			})
		})
	})
}

// sendWorking is Send while the agent works: the button does what Enter does
// and says so (Queue or Steer); the chevron beside it has the other ways,
// and says once why an agent that cannot be steered has no Steer.
func (cv *convo) sendWorking() {
	k, cp := nui.Tok(), cv.st.comp
	label := func() string {
		if cv.workingDelivery(false) == client.DeliverSteer {
			return nui.T("Steer")
		}
		return nui.T("Queue")
	}
	const h, w = 32, 26
	part := s.Of(s.Height(h), s.TextColor(k.AccentFG), s.Background(k.Accent), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Hover(s.Opacity(.9)), s.Disabled(s.Opacity(.35)))
	// One button in two parts: no gap between them, a hairline of the
	// button's own text colour marks where the chevron starts.
	ui.Row().Style(s.Gap(0), s.NoShrink(true)).Children(func() {
		ui.ButtonBase().Style(part, s.Padding(0, 8, 0, 14), s.Radius(h/2, 0, 0, h/2)).Label(label).Disabled(cp.sending).Tooltip(func() string { return label() + " (⏎)" }).
			OnClick(func() { cv.send(cv.workingDelivery(false)) }).Children(func() {
			ui.Text(label).Style(s.FontSize(nui.FSSm), s.FontWeight(600))
		})
		ui.Box().Style(s.Width(1), s.Height(h), s.Background(k.Accent), s.NoShrink(true)).Children(func() {
			ui.Box().Style(s.Width(1), s.Height(h*.5), s.Margin(h*.25, 0, 0, 0), s.Background(k.AccentFG.Alpha(.35)))
		})
		more := ui.ButtonBase().Style(part, s.Width(w), s.Radius(0, h/2, h/2, 0)).Label(nui.T("More ways to send")).Tooltip(nui.T("More ways to send")).Disabled(cp.sending).
			Children(func() { nui.Icon("chevron.down", 14) })
		nui.MenuButton(more, cv.sendWays, nui.MenuEnd)
	})
}

// sendWays are the ways a message goes while the agent works, as a menu's
// items; each sends what is written.
func (cv *convo) sendWays(m *nui.Menu) {
	d := cv.d()
	as := func(how string) func() { return func() { cv.send(how) } }
	m.Item(nui.T("Queue")).Sub(nui.T("After this turn")).OnClick(as(client.DeliverQueue))
	if d.Steer {
		m.Item(nui.T("Steer now")).Sub(nui.T("Into this turn, at its next step")).OnClick(as(client.DeliverSteer))
	}
	m.Item(nui.T("Stop and send")).Sub(nui.T("Stop this turn, then send")).OnClick(as(client.DeliverInterrupt))
	if !d.Steer {
		m.Separator()
		m.Item(nui.T("{0} reads messages only between turns", d.Agent.ProgramName)).Disabled(true)
	}
}

// workingDelivery is how a message sent while the agent works goes: as the
// setting says (queued, unless the person chose to steer and the agent
// takes that), or, with other, the other of the two.
func (cv *convo) workingDelivery(other bool) string {
	steer := cv.app.Settings().WorkingEnter == client.DeliverSteer
	if other {
		steer = !steer
	}
	if steer && cv.d().Steer {
		return client.DeliverSteer
	}
	return client.DeliverQueue
}

// input is the draft: Enter sends (Shift+Enter breaks the line; on a phone
// Enter breaks it, the button sends); while the agent works Enter sends the
// way the setting says and ⌘/Ctrl+Enter the other way; ↑↓ and Tab move in
// the slash and mention menus (choices.go), over box; a pasted image or
// file attaches. While an input method composes, its keys are its own:
// Enter then ends the composition and sends nothing.
func (cv *convo) input(box ui.Element, place *ui.ScrollState) {
	k, cp, phone := nui.Tok(), cv.st.comp, cv.p.Phone
	least, fs := 2, float32(nui.FS)
	if phone {
		least, fs = 1, 16
	}
	in := ui.TextAreaBase(cp.text).Lines(least, 8).Placeholder(func() string {
		switch {
		case cv.stopped():
			return nui.T("Send a message to resume this conversation")
		case phone:
			return nui.T("Send a message")
		}
		return nui.T("Message, drop files, or @ a file or agent")
	})
	pick := cv.choices(in, box)
	in.OnPaste(cp.ats.Paste(cv.app))
	in.OnTextKey(func(tk ui.TextKey) bool {
		if pick.key(tk) {
			return true
		}
		if tk.Key != ui.KeyEnter || tk.Mods != 0 && tk.Mods != ui.Cmd || phone {
			return false
		}
		if !cp.sending.Peek() && !cp.empty() {
			how := ""
			if cv.working() {
				how = cv.workingDelivery(tk.Mods != 0)
			}
			cv.send(how)
		}
		return true
	})
	in.Style(s.MinHeight(0), s.FontSize(fs), s.LineHeight(1.5), s.TextColor(k.Text), s.PlaceholderColor(k.Placeholder), s.CaretColor(k.Accent), s.Width(s.Fill)).Label(nui.T("Send a message"))
	nui.VerticalIn(box, in.Element, place) // in a row of columns, a gesture down scrolls it, not the row
	d := ui.Untrack(cv.d)
	if len(d.Items) == 0 && !d.Busy && !ui.Untrack(cv.stopped) && ui.Untrack(cv.focused) {
		in.AutoFocus() // a conversation started with nothing said: it waits for the first message
	}
}
