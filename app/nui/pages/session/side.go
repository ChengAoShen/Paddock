package session

import (
	"context"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// Side questions ("btw"): a question about the work in progress that does
// not go into the conversation. "/btw question" in the composer, the
// header's Side question button or ⌘⇧B open the side panel: a column
// beside the conversation (a drawer when the window is narrow, a sheet on
// a phone) with the side thread's own small conversation and input. The
// conversation and its composer stay as they are and go on meanwhile. An
// answer can be copied, quoted into the composer (to be edited and sent
// by the person), or the side thread continued as a conversation of its
// own. Closing the panel keeps the side thread (the button shows a dot);
// Clear ends it.

// btwCmd is Paddock's own slash command for a side question.
const btwCmd = "btw"

// btwState is the side question's. Its panel's switch is state.btwOpen.
type btwState struct {
	// sid is the side thread's session, once known: its changes refresh the
	// panel.
	sid     *ui.Signal[string]
	draft   *ui.Signal[string]
	sending *ui.Signal[bool]
	pending *ui.Signal[asked]
	err     *ui.Signal[string]
	// items holds the side conversation's folds and Markdown (its item ids
	// are its own, not the conversation's); nil until it shows.
	items *state
}

// sideOps is the source's side questions.
func sideOps(s client.Source) (client.SessionAPI, error) {
	if so, ok := s.(client.SessionAPI); ok {
		return so, nil
	}
	return nil, client.ErrUnsupported
}

// btwQuestion is the question of a draft that is "/btw …"; ok is false
// for any other draft.
func btwQuestion(text string) (string, bool) {
	t := strings.TrimSpace(text)
	rest, ok := strings.CutPrefix(t, "/"+btwCmd)
	if !ok || rest != "" && !strings.ContainsAny(rest[:1], " \n\t") {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// withBtw puts Paddock's /btw first among the agent's commands; an agent
// command of the same name gives way to it.
func withBtw(cmds []client.Command) []client.Command {
	out := []client.Command{{Name: btwCmd, Description: nui.T("Ask a side question without interrupting")}}
	for _, c := range cmds {
		if c.Name != btwCmd {
			out = append(out, c)
		}
	}
	return out
}

// questions counts the side conversation's questions (its user items).
func questions(items []client.Item) int {
	n := 0
	for i := range items {
		if items[i].Kind == "user" {
			n++
		}
	}
	return n
}

// quoted is text as a Markdown quote, to edit and send.
func quoted(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight("> "+l, " ")
	}
	return strings.Join(lines, "\n")
}

// asked is the question just asked, shown at once (with Answering…) until
// the side thread's own items have more questions than the before it had
// then: a new thread's agent takes a while to start, and its events follow.
// (By count, not text: the same question may be asked twice.)
type asked struct {
	text   string
	before int
}

func newBtw() *btwState {
	return &btwState{sid: ui.NewSignal(""), draft: ui.NewSignal(""), sending: ui.NewSignal(false), pending: ui.NewSignal(asked{}), err: ui.NewSignal("")}
}

// loadSide reads the session's side thread: by the side thread's own key
// once it is known (its answers refresh it), else by the session's.
func (cv *convo) loadSide() *nui.Loaded[*client.SideThread] {
	b := cv.st.btw
	l := nui.LoadLatest(cv.p, func() (string, nui.Fetch[*client.SideThread]) {
		key := "side:" + cv.id
		if sid := b.sid.Get(); sid != "" {
			key = "session:" + sid + ":side-of:" + cv.id
		}
		return key, func(ctx context.Context, src client.Source) (*client.SideThread, error) {
			so, err := sideOps(src)
			if err != nil {
				return nil, nil // a source without side questions has no side thread
			}
			return so.Side(ctx, cv.id)
		}
	})
	ui.Watch(func() string {
		if side := l.Value(); side != nil {
			return side.SessionID
		}
		return ""
	}, func(sid, _ string) {
		if sid != "" {
			b.sid.Set(sid)
		}
	})
	return l
}

// reloadSide reads the side thread again, both ways.
func (cv *convo) reloadSide() {
	cv.app.Reload("side:" + cv.id)
	if sid := cv.st.btw.sid.Peek(); sid != "" {
		cv.app.Reload("session:" + sid + ":side-of:" + cv.id)
	}
}

// askSide asks the side thread a question and opens the panel.
func (cv *convo) askSide(q string) {
	b := cv.st.btw
	openSide(cv.st)
	q = strings.TrimSpace(q)
	if q == "" || b.sending.Peek() {
		return
	}
	before := 0
	if side := cv.side.Value(); side != nil {
		before = questions(side.Items)
	}
	b.sending.Set(true)
	b.pending.Set(asked{q, before})
	var sid string
	cv.app.DoErr(func(ctx context.Context, src client.Source) error {
		so, err := sideOps(src)
		if err != nil {
			return err
		}
		sid, err = so.AskSide(ctx, cv.id, client.PromptInput{Text: q})
		return err
	}, func(err error) {
		b.sending.Set(false)
		if err != nil {
			b.pending.Set(asked{})
			b.err.Set(nui.ErrText(err))
			if b.draft.Peek() == "" {
				b.draft.Set(q)
			}
			return
		}
		b.sid.Set(sid)
		cv.reloadSide()
	})
}

// insertAnswer puts an answer into the composer as a quote, after what is
// typed there: the person edits it and sends it (nothing goes to the agent
// by itself).
func (cv *convo) insertAnswer(text string) {
	cp, q := cv.st.comp, quoted(text)
	if cur := strings.TrimRight(cp.text.Peek(), " \n"); cur != "" {
		q = cur + "\n\n" + q
	}
	cp.text.Set(q + "\n\n")
	cp.dismissed.Set(q + "\n\n")
	cv.app.Toast(nui.T("Inserted into the composer"))
}

// sideButton is the header's Side question button: a dot on it while the
// session has a side thread.
func (cv *convo) sideButton(words *ui.Memo[bool]) {
	k, open := nui.Tok(), cv.st.btwOpen
	label := nui.T("Side question")
	nui.Btn(func() string {
		if words.Get() {
			return label
		}
		return ""
	}, "bubble", nui.BtnDefault, nui.BtnSm).Label(label).Tooltip(nui.KeysText(nui.T("Ask about the work without interrupting it · /btw · ⌘⇧B"))).
		Style(s.NoShrink(true), s.When(open, s.Background(k.AccentSoft), s.Hover(s.Background(k.AccentSoft)))).OnClick(func() { toggleSide(cv.st) }).Children(func() {
		// The session has a side thread: closing the panel kept it.
		ui.Show(func() bool { return cv.side.Value() != nil && !open.Get() }, func() {
			kit.Fill(ui.Box().Style(s.Width(6), s.Height(6), s.NoShrink(true)), k.Accent, 3).Label(nui.T("Has a side thread"))
		})
	})
}

// sideView is the side conversation as a conversation of its own, for its
// items to show as the conversation's do.
func (cv *convo) sideView() *convo {
	b := cv.st.btw
	if b.items == nil {
		b.items = newState("side:"+cv.id, cv.p.Phone)
	}
	b.items.links = cv.st.links
	v := *cv
	v.st, v.kind, v.full = b.items, kindSide, false
	v.bits = ui.NewMemoFunc(func() wsBits { return wsBits{} }, func(a, b wsBits) bool { return true })
	d := ui.NewMemoFunc(func() *client.SessionDetail {
		out := &client.SessionDetail{Agent: cv.ag.Get(), Busy: b.sending.Get()}
		if side := cv.side.Value(); side != nil {
			out.Items, out.Busy = side.Items, out.Busy || side.Busy
		}
		if q := b.pending.Get(); q.text != "" && questions(out.Items) <= q.before {
			out.Items = append(slices.Clip(out.Items), client.Item{ID: "btw-pending", Kind: "user", Text: q.text})
			out.Busy = true
		}
		return out
	}, nil)
	v.d = d.Get
	v.tl = ui.NewMemoFunc(func() *timeline { return newTimeline(timelineIn{d: v.d(), kind: kindSide}) }, nil)
	return &v
}

// sidePanel is the side thread: its head, its conversation and its input.
func (cv *convo) sidePanel() {
	k, b := nui.Tok(), cv.st.btw
	v := cv.sideView()
	has := func() bool { return cv.side.Value() != nil }
	panelHead("bubble", nui.T("Side question"), nui.T("Kept out of the conversation"), nui.T("Close side question"), func() { cv.st.btwOpen.Set(false) }, func() {
		if cv.full {
			ui.Show(has, func() {
				nui.Btn(nui.T("Clear"), "", nui.BtnGhost, nui.BtnSm).Tooltip(nui.T("End the side thread")).OnClick(cv.clearSide)
			})
		}
	})
	ui.Show(func() bool { side := cv.side.Value(); return side != nil && side.Truncated }, func() {
		nui.Faint(nui.T("The conversation is long, so this starts from its latest part")).Style(s.Padding(6, 16, 0, 16))
	})
	last := ui.NewMemo(func() string { // the latest answer
		d := v.d()
		if d.Busy {
			return ""
		}
		for i := len(d.Items) - 1; i >= 0; i-- {
			if d.Items[i].Kind == "agent" && d.Items[i].Text != "" {
				return d.Items[i].ID
			}
		}
		return ""
	})
	box := ui.Box().Style(s.Grow(1), s.MinHeight(0))
	box.Children(func() {
		rows := ui.NewMemoFunc(func() []row { return v.tl.Get().rows }, slices.Equal[[]row])
		v.list = ui.List(rows, func(r row) string { return r.key }, func(r row, _ ui.ListRow) {
			if r.kind == rowThinking {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Spinner().Style(s.Width(13), s.Height(13))
					ui.Text(nui.T("Answering…")).Style(s.FontSize(nui.FSSm), s.TextColor(k.Text2))
				})
				return
			}
			it := v.item(r.id)
			ui.Column().Style(s.Gap(6)).Children(func() {
				v.itemView(it)
				ui.Show(func() bool { x := it.Get(); return x.Kind == "agent" && x.Text != "" }, func() {
					cv.answerActions(func() string { return it.Get().Text }, func() bool { return last.Get() == r.id })
				})
			})
		}).FollowEnd().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12, 16, 8, 16), s.Gap(12), s.Justify(func() s.Alignment {
			if len(rows.Get()) == 0 {
				return s.Start // what to ask, at the top
			}
			return s.End
		})).Label(nui.T("Side conversation"))
		v.list.Selectable().CopyData(markdown.CopyData)
		nui.VerticalIn(box, v.list.Element, nil) // a gesture down over a wide table or code moves it
		v.list.Children(func() {
			nui.Faint(nui.T("Ask what it is doing, why, or where something is")).Style(s.Padding(24, 16))
		})
	})
	nui.ShownLine(b.err.Get, nil, s.FontSize(nui.FSSm), s.TextColor(k.RedFG), s.Padding(4, 16))
	if cv.full {
		cv.sideInput(v)
	}
	imageViewer(cv.p, v.st.viewer, func() []client.Item { return v.tl.Get().all })
}

