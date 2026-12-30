// Package session is the native session page (frontend/src/pages/
// session.tsx and split.tsx): the conversation (user bubbles, the agent's Markdown streaming, thinking,
// tool calls, sub-agents, approvals, deliverables, checkpoints, splits),
// the composer, the worktree's changes, and splitting a conversation into
// lines.
//
// The team's agents are the sidebar's tree (nui/nav.go), not a column here.
//
// Files: session.go lays out the page (desktop and phone), columns.go the
// row of conversations, head.go the header and its menu, items.go the
// timeline, dock.go the strips over the composer (approval, plan, queue,
// work),
// composer.go the composer, changes.go the changes panel, find.go the
// search in the conversation, actions.go a message's actions, split.go the
// split cards, panel and rejoin dialog, files.go images and attachments,
// side.go the side question ("/btw") and its panel, background.go the
// background tasks, Codex's reviews and its goal.
package session

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func init() {
	nui.Register(nui.PageDef{Head: "session", Title: "Conversation", OwnStage: true, PhoneScreen: true, View: view})
}

// Panel widths (layout.tsx usePanelWidth's defaults).
const (
	sideW   = 340
	sideMin = 300 // the least a panel beside it is dragged to
	minConv = 520 // contentMin: the conversation's least width
)

// sessionID is the route's session: "a-lead" of /session/a-lead.
func sessionID(p *nui.Page) string {
	id, _, _ := strings.Cut(p.Rest, "/")
	return id
}

// loadDetail reads the session (refreshed on its changes).
func loadDetail(p *nui.Page, id string) *nui.Loaded[*client.SessionDetail] {
	return nui.Load(p, "session:"+id, func(ctx context.Context, src client.Source) (*client.SessionDetail, error) {
		return src.Session(ctx, id)
	})
}

// view is the page: on a phone the route's conversation, on a desktop the
// row of columns, the route's the focused one (columns.go).
func view(p *nui.Page) {
	id := sessionID(p)
	if p.SystemBar {
		p.Route.HideTabs(true) // a conversation has the screen, without the bar of tabs
	}
	yes := func() bool { return true }
	switch {
	case id == "":
		p.SetTitle(func() string { return nui.T("Conversation") })
		frame(p, func() { nui.Empty(nui.T("No conversation"), nil) })
	case p.Phone:
		openConversation(p, id, yes, yes)
	default:
		columns(p)
	}
}

// frame shows a state of the page (loading, not found) where the page goes.
func frame(p *nui.Page, body func()) {
	if p.Phone {
		ui.Column().Style(s.Grow(1)).Children(func() {
			phoneBack(p)
			nui.HubNotice(p)
			body()
		})
		return
	}
	nui.Panel().Style(s.Grow(1), s.MinWidth(0), s.Padding(18, 20)).Children(body)
}

// phoneBack is the phone's back bar, where the system's bar has no back
// button: without that bar, or for a conversation opened with nothing
// behind it.
func phoneBack(p *nui.Page) {
	ui.Show(func() bool { return !p.SystemBar || !p.Router.CanGoBack() }, func() { phoneBackBar(p, nil) })
}

// phoneBackBar is the bar itself; more adds to it after the button.
func phoneBackBar(p *nui.Page, more func()) {
	ui.Row().Style(s.Height(52), s.Padding(0, 8), s.Gap(8), s.NoShrink(true), s.Align(s.Center)).Children(func() {
		ui.ButtonBase().Style(s.Height(nui.PhoneTap), s.Padding(0, 4), s.Gap(2), s.NoShrink(true), s.TextColor(nui.Tok().AccentInk)).Label(nui.T("Back")).Children(func() {
			nui.Icon("chevron.left", 18)
			ui.Text(nui.T("Back")).Style(s.FontSize(16))
		}).OnClick(func() {
			if ui.Untrack(p.Router.CanGoBack) {
				p.Back()
			} else {
				p.Replace("/board")
			}
		})
		if more != nil {
			more()
		}
	})
}

// openConversation shows conversation id: loading until it is read, what to
// do when there is none, else itself.
func openConversation(p *nui.Page, id string, focused, alone func() bool) {
	det := loadDetail(p, id)
	missing := waitFor(p, id, det)
	type stage struct {
		is   string // "off", "missing", "loading" or "" once it is read
		kind convKind
		full bool
	}
	off := nui.Pick(p, func(w *client.Workspace) bool { return secretaryOff(w, id) })
	may := nui.Pick(p, func(w *client.Workspace) bool { return nui.Can(w, "full") })
	now := ui.NewMemo(func() stage {
		if d := det.Value(); d != nil {
			return stage{kind: kindOf(d.Agent), full: may.Get()}
		}
		switch {
		case off.Get():
			return stage{is: "off"}
		case missing.Get():
			return stage{is: "missing"}
		}
		return stage{is: "loading"}
	})
	ui.DynamicOn(now.Get, func(v stage) {
		title := func(words string) {
			ui.Show(focused, func() { p.SetTitle(func() string { return nui.T(words) }) })
		}
		switch v.is {
		case "":
			newConvo(p, id, det, v.kind, v.full, focused, alone).page()
		case "off":
			title("Secretary Bot")
			frame(p, func() { secretaryOffView(p) })
		case "missing":
			// Not the page before's title in the bar, and a way on.
			title("Conversation")
			frame(p, func() { notFound(p, id, det) })
		default:
			title("Conversation")
			frame(p, func() { nui.Loading() })
		}
	})
}

