package session

import (
	"context"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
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

// btwState is the side panel's.
type btwState struct {
	open bool
	// sid is the side thread's session, once known: its changes refresh
	// the panel.
	sid     string
	draft   string
	sending bool
	// pending is the question just asked, shown at once (with Answering…)
	// until the side thread's own items have more questions than the
	// pendingAt it had then: a new thread's agent takes a while to start,
	// and its events follow. (By count, not text: the same question may
	// be asked twice.)
	pending   string
	pendingAt int
	err       string
	list      ui.ListState
	// items holds the side conversation's folds and Markdown (its item ids
	// are its own, not the conversation's).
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

// loadSide reads the session's side thread: by the side thread's own key
// once it is known (its answers refresh it), else by the session's.
func loadSide(p *nui.Page, id, sid string) nui.Data[*client.SideThread] {
	key := "side:" + id
	if sid != "" {
		key = "session:" + sid + ":side-of:" + id
	}
	return nui.Load(p.App, key, func(ctx context.Context, s client.Source) (*client.SideThread, error) {
		so, err := sideOps(s)
		if err != nil {
			return nil, nil // a source without side questions has no side thread
		}
		return so.Side(ctx, id)
	})
}

// reloadSide reads the side thread again, both ways.
func reloadSide(p *nui.Page, st *state) {
	p.App.Reload("side:" + st.id)
	if st.btw.sid != "" {
		p.App.Reload("session:" + st.btw.sid + ":side-of:" + st.id)
	}
}

// openSide opens the side panel.
func openSide(st *state) {
	st.btw.open, st.btw.err = true, ""
}

// askSide asks the side thread a question and opens the panel.
func askSide(p *nui.Page, st *state, q string) {
	openSide(st)
	q = strings.TrimSpace(q)
	if q == "" || st.btw.sending {
		return
	}
	id := st.id
	asked := 0
	if side := loadSide(p, id, st.btw.sid).Value; side != nil {
		asked = questions(side.Items)
	}
	st.btw.sending, st.btw.err, st.btw.pending, st.btw.pendingAt = true, "", q, asked
	st.btw.list.ScrollToEnd()
	p.App.Do(func(ctx context.Context, s client.Source) error {
		so, err := sideOps(s)
		if err != nil {
			return err
		}
		sid, err := so.AskSide(ctx, id, client.PromptInput{Text: q})
		p.App.Update(func() {
			st.btw.sending = false
			if err != nil {
				st.btw.pending = ""
				st.btw.err = nui.ErrText(err)
				if st.btw.draft == "" {
					st.btw.draft = q
				}
				return
			}
			st.btw.sid = sid
		})
		return err
	}, func() { reloadSide(p, st) })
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

// insertAnswer puts an answer into the composer as a quote, after what is
// typed there: the person edits it and sends it (nothing goes to the
// agent by itself).
func insertAnswer(p *nui.Page, st *state, text string) {
	q := quoted(text)
	if cur := strings.TrimRight(st.comp.text, " \n"); cur != "" {
		q = cur + "\n\n" + q
	}
	st.comp.text = q + "\n\n"
	st.comp.dismissed = st.comp.text
	p.App.Toast(nui.T("Inserted into the composer"))
}

// sideButton is the header's Side question button: a dot on it while the
// session has a side thread.
func sideButton(c *ui.Context, p *nui.Page, st *state, width float32) {
	k := nui.Tok(c)
	has := loadSide(p, st.id, st.btw.sid).Value != nil
	label := nui.T("Side question")
	b := ui.ButtonBase(c).Height(28).Padding(0, 10).Gap(6).Radius(nui.RBtn).Shrink(0).Background(k.BtnBG).Border(1, k.BtnBorder).
		TextColor(k.Text).Label(label).Tooltip(nui.T("Ask about the work without interrupting it · /btw · ⌘⇧B"))
	if st.btw.open {
		b.Background(k.AccentSoft)
	} else if b.Hovered() {
		b.Opacity(0.92)
	}
	b.Children(func() {
		nui.Icon(c, "bubble", 12)
		if width >= 900 && !p.Phone {
			ui.Text(c, label).FontSize(nui.FSSm).FontWeight(500).SingleLine()
		}
		if has && !st.btw.open {
			// The session has a side thread: closing the panel kept it.
			ui.Box(c).Size(6, 6).Radius(3).Background(k.Accent).Label(nui.T("Has a side thread"))
		}
	})
	if b.Clicked() {
		if st.btw.open {
			st.btw.open = false
		} else {
			openSide(st)
		}
	}
}

// sidePanel is the side thread: its head, its conversation and its input.
func sidePanel(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	b := &st.btw
	sd := loadSide(p, st.id, b.sid)
	side := sd.Value
	if side != nil && b.sid == "" {
		b.sid = side.SessionID
	}
	if b.items == nil {
		b.items = &state{id: "side:" + st.id, open: map[string]bool{}}
	}
	sub := b.items
	sub.md.Theme, sub.md.OnLink = st.md.Theme, st.md.OnLink
	sub.mdSoft.Theme, sub.mdSoft.OnLink = st.mdSoft.Theme, st.mdSoft.OnLink
	nui.SidewaysCode(&sub.md)
	nui.SidewaysCode(&sub.mdSoft)
	full := nui.Can(w, "full")

	ui.Row(c).Padding(12, 12, 8, 16).Gap(8).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline).Children(func() {
		nui.Icon(c, "bubble", 15).TextColor(k.AccentInk)
		ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, nui.T("Side question")).FontSize(nui.FS).FontWeight(600).TextColor(k.Text).SingleLine()
			ui.Text(c, nui.T("Kept out of the conversation")).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(1)
		})
		if side != nil && full {
			if nui.Btn(c, nui.T("Clear"), "", nui.BtnGhost, nui.BtnSm).Tooltip(nui.T("End the side thread")).Clicked() {
				clearSide(p, st)
			}
		}
		if nui.IconBtn(c, "xmark", nui.T("Close side question"), 12).Clicked() {
			b.open = false
		}
	})
	if side != nil && side.Truncated {
		nui.Faint(c, nui.T("The conversation is long, so this starts from its latest part")).Padding(6, 16, 0, 16)
	}

	var items []client.Item
	busy := b.sending
	if side != nil {
		items, busy = side.Items, busy || side.Busy
	}
	if b.pending != "" {
		if questions(items) > b.pendingAt {
			b.pending = ""
		} else {
			items = append(slices.Clip(items), client.Item{ID: "btw-pending", Kind: "user", Text: b.pending})
			busy = true
		}
	}
	sub.viewSrc = items
	last := -1
	for i := range items {
		if items[i].Kind == "agent" && items[i].Text != "" {
			last = i
		}
	}
	n := len(items)
	if busy {
		n++
	}
	b.list.FollowEnd = true
	ui.Box(c).Grow(1).MinHeight(0).Children(func() {
		list := ui.List(c, &b.list, n, func(i int) {
			if i >= len(items) {
				ui.Row(c).Gap(8).Children(func() {
					ui.Spinner(c).Size(13, 13)
					ui.Text(c, nui.T("Answering…")).FontSize(nui.FSSm).TextColor(k.Text2)
				})
				return
			}
			it := &items[i]
			ui.Column(c.Key(it.ID)).Gap(6).Children(func() {
				itemView(c, p, sub, w, it, false)
				if it.Kind == "agent" && it.Text != "" {
					answerActions(c, p, st, it, full, i == last && !busy)
				}
			})
		}).Fill().Padding(12, 16, 8, 16).Gap(12).Justify(ui.End).Selectable().Label(nui.T("Side conversation"))
		nui.Vertical(list, nil) // a gesture down over a wide table or code moves it
		list.Children(func() {
			if n == 0 {
				ui.Column(c).Padding(24, 16).Gap(6).Children(func() {
					nui.Faint(c, nui.T("Ask what it is doing, why, or where something is"))
				})
			}
		})
	})
	if b.err != "" {
		ui.Text(c, b.err).FontSize(nui.FSSm).TextColor(k.RedFG).Padding(4, 16)
	}
	if full {
		sideInput(c, p, st)
	}
}

