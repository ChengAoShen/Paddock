package session

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/board/approvals"
)

// rowKind is what a row of the conversation's list shows.
type rowKind int

const (
	rowOlder   rowKind = iota // "Load earlier messages"
	rowItem                   // an item, what split off after it, the branches there
	rowRest                   // splits anchored to none of the items shown
	rowWorking                // "Working…"
	rowQueued                 // a message waiting for its turn
	rowMore                   // "+N more queued"
)

type row struct {
	kind rowKind
	it   *client.Item
	q    *client.QueuedPrompt
	n    int
	key  string
}

// conversation is the timeline and the composer (session.tsx
// Conversation). The timeline is a virtualized list keyed by item, which
// follows its end as replies stream in until the person scrolls up, and
// keeps its place as older items load above.
func conversation(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
	if st.mdTok != k {
		st.mdTok = k
		st.md.Theme = &markdown.Theme{FontSize: nui.FS, CodeFont: nui.Mono, LineHeight: 1.6, Text: k.Text, Muted: k.Text3,
			Link: k.AccentInk, Code: k.Text, CodeBackground: k.Well, BlockSpacing: 0.6}
		svc := c.Services()
		st.md.OnLink = func(url string) { openLink(p, svc, url) }
	}
	full := nui.Can(w, "full")
	ss := splitState(p, d.Agent.ID)

	hasOlder := len(d.Items) > 0 && d.Items[0].ID == client.OlderItemID
	_, history := p.App.Backend().Source().(client.HistoryOps)
	shown := d.Items
	if hasOlder && history {
		shown = shown[1:]
	}
	items := shown
	if len(st.earlier) > 0 {
		items = append(append(make([]client.Item, 0, len(st.earlier)+len(shown)), st.earlier...), shown...)
	}
	var rows []row
	if hasOlder && history && !st.noMore {
		rows = append(rows, row{kind: rowOlder, key: "\x00older"})
	}
	ids := make(map[string]bool, len(items))
	last := -1
	for i := range items {
		ids[items[i].ID] = true
		if items[i].Kind == "agent" {
			last = i
		}
	}
	for i := range items {
		rows = append(rows, row{kind: rowItem, it: &items[i], key: items[i].ID})
	}
	if ss != nil && len(items) > 0 && hasRest(ss, ids) {
		rows = append(rows, row{kind: rowRest, key: "\x00rest"})
	}
	if d.Busy {
		rows = append(rows, row{kind: rowWorking, key: "\x00working"})
	}
	rows = append(rows, queueRows(d.Queue)...)
	// The last reply streams in (pace and fade) only once it grows while
	// shown: opening a busy session shows what came so far at once.
	streaming := ""
	if d.Busy && last >= 0 && last == len(items)-1 {
		it := items[last]
		if n, ok := st.seen[it.ID]; !ok {
			st.seen = map[string]int{it.ID: len(it.Text)}
		} else if len(it.Text) > n {
			streaming = it.ID
		}
	}

	st.list.Key = func(i int) any {
		if i < len(rows) {
			return rows[i].key
		}
		return i
	}
	st.list.FollowEnd = true
	st.list.FollowAnimation = &ui.Smooth
	if hasOlder && history && !st.noMore && !st.loadingOlder {
		if first, lastV := st.list.Visible(); first == 0 && lastV > 0 {
			loadOlder(p, st, items)
		}
	}

	pad := float32(24)
	if p.Phone {
		pad = 12
	}
	ui.Box(c).Grow(1).MinHeight(0).Children(func() {
		list := ui.List(c, &st.list, len(rows), func(i int) {
			r := rows[i]
			switch r.kind {
			case rowOlder:
				ui.Row(c).Justify(ui.Center).Children(func() {
					b := nui.Btn(c, nui.T("Load earlier messages"), "restore", nui.BtnGhost, nui.BtnSm).Disabled(st.loadingOlder)
					if b.Clicked() {
						loadOlder(p, st, items)
					}
				})
			case rowItem:
				itemRow(c, p, st, d, w, ss, r.it, r.it.ID == streaming, full)
			case rowRest:
				column(c, func() { splitInline(c, p, st, ss, "", ids) })
			case rowQueued:
				column(c, func() { queuedBubble(c, p, st, d, r.q, full) })
			case rowMore:
				column(c, func() { moreQueued(c, r.n) })
			case rowWorking:
				column(c, func() {
					ui.Row(c).Gap(8).Children(func() {
						ui.Spinner(c).Size(13, 13)
						ui.Text(c, nui.T("Working…")).FontSize(nui.FSSm).TextColor(k.Text2)
					})
				})
			}
		}).Fill().Padding(pad, pad, 8, pad).Gap(16).Justify(ui.End).Selectable().Label(nui.T("Conversation"))
		list.Children(func() {
			if len(rows) == 0 {
				nui.Empty(c, nui.T("No messages yet"), func() { ui.Text(c, nui.T("Send the first prompt below.")) })
			}
		})
		// A selection in the conversation can be split out.
		st.selText, st.selItems = "", nil
		if sel := list.SelectedTexts(); len(sel) > 0 {
			var parts []string
			for _, s := range sel {
				rs := []rune(s.Text)
				if s.Start >= 0 && s.End <= len(rs) && s.Start < s.End {
					parts = append(parts, string(rs[s.Start:s.End]))
				}
			}
			st.selText = strings.TrimSpace(strings.Join(parts, "\n"))
			st.selItems = itemsOf(items, parts)
			if st.selText != "" && !list.Selecting() && full {
				fl := nui.Glass(c, ui.ButtonBase(c)).Absolute().Top(10).Height(32).Padding(0, 12).Gap(6).Radius(16).
					AlignSelf(ui.Center).Label(nui.T("Split out")).TextColor(k.Text)
				fl.Children(func() {
					nui.Icon(c, "split", 14)
					ui.Text(c, nui.T("Split out")).FontSize(nui.FSSm).FontWeight(500)
					if n := len(st.selItems); n > 0 {
						nui.Faint(c, nui.T("{0} msgs", n))
					}
				})
				if fl.Clicked() {
					openSplit(st, selectionOf(st, d), "")
				}
			}
		}
		if !st.list.AtEnd() && len(rows) > 4 {
			b := nui.Glass(c, ui.ButtonBase(c)).Absolute().Bottom(12).Right(24).Size(32, 32).Radius(16).Center().
				TextColor(k.Text2).Label(nui.T("Jump to latest")).Tooltip(nui.T("Jump to latest"))
			b.Children(func() { nui.Icon(c, "chevron.down", 16) })
			if b.Clicked() {
				st.list.ScrollToEnd()
			}
		}
	})
	composerView(c, p, st, d, w)
}

