package session

import (
	"cmp"
	"fmt"
	"reflect"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"paddock/app/nui/kit/approvals"
)

// A conversation on a phone (SPEC §9): its name and ⋯ in the bar, a line
// under it with its state, its task and its changes; the conversation; what
// needs an answer over the composer, which is one line until it is written
// in. Everything else (the side question, the background tasks, the plan,
// the context's use, the settings) is in the ⋯ or in the composer's line.

// phone lays it out.
func (cv *convo) phone() {
	panel := ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Background(nui.Tok().SheetBG))
	if cv.composes() {
		cv.st.comp.ats.Drop(cv.app, panel)
	}
	cv.narrow = ui.NewMemo(func() bool { return true }) // the ⋯ has what the head has no room for
	panel.Children(func() {
		cv.phoneBar()
		if cv.kind == kindSub {
			cv.subHead() // its own conversation, read-only (subview.go)
		} else {
			cv.phoneInfo()
		}
		nui.HubNotice(cv.p)
		cv.conversation()
	})
	if cv.kind == kindSub {
		return
	}
	// A page put over this one takes its sheets with it.
	planOpen := cv.st.planOpen
	ui.Watch(cv.p.Route.Active, func(on, _ bool) {
		if !on {
			cv.st.changesOpen.Set(false)
			planOpen.Set(false)
		}
	})
	kit.Sheet(planOpen, nui.T("Plan"), func(func()) { planList(cv.plan()) }, nil)
	cv.renameDialog()
	if !cv.bare() {
		kit.Sheet(cv.st.changesOpen, nui.T("Changes"), func(func()) { cv.changes() }, nil)
		cv.sideOver(cv.st.btwOpen.Get)
	}
}

// phoneBar puts the ⋯ in the system's bar, whose title is the agent's name;
// without that bar (or its way back) the page has a bar of its own.
func (cv *convo) phoneBar() {
	p, open := cv.p, ui.NewSignal(false)
	if cv.kind != kindSub {
		nui.MenuSheet(open, cv.phoneMenu)
	}
	more := func() { open.Set(true) }
	inBar := cv.kind == kindSub || p.BarAction(nui.T("More"), "ellipsis", more)
	ui.Show(func() bool { return !p.SystemBar || !p.Router.CanGoBack() }, func() {
		phoneBackBar(p, func() {
			if !p.SystemBar {
				kit.PhoneText(cv.title, 17, nui.Tok().Text).Style(s.FontWeight(600), s.Grow(1), s.Basis(0), s.TextAlign(s.Center))
			}
			ui.Row().Style(s.MinWidth(nui.PhoneTap), s.NoShrink(true), s.Justify(s.End)).Children(func() {
				if !inBar {
					nui.IconBtn("more", nui.T("More"), 20).Style(s.Width(nui.PhoneTap), s.Height(nui.PhoneTap)).OnClick(more)
				}
			})
		})
	})
}

// title is the conversation's name.
func (cv *convo) title() string {
	if cv.kind == kindSecretary {
		return nui.T("Secretary Bot")
	}
	return nui.RoleName(cv.ag.Get())
}

// phoneInfo is the line under the bar: how it is, its task, the context's
// use once it is nearly full, and its changes.
func (cv *convo) phoneInfo() {
	k, p := nui.Tok(), cv.p
	ui.Row().Style(s.Height(nui.PhoneTap), s.Padding(0, 16), s.Gap(8), s.NoShrink(true), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(k.Hairline)).Children(func() {
		cv.statePill()
		task := nui.Pick(p, func(w *client.Workspace) string {
			if cv.kind == kindSecretary {
				return "" // the bar has said its name
			}
			return strings.Join(strings.Fields(cmp.Or(cv.d().Task.Title, taskText(cv.d(), w))), " ")
		})
		kit.PhoneLine(task).Style(s.Grow(1), s.Basis(0))
		ui.Show(func() bool { return windowUsed(cv.ag.Get()) >= 80 }, func() {
			kit.PhoneText(func() string { return nui.T("Context") + fmt.Sprintf(" %.0f%%", windowUsed(cv.ag.Get())) }, kit.PhoneSub, k.OrangeFG).Style(s.NoShrink(true))
		})
		if cv.bare() {
			return
		}
		label := func() string {
			if n := len(cv.d().Files); n > 0 {
				return nui.T("Changes") + fmt.Sprintf(" %d", n)
			}
			return nui.T("Changes")
		}
		ui.ButtonBase().Style(s.Height(nui.PhoneTap), s.Padding(0, 0, 0, 6), s.Gap(4), s.NoShrink(true)).Label(label).OnClick(func() { cv.st.changesOpen.Set(true) }).Children(func() {
			kit.PhoneText(label, 14, k.AccentInk).Style(s.FontWeight(600))
			nui.Icon("chevron.right", 13).Style(s.TextColor(k.AccentInk))
		})
	})
}