// answerActions are an answer's: Copy, Insert into the conversation (as a
// quote in the composer) and, under the latest, Continue as its own
// conversation.
func answerActions(c *ui.Context, p *nui.Page, st *state, it *client.Item, full, latest bool) {
	text := it.Text
	ui.Row(c).Gap(4).Wrap().Children(func() {
		if nui.Btn(c, nui.T("Copy"), "copy", nui.BtnGhost, nui.BtnSm).Clicked() {
			copyText(c, p, text)
		}
		if nui.Btn(c, nui.T("Select text"), "doc", nui.BtnGhost, nui.BtnSm).
			Tooltip(nui.T("Open the reply to select part of it")).Clicked() {
			openSelect(st, text)
		}
		if !full {
			return
		}
		if nui.Btn(c, nui.T("Insert into the conversation"), "quote", nui.BtnGhost, nui.BtnSm).
			Tooltip(nui.T("Quote it in the composer")).Clicked() {
			insertAnswer(p, st, text)
		}
		if latest && nui.Btn(c, nui.T("Continue as its own conversation"), "branch", nui.BtnGhost, nui.BtnSm).
			Tooltip(nui.T("A new conversation from here, with this side thread")).Clicked() {
			continueSide(p, st)
		}
	})
}

// sideInput is the side panel's input: Enter asks (Shift+Enter breaks the
// line; on a phone the button asks).
func sideInput(c *ui.Context, p *nui.Page, st *state) {
	k := nui.Tok(c)
	b := &st.btw
	ui.Column(c).Padding(8, 12, 12, 12).Shrink(0).Children(func() {
		box := nui.Glass(c, ui.Column(c)).Radius(16).Padding(8, 8, 6, 12).Gap(4).FillWidth()
		box.Children(func() {
			in := ui.TextAreaBase(c.Key("btw:"+st.id), &b.draft).Lines(1, 5).FontSize(nui.FS).LineHeight(1.5).TextColor(k.Text).
				Placeholder(nui.T("Ask a side question")).PlaceholderColor(k.Placeholder).Label(nui.T("Ask a side question")).FillWidth()
			if b.open && !p.Phone {
				in.AutoFocus()
			}
			in.OnTextKey(func(tk ui.TextKey) bool {
				if tk.Key == ui.KeyEscape && tk.Mods == 0 {
					b.open = false
					return true
				}
				if tk.Key == ui.KeyEnter && tk.Mods == 0 && !p.Phone {
					if q := strings.TrimSpace(tk.Text()); q != "" && !b.sending {
						b.draft = ""
						tk.SetText("")
						askSide(p, st, q)
					}
					return true
				}
				return false
			})
			ui.Row(c).Children(func() {
				ui.Spacer(c)
				ask := roundBtn(c, "arrow.up", nui.T("Ask"), b.sending || strings.TrimSpace(b.draft) == "")
				ask.Tooltip(nui.T("Ask") + " (⏎)")
				if ask.Clicked() && !b.sending && strings.TrimSpace(b.draft) != "" {
					q := b.draft
					b.draft = ""
					askSide(p, st, q)
				}
			})
		})
	})
}