// column is the conversation's column, 760 at most, centered (.col760).
func column(c *ui.Context, body func()) {
	ui.Column(c).AlignItems(ui.Center).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(760).Gap(16).Children(body)
	})
}

// itemsOf are the items whose text holds one of the selected parts.
func itemsOf(items []client.Item, parts []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		for _, it := range items {
			if !seen[it.ID] && it.Text != "" && strings.Contains(it.Text, part) {
				seen[it.ID] = true
				out = append(out, it.ID)
				break
			}
		}
	}
	return out
}

// selectionOf is what the split panel starts from: the selection, else the
// whole conversation.
func selectionOf(st *state, d *client.SessionDetail) client.SplitSelection {
	if st.selText == "" {
		return client.SplitSelection{}
	}
	t := st.selText
	if r := []rune(t); len(r) > 4000 {
		t = string(r[:4000])
	}
	return client.SplitSelection{Text: t, Items: st.selItems}
}

// loadOlder reads the items before the first one shown from the Hub, a
// page at a time.
func loadOlder(p *nui.Page, st *state, items []client.Item) {
	if st.loadingOlder || len(items) == 0 {
		return
	}
	h, ok := p.App.Backend().Source().(client.HistoryOps)
	if !ok {
		st.noMore = true
		return
	}
	st.loadingOlder = true
	id, before := st.id, items[0].ID
	run := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30e9)
		got, err := h.Older(ctx, id, before, 100)
		cancel()
		p.App.Update(func() {
			st.loadingOlder = false
			if err != nil || len(got) == 0 {
				st.noMore = true
				return
			}
			st.earlier = append(got, st.earlier...)
		})
	}
	if nui.SyncReads {
		run()
		return
	}
	go run()
}