// phoneMenu is the ⋯: first what a computer's header and strips show, then
// the conversation's menu.
func (cv *convo) phoneMenu(m *nui.Menu) {
	d := cv.d()
	m.Group(nui.T("View"))
	if !cv.bare() {
		m.Item(nui.T("Side question")).Icon("bubble").OnClick(func() { openSide(cv.st) })
	}
	if n := len(d.Tasks); n > 0 {
		m.Item(nui.T("Background") + fmt.Sprintf(" · %d", n)).Icon("terminal").OnClick(func() { cv.st.bgOpen.Set(true) })
	}
	if len(d.Plan) > 0 {
		m.Item(planLine(d.Plan)).Icon("list.bullet").OnClick(func() { cv.st.planOpen.Set(true) })
	}
	if share := windowUsed(d.Agent); share >= 0 {
		ok, _ := canCompact(d)
		m.Item(nui.T("Context") + fmt.Sprintf(" %.0f%%", share)).Icon("gauge").Sub(nui.T("Compact now") + " · " + nui.T("Summarize to free up context")).Disabled(!ok || !cv.full).OnClick(func() {
			cv.app.Confirm(nui.Question{Text: nui.T("Compact now") + "? " + nui.T("Summarize to free up context"), OK: nui.T("Compact now"), Safe: true, Do: cv.compactNow})
		})
	}
	if cv.full {
		cv.menu(m)
	} else {
		m.Separator()
		cv.findItem(m)
	}
}

// renameDialog renames the agent; the ⋯'s Rename… opens it.
func (cv *convo) renameDialog() {
	open := cv.st.renaming
	was := func() string { return ui.Untrack(cv.ag.Get).Name }
	text := ui.NewSignal("")
	ui.Watch(open.Get, func(on, _ bool) {
		if on {
			text.Set(was())
		}
	})
	save := func() {
		open.Set(false)
		if to := strings.TrimSpace(text.Peek()); to != "" && to != was() {
			cv.rename(to)
		}
	}
	kit.Sheet(open, nui.T("Rename"), func(func()) {
		nui.TextBox(text, "").OnSubmit(save).MaxLength(32).Style(s.Height(nui.PhoneTap), s.FontSize(16)).AutoFocus().Label(nui.T("Rename"))
		ui.Row().Style(s.Gap(10)).Children(func() {
			kit.PhoneBtn(nui.T("Cancel"), nui.BtnDefault).OnClick(func() { open.Set(false) })
			kit.PhoneBtn(nui.T("Save"), nui.BtnPrimary).Disabled(func() bool { return strings.TrimSpace(text.Get()) == "" }).OnClick(save)
		})
	}, nil)
}

// ── Over the composer ───────────────────────────────────────

// keysUp says, followed, that the keyboard is up: the window's inset at the
// bottom is the keyboard's, not the home indicator's.
func keysUp() func() bool {
	safe := ui.Current().SafeArea()
	return func() bool { return safe.Get().Bottom >= 120 }
}

// answerRest is how long an approval that took the place of another in the
// card over the composer does not take a tap: it may be the second of two
// meant for the one before.
const answerRest = 700 * time.Millisecond