// How long a conversation that cannot be read is waited for: one just
// started is not in the Hub's list yet when the page opens (the Hub answers
// the start first), and reading it then fails. It is read again meanwhile;
// one the workspace lists is on its way, and is waited for longer.
const (
	waitNew    = 4 * time.Second
	waitListed = 20 * time.Second
	waitAgain  = 400 * time.Millisecond // between two reads, a little longer each time
)

// waitFor says, followed, that conversation id is missing: its read failed,
// and went on failing.
func waitFor(p *nui.Page, id string, det *nui.Loaded[*client.SessionDetail]) *ui.Signal[bool] {
	c := ui.Current()
	missing := ui.NewSignal(false)
	listed := nui.Pick(p, func(w *client.Workspace) bool { _, ok := agentOf(w, id); return ok })
	began, tries := c.Now(), 0
	again := func() { p.App.Reload("session:" + id) }
	ui.WatchFunc(func() bool {
		d := det.Get()
		return d.Ready && !d.Loading && d.Value == nil
	}, func(failed, _ bool) {
		if !failed {
			return
		}
		most := waitNew
		if ui.Untrack(listed.Get) {
			most = waitListed
		}
		if c.Now().Sub(began) >= most {
			missing.Set(true)
			return
		}
		tries++
		ui.OnCleanup(c.After(time.Duration(tries)*waitAgain, again))
	}, nil)
	// It came to the list after all: read it, whatever was said.
	ui.Watch(listed.Get, func(on, _ bool) {
		if on && missing.Peek() {
			began, tries = c.Now(), 0
			missing.Set(false)
			again()
		}
	})
	return missing
}

// notFound says there is no such conversation, why it could not be read,
// and the ways on.
func notFound(p *nui.Page, id string, det *nui.Loaded[*client.SessionDetail]) {
	nui.Empty(nui.T("Conversation not found"), func() {
		nui.ShownLine(func() string {
			if err := det.Get().Err; err != nil {
				return nui.ErrText(err)
			}
			return ""
		}, nil, s.TextColor(nui.Tok().Text2))
		ui.Row().Style(s.Gap(8)).Children(func() {
			nui.Btn(nui.T("Try again"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { p.App.Reload("session:" + id) })
			nui.Btn(nui.T("Conversations"), "", nui.BtnDefault, nui.BtnSm).OnClick(func() { p.Go("/sessions") })
		})
	})
}

// onShown is told of each conversation as it is shown (tests).
var onShown func(cv *convo)

// page is the conversation as the page, or a column, shows it.
func (cv *convo) page() {
	if onShown != nil {
		onShown(cv)
	}
	cv.shown()
	if cv.p.Phone {
		cv.phone()
	} else {
		cv.desktop()
	}
	cv.overlays()
}

// shown is what a conversation shown does: it is marked seen; the focused
// one names the window and takes the page's keys.
func (cv *convo) shown() {
	cv.app.SessionShown(cv.p, cv.id)
	if cv.kind == kindSecretary { // secretary.go
		cv.secretarySeen()
	}
	// A sub-agent the workspace did not know yet, opened from anywhere
	// (nui.OpenAgent asks for its card): on the desktop its own
	// conversation, read-only, beside this one (subview.go); else its card
	// here.
	ui.Watch(func() string { cv.tl.Get(); return cv.app.SubSeek(cv.id) }, func(sub, _ string) {
		if sub == "" {
			return
		}
		if item := subCardOf(cv.d(), cv.w(), sub); item != "" {
			cv.app.SubSeekDone(cv.id)
			if own := subOf(cv.d(), cv.w(), item); !cv.p.Phone && own != "" {
				openBeside(cv.app, own)
			} else {
				cv.st.seek.Set(item)
			}
		}
	})
	ui.Show(cv.focused, func() {
		cv.p.SetTitle(cv.title)
		// ?approval=: a link to an approval's card.
		ui.Watch(func() string { return cv.p.Query("approval") }, func(link, _ string) {
			if link != cv.st.approvalLink {
				cv.st.approvalLink = link
				if link != "" {
					cv.showApproval(link)
				}
			}
		})
		cv.keys()
	})
}

// keys are the page's: those of the focused conversation.
func (cv *convo) keys() {
	st, app := cv.st, cv.app
	ui.Shortcut(ui.Cmd, ui.KeyF, func() { openFind(st) })
	if !cv.bare() && cv.kind != kindSub {
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyB, func() { toggleSide(st) })
		if cv.full {
			ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyS, func() { cv.openSplit(cv.selection(), "") })
		}
	}
	if cv.p.Phone {
		return // Android's Back arrives as Escape, and going back must not stop the agent
	}
	// Escape closes what it is for, the first of: the find bar, the side
	// panel; else it stops the running turn. A menu, a dialog or a drawer
	// takes it before (a shortcut is not seen behind one), and nothing is
	// stopped while the side question is open.
	ui.Shortcut(0, ui.KeyEscape, func() {
		switch {
		case st.find.open.Peek():
			closeFind(st)
		case st.comp.menu.Peek():
			st.comp.dismissed.Set(st.comp.text.Peek())
		case st.btwOpen.Peek() || cv.bgOpen.Peek():
		case !cv.bare() && panelsOf(app).side.Peek() != "":
			closeSide(app)
		case cv.kind != kindSub && turnRuns(cv.d()):
			cv.stopTurn()
		}
	})
}