// splittable: messages and steps of work can be split from; the "older"
// notice and checkpoints can't.
func splittable(it *client.Item) bool {
	return it.ID != client.OlderItemID && it.Kind != "checkpoint"
}

// itemRow is an item, then what split off after it and the branches that
// fork there. A right-click (a long press on a phone) splits from it.
func itemRow(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace, ss *client.SplitState, it *client.Item, streaming, full bool) {
	ui.Column(c).AlignItems(ui.Center).Children(func() {
		col := ui.Column(c).FillWidth().MaxWidth(760).Gap(16)
		if full && splittable(it) {
			id, at := it.ID, it.Time
			col.PopoverMenu(func(m *ui.Menu) {
				if m.Item(nui.T("Split out")).Chosen() {
					openSplit(st, client.SplitSelection{Items: []string{id}}, "")
				}
				if m.Item(nui.T("Split from here…")).Chosen() {
					openSplit(st, client.SplitSelection{From: id}, id)
				}
				if !at.IsZero() {
					if m.Item(nui.T("Fork from here")).Tooltip(nui.T("A copy of the conversation as it was at this message, in its own worktree")).Chosen() {
						goTo(p, func(ctx context.Context, s client.Source) (string, error) {
							t, err := teamOps(s)
							if err != nil {
								return "", err
							}
							return t.Fork(ctx, d.Agent.ID, client.ForkInput{At: at})
						})
					}
				}
				if it.Kind == "user" {
					if m.Item(nui.T("Rewind to here")).Tooltip(nui.T("Undo this message and everything after it")).Chosen() {
						ask(st, nui.T("Rewind the conversation to this message? Files go back to before it; the later part is kept as a branch."), nui.T("Rewind to here"), func() {
							p.App.Do(func(ctx context.Context, s client.Source) error {
								t, err := teamOps(s)
								if err != nil {
									return err
								}
								return t.RewindTo(ctx, d.Agent.ID, id, at)
							}, func() { p.App.Reload("session:" + d.Agent.ID) })
						})
					}
				}
				m.Separator()
				m.EditItems()
			})
			if p.Phone && col.LongPressed() {
				openSplit(st, client.SplitSelection{Items: []string{id}}, "")
			}
		}
		col.Children(func() {
			itemView(c, p, st, w, it, streaming)
			if ss != nil {
				splitInline(c, p, st, ss, it.ID, nil)
			}
			if w != nil {
				branchSwitch(c, p, d, w, it.ID)
			}
		})
	})
}

var sysRe = regexp.MustCompile(`^\[Paddock (\w+)\]\s*`)

// sysLabel says what Paddock itself told the agent.
var sysLabel = map[string]string{
	"merge": "Paddock asked the agent to merge the lines' branches", "rejoin": "Lines joined back: their digest",
	"split": "Paddock: a split line's context", "fork": "Paddock: this branch's context", "handoff": "Paddock: the work handed over",
	"rewind": "Paddock: the conversation was rewound",
}

var sysIcon = map[string]string{"merge": "rejoin", "rejoin": "rejoin", "split": "split", "fork": "fork"}

var toolIcon = map[string]string{"edit": "code", "execute": "terminal", "read": "doc", "fetch": "globe", "search": "search",
	"think": "brain", "delete": "trash", "move": "arrow.right"}

// kindIcon is a deliverable's icon by its kind.
var kindIcon = map[string]string{"image": "image", "pdf": "doc", "markdown": "doc", "code": "code", "diff": "code", "html": "globe"}

func iconOr(m map[string]string, key, def string) string {
	if v, ok := m[key]; ok {
		return v
	}
	return def
}