// phoneDock is what stands over a phone's composer: this agent's approval,
// to answer there; the way to the rest that waits, its team's for a lead;
// and what the composer has no place for. With the keyboard up only the
// composer is there.
func (cv *convo) phoneDock() {
	k, d, up := nui.Tok(), cv.d, keysUp()
	first := nui.PickList(cv.p, func(w *client.Workspace) client.Approval {
		for _, ap := range waitingHere(cv.app, d(), w) {
			if ap.SessionID == cv.id {
				return ap
			}
		}
		return client.Approval{}
	})
	// What waits of this agent, and for a lead of its team; its own errors
	// are in the conversation.
	needs := approvals.NewNeeds(cv.p, func(w *client.Workspace, it client.AttentionItem) bool {
		if it.SessionID == cv.id {
			return it.ApprovalID != ""
		}
		return it.SessionID != "" && inTeam(d(), it.SessionID)
	})
	cv.showNeed = needs.OpenApproval
	ui.Watch(func() string { return first.Get().ID }, func(id, _ string) { cv.pinned.Set(id) })
	cv.pinned.Set(ui.Untrack(first.Get).ID)
	rest := func() []client.AttentionItem {
		var out []client.AttentionItem
		for _, it := range needs.List() {
			if it.ApprovalID == "" || it.ApprovalID != first.Get().ID {
				out = append(out, it)
			}
		}
		return out
	}
	inert := ui.NewSignal(false)
	c := ui.Current()
	ui.Watch(func() string { return first.Get().ID }, func(id, was string) {
		if id != "" && was != "" {
			inert.Set(true)
			c.After(answerRest, func() { inert.Set(false) })
		}
	})
	own := !cv.composes()
	queue := func() bool { return own && len(d().Queue) > 0 }
	works := func() bool { return own && (turnRuns(d()) || bgRuns(d())) }
	goal := func() bool { return d().Goal != nil }
	asks := func() bool { return first.Get().ID != "" }
	// Not while the page first finds its end.
	settled := ui.NewSignal(false)
	c.After(answerRest, func() { settled.Set(true) })
	away := func() bool { return settled.Get() && !cv.list.AtEnd() && len(cv.tl.Get().rows) > 4 }
	size := c.Size()
	ui.Show(func() bool { return !up() && (asks() || len(rest()) > 0 || queue() || works() || goal() || away()) }, func() {
		ui.Column().Style(s.NoShrink(true), s.Padding(6, 12, 0, 12), s.Gap(8)).Children(func() {
			ui.Show(away, func() {
				kit.PhoneLink(nui.T("Jump to latest")).Style(s.AlignSelf(s.Center), s.Margin(-6, 0)).OnClick(func() { cv.list.ScrollToEnd() })
			})
			ui.DynamicOnFunc(first.Get, func(ap client.Approval) {
				if ap.ID == "" {
					return
				}
				nui.Card().Style(s.BorderColor(k.Orange.Alpha(.6)), s.MaxHeight(func() float32 { return size.Get().Height * .45 })).Label(nui.T("Waiting for your approval")).IgnoreInput(inert).Children(func() {
					nui.Scroll().Style(s.Shrink(1), s.MinHeight(0)).Children(func() {
						ui.Column().Style(s.Padding(12, 14-nui.ScrollGutter, 12, 14)).Children(func() { approvals.Here(cv.p, ap) })
					})
				})
			}, func(a, b client.Approval) bool { return reflect.DeepEqual(a, b) })
			ui.Show(func() bool { return len(rest()) > 0 }, func() {
				text := func() string {
					if d().Agent.Role == client.RoleLead && len(d().Team) > 1 {
						return nui.T("{0} in the team wait for you", len(rest()))
					}
					return nui.T("{0} more wait for you", len(rest()))
				}
				nui.CardList(func() {
					kit.PhoneRow(text).OnClick(func() {
						if l := ui.Untrack(rest); len(l) > 0 {
							needs.Open(l[0].ID)
						}
					}).Children(func() {
						nui.Dot(k.Orange, 8)
						kit.PhoneText(text, 14, k.Text).Style(s.Grow(1), s.Basis(0))
						kit.PhoneMore()
					})
				})
			})
			ui.Show(queue, func() { stripBox().Label(nui.T("Queued")).Style(s.Padding(2, 0)).Children(cv.queueLines) })
			ui.Show(works, cv.workFallback) // worknow.go
			ui.Show(goal, func() { stripBox().Label(nui.T("Goal")).Children(cv.goalRow) })
		})
	})
}

func inTeam(d *client.SessionDetail, id string) bool {
	if d.Agent.Role != client.RoleLead {
		return false
	}
	for _, a := range d.Team {
		if a.ID == id {
			return true
		}
	}
	return false
}

// ── The composer ────────────────────────────────────────────