// answerActions are an answer's: Copy, Insert into the conversation (as a
// quote in the composer) and, under the latest, Continue as its own
// conversation.
func (cv *convo) answerActions(text func() string, latest func() bool) {
	btn := func(label, icon, tip string, do func()) {
		nui.Btn(label, icon, nui.BtnGhost, nui.BtnSm).Tooltip(tip).OnClick(do)
	}
	ui.Row().Style(s.Gap(4), s.Wrap(true)).Children(func() {
		btn(nui.T("Copy"), "copy", "", func() { copyText(cv.p, text()) })
		btn(nui.T("Select text"), "doc", nui.T("Open the reply to select part of it"), func() { openSelect(cv.p, text()) })
		if !cv.full {
			return
		}
		btn(nui.T("Insert into the conversation"), "quote", nui.T("Quote it in the composer"), func() { cv.insertAnswer(text()) })
		ui.Show(latest, func() {
			btn(nui.T("Continue as its own conversation"), "branch", nui.T("A new conversation from here, with this side thread"), cv.continueSide)
		})
	})
}

// sideInput is the side panel's input: Enter asks (Shift+Enter breaks the
// line; on a phone the button asks).
func (cv *convo) sideInput(v *convo) {
	k, b, phone := nui.Tok(), cv.st.btw, cv.p.Phone
	off := func() bool { return b.sending.Get() || strings.TrimSpace(b.draft.Get()) == "" }
	ask := func() {
		if off() {
			return
		}
		q := b.draft.Peek()
		b.draft.Set("")
		cv.askSide(q)
		v.list.ScrollToEnd()
	}
	ui.Column().Style(s.Padding(8, 12, 12, 12), s.NoShrink(true)).Children(func() {
		nui.Glass(ui.Column()).Style(s.Radius(16), s.Padding(8, 8, 6, 12), s.Gap(4), s.Width(s.Fill)).Children(func() {
			in := ui.TextAreaBase(b.draft).Lines(1, 5).Placeholder(nui.T("Ask a side question")).OnTextKey(func(tk ui.TextKey) bool {
				switch {
				case tk.Key == ui.KeyEscape && tk.Mods == 0:
					cv.st.btwOpen.Set(false)
				case tk.Key == ui.KeyEnter && tk.Mods == 0 && !phone:
					ask()
				default:
					return false
				}
				return true
			})
			field := in.Style(s.MinHeight(0), s.FontSize(nui.FS), s.LineHeight(1.5), s.TextColor(k.Text), s.PlaceholderColor(k.Placeholder), s.CaretColor(k.Accent), s.Width(s.Fill)).Label(nui.T("Ask a side question"))
			if !phone {
				field.AutoFocus()
			}
			ui.Row().Style(s.Justify(s.End)).Children(func() {
				nui.RoundBtn("arrow.up", nui.T("Ask"), off).Tooltip(nui.T("Ask") + " (⏎)").OnClick(ask)
			})
		})
	})
}

// endSide forgets the side thread here.
func (b *btwState) end() {
	b.sid.Set("")
	b.pending.Set(asked{})
	b.items = nil
}

func (cv *convo) clearSide() {
	cv.app.Do(func(ctx context.Context, src client.Source) error {
		so, err := sideOps(src)
		if err != nil {
			return err
		}
		return so.EndSide(ctx, cv.id)
	}, func() {
		cv.reloadSide()
		cv.st.btw.end()
	})
}

func (cv *convo) continueSide() {
	goTo(cv.p, func(ctx context.Context, src client.Source) (string, error) {
		so, err := sideOps(src)
		if err != nil {
			return "", err
		}
		id, err := so.ContinueSide(ctx, cv.id)
		if err == nil {
			cv.app.Update(func() {
				cv.reloadSide()
				cv.st.btwOpen.Set(false)
				cv.st.btw.end()
			})
		}
		return id, err
	})
}