func clearSide(p *nui.Page, st *state) {
	id := st.id
	p.App.Do(func(ctx context.Context, s client.Source) error {
		so, err := sideOps(s)
		if err != nil {
			return err
		}
		return so.EndSide(ctx, id)
	}, func() {
		reloadSide(p, st)
		st.btw.sid, st.btw.items, st.btw.pending = "", nil, ""
	})
}

func continueSide(p *nui.Page, st *state) {
	id := st.id
	goTo(p, func(ctx context.Context, s client.Source) (string, error) {
		so, err := sideOps(s)
		if err != nil {
			return "", err
		}
		nid, err := so.ContinueSide(ctx, id)
		if err == nil {
			p.App.Update(func() {
				reloadSide(p, st)
				st.btw.open, st.btw.sid, st.btw.items = false, "", nil
			})
		}
		return nid, err
	})
}

// sideSheet is the side panel over the page: a drawer from the right in a
// narrow window, a sheet from the bottom on a phone.
func sideSheet(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	nui.GuardDialog(c, &st.btw.open, []nui.DialogOpt{nui.Busy(strings.TrimSpace(st.btw.draft) != "" || st.btw.sending)}, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.ScrimSoft)
		if p.Phone {
			nui.PhoneSheet(c, backdrop, panel) // its input above the home indicator and the keyboard
			_, h := c.Size()
			panel.Height(h * .8)
		} else {
			backdrop.AlignItems(ui.End).Padding(nui.BarH+nui.InsetPx, nui.InsetPx, nui.InsetPx, nui.InsetPx)
			panel.Width(360).FillHeight().Radius(nui.RPanel)
		}
		panel.Clip().Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow).Label(nui.T("Side question"))
		panel.Children(func() { sidePanel(c, p, st, d, w) })
	})
}