// desktop lays out the conversation and its panels side by side, by the room
// there is (LAYOUT.md §4): alone, they dock beside it where they fit; in a
// row of columns, or with no room, they show over it.
func (cv *convo) desktop() {
	size, app := ui.Current().Size(), cv.app
	row := ui.Row().Style(s.Grow(1), s.MinHeight(0), s.MinWidth(0), s.Align(s.Stretch))
	room := cv.p.Room(row, -2*nui.PageSide-2)
	sw := func() float32 {
		if nui.BPOf(size.Get().Width) != nui.BPW {
			return 300
		}
		return sideW
	}
	fits := func(n float32) bool { return cv.alone() && room()-n*(sw()+nui.Gap) >= minConv }
	plain := !cv.bare() && cv.kind != kindSub
	asks := func() bool { return plain && cv.st.btwOpen.Get() }
	side := func() bool { return plain && sideOpen(app) && cv.focused() }
	// The side question docks before the changes do (it is what was just
	// asked for), and goes over the conversation only when it cannot.
	askDocked := ui.NewMemo(func() bool { return asks() && fits(1) })
	sideDocked := ui.NewMemo(func() bool {
		if askDocked.Get() {
			return side() && fits(2)
		}
		return side() && fits(1)
	})
	// As wide as it was dragged, while the conversation keeps its least
	// width; two panels share the room.
	most := func() float32 {
		n := float32(1)
		if askDocked.Get() && sideDocked.Get() {
			n = 2
		}
		return (room()-minConv)/n - nui.Gap
	}
	width := func() float32 {
		w := panelsOf(app).width.Get()
		if w == 0 {
			w = sw()
		}
		return max(sideMin, min(most(), w))
	}
	docked := func(label string, body func()) func() {
		return func() {
			sideGrip(app, width, most)
			nui.Panel().Style(s.Width(width), s.NoShrink(true)).Label(label).Children(body)
		}
	}
	row.Children(func() {
		cv.panel(nui.Panel().Style(s.Grow(1), s.MinWidth(0)))
		ui.Show(askDocked, docked(nui.T("Side question"), cv.sidePanel))
		ui.Show(sideDocked, docked(nui.T("Changes"), cv.sideBody))
	})
	if plain {
		panelOver(cv.p, shownWhile(func() bool { return side() && !sideDocked.Get() }, func() { closeSide(app) }), nui.T("Changes"), 360, func(func()) { cv.sideBody() })
		cv.sideOver(func() bool { return asks() && !askDocked.Get() })
	}
}

// sideOver is the side question over the page while on says so.
func (cv *convo) sideOver(on func() bool) {
	b := cv.st.btw
	panelOver(cv.p, shownWhile(on, func() { cv.st.btwOpen.Set(false) }), nui.T("Side question"), 360, func(func()) { cv.sidePanel() },
		nui.Busy(func() bool { return strings.TrimSpace(b.draft.Get()) != "" || b.sending.Get() }))
}

// panel fills a panel with the conversation: its header, its timeline and
// its composer. Files dropped on it attach.
func (cv *convo) panel(panel ui.Element) {
	if cv.composes() {
		cv.st.comp.ats.Drop(cv.app, panel)
	}
	panel.Children(func() {
		cv.header()
		cv.conversation()
	})
}

// overlays are what shows over the page besides its panels.
func (cv *convo) overlays() {
	if cv.kind != kindSub {
		cv.tasksOver()
	}
	imageViewer(cv.p, cv.st.viewer, func() []client.Item { return cv.tl.Get().all })
}