// itemView is one item of the conversation, by its kind (session.tsx
// ItemView).
func itemView(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it *client.Item, streaming bool) {
	k := nui.Tok(c)
	switch it.Kind {
	case "user":
		if m := sysRe.FindStringSubmatch(it.Text); m != nil && len(it.Images) == 0 {
			label := "Paddock told the agent"
			if l, ok := sysLabel[m[1]]; ok {
				label = l
			}
			fold(c, st, it.ID, true, func() {
				nui.Icon(c, iconOr(sysIcon, m[1], "suggest"), 13).TextColor(k.Text2)
				ui.Text(c, nui.T(label)).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(1)
			}, func() {
				ui.Text(c, it.Text[len(m[0]):]).FontSize(nui.FSSm).TextColor(k.Text2)
			})
			return
		}
		userBubble(c, p, it)
	case "agent":
		if streaming {
			markdown.Stream(c, it.Text, &st.md)
		} else {
			markdown.View(c, it.Text, &st.md)
		}
	case "thought":
		head := nui.T("Thinking")
		if it.Duration > 0 {
			head += " · " + nui.DurationText(it.Duration)
		}
		fold(c, st, it.ID, true, func() {
			nui.Icon(c, "brain", 13).TextColor(k.Text2)
			ui.Text(c, head).FontSize(nui.FSSm).TextColor(k.Text2)
		}, func() {
			ui.Text(c, it.Text).FontSize(nui.FSSm).TextColor(k.Text2)
		})
	case "tool":
		if it.Tool != nil {
			toolCard(c, st, it)
		}
	case "subagent":
		if it.Sub != nil {
			subAgent(c, p, st, it)
		}
	case "deliverable":
		deliverable(c, p, w, it)
	case "permission":
		if w != nil {
			for _, ap := range w.Approvals {
				if ap.ID == it.Approval {
					approvals.Item(c, p, w, ap)
					return
				}
			}
		}
		nui.Card(c).Padding(10, 12).BorderColor(k.Orange.Alpha(.55)).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				nui.Icon(c, "checkmark.shield", 14).TextColor(k.Text2)
				ui.Text(c, it.Text).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Grow(1).Shrink(1)
				ui.Text(c, nui.T("Answered")).FontSize(nui.FSSm).TextColor(k.Text3)
			})
		})
	case "checkpoint":
		notice(c, k.AccentInk, k.AccentSoft, "restore", it.Text+" · "+nui.Clock(it.Time))
	case "error":
		ui.Text(c, it.Text).FontSize(nui.FSSm).TextColor(k.RedFG).Padding(8, 12).Radius(nui.RTile).Background(k.RedBG).
			Border(1, k.Red.Alpha(.4))
	default:
		notice(c, k.OrangeFG, k.OrangeBG, "", it.Text)
	}
}

// notice is a short line in a pill, centered (.notice-item).
func notice(c *ui.Context, fg, bg ui.Color, icon, text string) {
	ui.Row(c).Justify(ui.Center).Children(func() {
		ui.Row(c).Gap(4).Padding(4, 10).Radius(999).Background(bg).Shrink(1).MinWidth(0).Children(func() {
			if icon != "" {
				nui.Icon(c, icon, 12).TextColor(fg)
			}
			ui.Text(c, text).FontSize(nui.FSXs).TextColor(fg).Shrink(1)
		})
	})
}

// toggle opens or closes a fold, keeping the list where it is (rather
// than following the end as the row grows).
func toggle(st *state, id string) {
	st.open[id] = !st.open[id]
	st.list.HoldPlace()
}

// fold is a folded item (.fold): its head with a chevron that turns as it
// opens, its body under it; dashed is a thought's (and Paddock's notes').
func fold(c *ui.Context, st *state, id string, dashed bool, head, body func()) {
	k := nui.Tok(c)
	open := st.open[id]
	box := ui.Column(c).Radius(nui.RTile).Border(1, k.FrostBorder)
	if dashed {
		box.BorderColor(k.Dash).BorderStyle(ui.BorderDashed)
	} else {
		box.Background(k.FrostBG)
	}
	box.Children(func() {
		h := ui.ButtonBase(c).Padding(10, 12).Gap(8).Justify(ui.Start).Expanded(open)
		if h.Clicked() {
			toggle(st, id)
		}
		h.Children(func() {
			ui.Box(c).TextColor(k.Text3).Rotate(h.Animate("chev", b2f(open)*90, 150e6)).Children(func() { nui.Icon(c, "chevron.right", 11) })
			head()
		})
		if open {
			ui.Column(c).Padding(0, 12, 10, 12).Children(body)
		}
	})
}

func b2f(b bool) float32 {
	if b {
		return 1
	}
	return 0
}