// phoneComposer is a phone's: one line, the attach button, the input and
// Send or Stop; written in, the input has the width, and under it the line
// that says the model and the permissions and opens all of the agent's
// settings, and the ways to send.
func (cv *convo) phoneComposer() {
	cp, up := cv.st.comp, keysUp()
	c := ui.Current()
	// While the attach menu is open too: it takes the keyboard away, and the
	// button whose menu it is went with the line it is on. The menu closed as
	// it opened, and the keyboard came back.
	attaching := ui.NewSignal(false)
	wide := ui.NewMemo(func() bool { return up() || !cp.empty() || attaching.Get() })
	queued := func() bool { return len(cv.d().Queue) > 0 }
	var sent time.Time // when Send was last pressed: Stop then takes its place
	send := func() {
		if cp.sending.Peek() || ui.Untrack(cp.empty) {
			return
		}
		sent = c.Now()
		how := ""
		if ui.Untrack(cv.working) {
			how = ui.Untrack(func() string { return cv.workingDelivery(false) })
		}
		cv.send(how)
	}
	stop := func() {
		if sent.IsZero() || c.Now().Sub(sent) > answerRest {
			cv.stopTurn()
		}
	}
	stops := func() bool { return cv.working() && !cp.sending.Get() }
	arrow := func() {
		label := func() string {
			switch {
			case !cv.working():
				return nui.T("Send")
			case cv.workingDelivery(false) == client.DeliverSteer:
				return nui.T("Steer")
			}
			return nui.T("Queue")
		}
		kit.PhoneRound("arrow.up", label, true).Disabled(func() bool { return cp.sending.Get() || cp.empty() }).OnClick(send)
	}
	ui.Column().Style(s.NoShrink(true), s.Padding(8, 12)).Children(func() {
		ui.Show(queued, cv.queueOnComposer)
		box := nui.Glass(ui.Column()).Style(s.Radius(24), s.Padding(4), s.Width(s.Fill), s.When(queued, s.Radius(0, 0, 24, 24)))
		box.Children(func() {
			ui.Show(func() bool { return len(cp.ats.List.Get()) > 0 }, func() {
				ui.Column().Style(s.Padding(8, 10, 0, 10)).Children(func() { nui.AttachmentsView(cp.ats) })
			})
			ui.Show(func() bool {
				if !cv.working() {
					return false
				}
				_, waits := nui.SeatWaiting(cv.id)
				return waits
			}, func() { ui.Row().Style(s.Padding(0, 10)).Children(func() { nui.SeatWaitRow(cv.p, cv.seat) }) })
			// The input is the same one in both: it keeps the focus.
			ui.Row().Style(s.Align(s.Center), s.MinWidth(0)).Children(func() {
				ui.Show(func() bool { return !wide.Get() }, func() { cv.attachButton(nil) })
				place := ui.NewScrollState()
				nui.FingerScroll(ui.Row().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Padding(10, 8), s.When(wide, s.Padding(10, 12, 4, 12))), place).Children(func() { cv.input(box, place) })
				ui.Show(func() bool { return !wide.Get() }, func() {
					ui.Show(stops, func() { kit.PhoneRound("stop", nui.T("Stop"), true).Disabled(cv.st.stopping).OnClick(stop) }, arrow)
				})
			})
			ui.Show(wide, func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(2), s.MinWidth(0)).Children(func() {
					cv.attachButton(attaching)
					cv.settingsLine()
					ui.Show(stops, func() { kit.PhoneRound("stop", nui.T("Stop"), false).Disabled(cv.st.stopping).OnClick(stop) })
					arrow()
				})
			})
		})
	})
}

// settingsLine says the model and the permissions, and opens the sheet of
// all that is set for the agent; while it works and something is written,
// the ways to send it are first there.
func (cv *convo) settingsLine() {
	k := nui.Tok()
	mode := func() (string, bool) {
		a := cv.modeAgent()
		_, label, _ := modeLook(a)
		return label, a.Mode == "bypass"
	}
	text := func() string {
		_, model := nui.SeatNames(cv.w(), cv.seat())
		label, _ := mode()
		return model + " · " + label
	}
	models := cv.st.comp.modelOpen
	nui.SeatModelSheet(cv.p, models, cv.seat, cv.applySeat)
	b := ui.ButtonBase().Style(s.Height(nui.PhoneTap), s.Gap(4), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Justify(s.Start)).Label(func() string { return nui.T("Model and permissions") + ": " + text() }).Children(func() {
		kit.PhoneText(text, kit.PhoneSub, func() s.Color {
			if _, bypass := mode(); bypass {
				return k.GoldFG // the one sign that nothing asks
			}
			return k.Text2
		})
		nui.Icon("chevron.down", 12).Style(s.TextColor(k.Text3), s.NoShrink(true))
	})
	nui.MenuButton(b, func(m *nui.Menu) {
		if cv.working() && !cv.st.comp.empty() {
			m.Group(nui.T("Send this message"))
			cv.sendWays(m)
		}
		m.Group(nui.T("Model and permissions"))
		prog, model := nui.SeatNames(cv.w(), cv.seat())
		m.Submenu(nui.T("Program"), func(m *nui.Menu) { nui.SeatProgramItems(cv.p, m, cv.seat, cv.applySeat) }).Trailing(prog)
		m.Item(nui.T("Model")).Trailing(model).OnClick(func() { models.Set(true) })
		label, _ := mode()
		m.Submenu(nui.T("Permission mode"), cv.modeMenu).Trailing(label)
		if effort, ok := cv.effortText(); ok {
			m.Submenu(nui.T("Reasoning effort"), cv.effortMenu).Trailing(effort)
		}
		for _, o := range client.OtherOptions(cv.d().Options) {
			cv.optionItem(m, o)
		}
	})
}

func (cv *convo) applySeat(ch nui.SeatChange) { nui.ApplySeat(cv.app, cv.id, ch) }