// userBubble is the person's message (.bubble.user): text in the accent,
// its images and the files it attached.
func userBubble(c *ui.Context, p *nui.Page, it *client.Item) {
	k := nui.Tok(c)
	ui.Row(c).Justify(ui.End).Children(func() {
		ui.Column(c).MaxWidthPercent(70).Padding(10, 14).Gap(8).Radius(16, 16, 4, 16).Background(k.Accent).
			SelectionColor(ui.RGBA(255, 255, 255, .35)).Children(func() {
			if it.Text != "" {
				ui.Text(c, it.Text).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.AccentFG)
			}
			for i, im := range it.Images {
				ref := imageRef(im)
				ui.Box(c.Key(i)).MaxWidth(220).Radius(10).Clip().Border(1, ui.RGBA(255, 255, 255, .5)).Children(func() {
					picView(c, p, ref, 220, 140)
				})
			}
			if len(it.Files) > 0 {
				ui.Row(c).Gap(6).Wrap().Children(func() {
					for i, f := range it.Files {
						ui.Row(c.Key(i)).Height(28).MaxWidth(260).Padding(0, 9).Gap(6).Radius(8).
							Background(ui.RGBA(255, 255, 255, .16)).Border(1, ui.RGBA(255, 255, 255, .22)).Children(func() {
							nui.Icon(c, "doc", 13).TextColor(k.AccentFG)
							ui.Text(c, f).FontSize(nui.FSSm).TextColor(k.AccentFG).SingleLine().Shrink(1)
						})
					}
				})
			}
		})
	})
}

// toolState is a tool call's state as a dot's: done, error, waiting,
// running.
func toolState(status string) string {
	switch status {
	case "completed":
		return "done"
	case "failed":
		return "error"
	case "pending":
		return "waiting"
	}
	return "running"
}

func tdot(c *ui.Context, state string) ui.Element {
	k := nui.Tok(c)
	col := k.Accent
	label := "Running"
	switch state {
	case "done":
		col, label = k.Green, "Done"
	case "error":
		col, label = k.Red, "Error"
	case "waiting":
		col, label = k.Orange, "Waiting"
	}
	return nui.Dot(c, col, 7).Tooltip(nui.T(label))
}

// card is a tool card's material (.toolcard).
func card(c *ui.Context) ui.Element {
	k := nui.Tok(c)
	return ui.Column(c).Radius(nui.RTile).Background(k.FrostBG).Border(1, k.FrostBorder)
}

// toolCard is a tool call (.toolcard): its title and target, its time and
// state; it opens to its input, diff and output.
func toolCard(c *ui.Context, st *state, it *client.Item) {
	k := nui.Tok(c)
	tc := it.Tool
	open := st.open[it.ID]
	card(c).Children(func() {
		h := ui.ButtonBase(c).Height(36).Padding(0, 12).Gap(8).Justify(ui.Start).MinWidth(0).Expanded(open).Label(tc.Title)
		if h.Clicked() {
			toggle(st, it.ID)
		}
		h.Children(func() {
			nui.Icon(c, iconOr(toolIcon, tc.Kind, "wrench"), 15).TextColor(k.Text3)
			ui.Text(c, tc.Title).FontSize(nui.FSSm).FontWeight(500).TextColor(k.Text).SingleLine().Shrink(1)
			if len(tc.Locations) > 0 {
				ui.Text(c, tc.Locations[0]).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().TruncateMiddle().
					Shrink(2).MaxWidth(260).Tooltip(tc.Locations[0])
			}
			ui.Spacer(c)
			if it.Duration > 0 {
				ui.Text(c, nui.DurationText(it.Duration)).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
			}
			tdot(c, toolState(tc.Status))
			ui.Box(c).TextColor(k.Text3).Rotate(h.Animate("chev", b2f(open)*180, 150e6)).Children(func() { nui.Icon(c, "chevron.down", 14) })
		})
		if open {
			ui.Column(c).Padding(0, 12, 12, 12).Gap(8).Children(func() {
				if tc.Input != "" {
					pre(c, tc.Input, k.Text)
				}
				if tc.Diff != "" {
					approvals.Diff(c, tc.Diff, 40)
				}
				if tc.Output != "" {
					pre(c, tc.Output, k.Text2)
				}
			})
		}
	})
}

// pre is a tool's input or output (.toolcard .body pre): monospaced in a
// well, 320 high at most.
func pre(c *ui.Context, s string, col ui.Color) {
	k := nui.Tok(c)
	nui.Scroll(c).MaxHeight(320).Radius(nui.RBtn).Background(k.Well).Children(func() {
		ui.Text(c, strings.TrimRight(s, "\n")).Font(nui.Mono).FontSize(11.5).LineHeight(1.5).TextColor(col).Padding(8, 10).PreserveSpaces()
	})
}

// subAgent is a sub-agent: one inside this session (Claude Code's Task
// tool) folds its steps under it; one with a session of its own opens it.
func subAgent(c *ui.Context, p *nui.Page, st *state, it *client.Item) {
	k := nui.Tok(c)
	sub := it.Sub
	done := sub.Status == client.StatusDone || sub.Status == "completed"
	word, col := "Running", k.AccentInk
	if done {
		word, col = "Done", k.GreenFG
	} else if sub.Status == client.StatusError {
		word, col = "Error", k.RedFG
	}
	state := nui.T(word)
	if sub.Duration > 0 {
		state += " · " + nui.DurationText(sub.Duration)
	}
	if sub.SessionID == "" {
		open := st.open[it.ID]
		card(c).Children(func() {
			h := ui.ButtonBase(c).Height(36).Padding(0, 12).Gap(8).Justify(ui.Start).MinWidth(0).Expanded(open).Label(sub.Name)
			if h.Clicked() {
				toggle(st, it.ID)
			}
			h.Children(func() {
				nui.Icon(c, "people", 15).TextColor(k.Text3)
				ui.Text(c, nui.T("Sub-agent")+" · "+sub.Name).FontSize(nui.FSSm).FontWeight(500).TextColor(k.Text).SingleLine().Shrink(0)
				ui.Text(c, sub.Task).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Grow(1).Shrink(1)
				ui.Text(c, nui.T("{0} tool calls", sub.Tools)).FontSize(nui.FSXs).TextColor(k.Text3).Shrink(0)
				ui.Text(c, state).FontSize(nui.FSSm).FontWeight(600).TextColor(col).Shrink(0)
				ui.Box(c).TextColor(k.Text3).Rotate(h.Animate("chev", b2f(open)*180, 150e6)).Children(func() { nui.Icon(c, "chevron.down", 14) })
			})
			if open {
				ui.Column(c).Padding(0, 12, 12, 12).Gap(2).Children(func() {
					if sub.Summary != "" {
						ui.Text(c, sub.Summary).FontSize(nui.FSSm).TextColor(k.Text2).PaddingBottom(6)
						ui.Box(c).Height(1).Background(k.Hairline).MarginBottom(2)
					}
					for i, s := range sub.Steps {
						if s == nil {
							continue
						}
						ui.Row(c.Key(i)).MinHeight(24).Gap(8).MinWidth(0).Children(func() {
							nui.Icon(c, iconOr(toolIcon, s.Kind, "wrench"), 13).TextColor(k.Text3)
							ui.Text(c, s.Title).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Grow(1).Shrink(1)
							if len(s.Locations) > 0 {
								ui.Text(c, s.Locations[0]).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(2)
							}
							st := toolState(s.Status)
							if st == "waiting" {
								st = "running"
							}
							tdot(c, st)
						})
					}
				})
			}
		})
		return
	}
	b := nui.Frost(c, ui.ButtonBase(c)).Column().Padding(10, 12).Gap(4).Radius(nui.RTile).AlignItems(ui.Stretch).Label(sub.Name)
	if b.Hovered() {
		b.Background(k.Hover)
	}
	if b.Clicked() {
		p.Go("/session/" + sub.SessionID)
	}
	b.Children(func() {
		ui.Row(c).Gap(8).MinWidth(0).Children(func() {
			ui.Text(c, nui.T("Sub-agent")+" · "+sub.Name).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(0)
			ui.Text(c, sub.Task).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Grow(1).Shrink(1)
			ui.Text(c, state).FontSize(nui.FSSm).FontWeight(600).TextColor(col).Shrink(0)
		})
		if sub.Summary != "" {
			ui.Text(c, sub.Summary).FontSize(nui.FSSm).TextColor(k.Text2)
		}
	})
}

// deliverable is a deliverable inline (.inlinedlv): a thumbnail of an
// image, else its kind's icon; it opens in the deliverables page.
func deliverable(c *ui.Context, p *nui.Page, w *client.Workspace, it *client.Item) {
	k := nui.Tok(c)
	if w == nil {
		return
	}
	var dl *client.Deliverable
	for i := range w.Deliverables {
		if w.Deliverables[i].ID == it.Deliverable {
			dl = &w.Deliverables[i]
		}
	}
	if dl == nil {
		return
	}
	b := nui.Frost(c, ui.ButtonBase(c)).Padding(8).Gap(10).Radius(nui.RCard).Justify(ui.Start).Label(dl.Title)
	if b.Hovered() {
		b.Background(k.Hover)
	}
	if b.Clicked() {
		p.Go("/deliverables/" + dl.ID)
	}
	b.Children(func() {
		if dl.Kind == "image" {
			ui.Box(c).Size(120, 76).Radius(8).Clip().Shrink(0).Children(func() { picView(c, p, "dlv:"+dl.ID, 120, 76) })
		} else {
			ui.Box(c).Size(52, 52).Radius(8).Background(k.Well).Center().Shrink(0).TextColor(k.Text2).Children(func() {
				nui.Icon(c, iconOr(kindIcon, dl.Kind, "doc"), 22)
			})
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			nui.Faint(c, fmt.Sprintf("%s · v%d", nui.T("Deliverable"), dl.Version))
			ui.Text(c, dl.Title).FontWeight(600).TextColor(k.Text).SingleLine()
			ui.Text(c, dl.Path).Font(nui.Mono).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine()
		})
		nui.Icon(c, "chevron.right", 14).TextColor(k.Text3)
	})
}

// branchSwitch is where the conversation branches at an item: move
// between the branches.
func branchSwitch(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace, item string) {
	k := nui.Tok(c)
	origin := d.Agent.ID
	if d.Agent.OriginItem == item && d.Agent.Origin != "" {
		origin = d.Agent.Origin
	}
	var forks []client.Agent
	for _, a := range w.Agents {
		if a.Origin == origin && a.OriginItem == item {
			forks = append(forks, a)
		}
	}
	if len(forks) == 0 {
		return
	}
	first, ok := findAgent(w.Agents, origin)
	if !ok {
		first = d.Agent
	}
	list := append([]client.Agent{first}, forks...)
	i := 0
	var names []string
	for j, a := range list {
		if a.ID == d.Agent.ID {
			i = j
		}
		n := nui.RoleName(a) + " · " + a.ProgramName
		if a.Origin != "" {
			n = "⑂ " + n
		}
		names = append(names, n)
	}
	goTo := func(j int) { p.Replace("/session/" + list[(j+len(list))%len(list)].ID) }
	ui.Row(c).Gap(8).TextColor(k.Text2).Label(nui.T("Branches")).Children(func() {
		ui.Box(c).Height(1).Grow(1).MinWidth(20).Background(k.Hairline)
		if nui.IconBtn(c, "chevron.left", nui.T("Previous branch"), 12).Clicked() {
			goTo(i - 1)
		}
		ui.Text(c, fmt.Sprintf("%s %d/%d", nui.T("Branch"), i+1, len(list))).FontSize(nui.FSSm)
		if nui.IconBtn(c, "chevron.right", nui.T("Next branch"), 12).Clicked() {
			goTo(i + 1)
		}
		nui.Faint(c, strings.Join(names, "  ·  ")).SingleLine().MaxWidthPercent(50)
		ui.Box(c).Height(1).Grow(1).MinWidth(20).Background(k.Hairline)
	})
}

// openLink follows a link of the agent's text: a page of the app, else
// nothing (the web opens http links in the browser; MyGo's markdown does
// that itself when OnLink is not set, so it is set only for app paths).
func openLink(p *nui.Page, svc ui.Services, url string) {
	if strings.HasPrefix(url, "#/") {
		p.Go(url[1:])
		return
	}
	if strings.HasPrefix(url, "/") {
		p.Go(url)
		return
	}
	if ui.SafeToOpen(url) {
		svc.OpenURL(url)
	}
}
