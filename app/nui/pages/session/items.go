package session

import (
	"context"
	"fmt"
	"slices"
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
	rowOlder    rowKind = iota // "Load earlier messages"
	rowItem                    // an item, what split off after it, the branches there
	rowRest                    // splits anchored to none of the items shown
	rowSecRun                  // a run of the Secretary Bot's own calls, one quiet line (secrun.go)
	rowSignIn                  // held for the Claude sign-in, with the ways on (account.go)
	rowStepRun                 // a run of finished steps, one quiet line (toolrun.go)
	rowAllow                   // waiting for allowance, with Stop waiting (allowance.go)
	rowSent                    // the person's message on its way, or not sent (composer.go)
	rowHanded                  // "Handed over from X ›", the conversation before this one (handoff.go)
	rowTurn                    // a finished turn's line, "Worked for 4 min ›" (turns.go)
	rowImageRun                // consecutive tools with image results
	rowFiles                   // the files a finished turn changed, under its answer (turnfiles.go)
	rowThinking                // the agent works and nothing of it shows yet (thinking.go)
)

type row struct {
	kind        rowKind
	it          *client.Item
	run         []*client.Item
	turn        *turn
	files       []fileSum
	key         string
	imageDetail bool
}

// conversation is the timeline and the composer (session.tsx
// Conversation). The timeline is a virtualized list keyed by item, which
// follows its end as replies stream in until the person scrolls up, and
// keeps its place as older items load above.
func conversation(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace, panel ui.Element) {
	if !nui.IsHistory(d.Agent) && nui.Can(w, "full") {
		st.comp.ats.Drop(c, p.App, panel)
	}
	k := nui.Tok(c)
	if st.mdTok != k {
		st.mdTok = k
		st.md.Theme = &markdown.Theme{FontSize: nui.FS, CodeFont: nui.Mono, LineHeight: 1.6, Text: k.Text, Muted: k.Text3,
			Link: k.AccentInk, Code: k.Text, CodeBackground: k.Well, BlockSpacing: 0.6, ListIndent: mdListIndent}
		// Thoughts and plans read as the reply does, smaller and softer.
		st.mdSoft.Theme = &markdown.Theme{FontSize: nui.FSSm, CodeFont: nui.Mono, LineHeight: 1.55, Text: k.Text2, Muted: k.Text3,
			Link: k.AccentInk, Code: k.Text2, CodeBackground: k.Well, BlockSpacing: 0.5, ListIndent: mdListIndent}
		svc := c.Services()
		st.md.OnLink = func(url string) { followLink(p, st, svc, url) }
		st.mdSoft.OnLink = st.md.OnLink
		nui.SidewaysCode(&st.md)
		nui.SidewaysCode(&st.mdSoft)
	}
	st.runs = whereRuns(p, w, d.Agent)
	st.filesHere = filesHere(p, w, d.Agent.Device)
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
	// An answered approval is a mark on its call's row, not an item
	// (approvalmarks.go): the rows (and a search) go without them, so the
	// calls on either side fold into one run. all keeps them, for what
	// reads the items as they came (older pages, the selection).
	anchored := anchoredItems(ss, w)
	all := items
	items, st.marks = approvalMarks(items, anchored)
	var secretaryCards map[string][]client.SecretaryAction
	if isSecretary(d.Agent) && w != nil && w.Secretary != nil && w.Secretary.Session == d.Agent.ID {
		secretaryCards = secretaryCardsByReply(all, w.Secretary.Actions)
	}
	// A search covers the items, not what is drawn: those before the
	// window are read a page at a time until it has all it can.
	searching := false
	if st.find.open {
		findHits(st, items)
		searching = st.find.q != "" && hasOlder && history && !st.noMore && st.find.pages < maxFindPages
		if searching && !st.loadingOlder {
			st.find.pages++
			loadOlder(p, st, all)
		}
	}
	// The approval strip's Show goes to the approval's card (dock.go), as
	// to a search's match: its fold opens and the list goes there.
	if st.apGo != "" {
		for i := range items {
			if items[i].Approval == st.apGo {
				st.find.show = items[i].ID
			}
		}
		st.apGo = ""
	}
	var rows []row
	for _, h := range handedFrom(d, w) {
		rows = append(rows, row{kind: rowHanded, it: &client.Item{ID: h.ID, Text: h.Name}, key: "\x00from" + h.ID})
	}
	if hasOlder && history && !st.noMore {
		rows = append(rows, row{kind: rowOlder, key: "\x00older"})
	}
	// ids are which of the splits' anchors are among the items shown
	// (hasRest and splitInline ask for nothing else): a map of every item,
	// at each build, was a good part of what a key typed cost.
	var ids map[string]bool
	if ss != nil {
		ids = map[string]bool{}
		for _, o := range ss.Outs {
			if o.Anchor != "" {
				ids[o.Anchor] = false
			}
		}
		if ss.Hint != nil && ss.Hint.Anchor != "" {
			ids[ss.Hint.Anchor] = false
		}
	}
	last := -1
	for i := range items {
		if _, ok := ids[items[i].ID]; ok {
			ids[items[i].ID] = true
		}
		if items[i].Kind == "agent" {
			last = i
		}
	}
	sec := isSecretary(d.Agent)
	var heads map[int]*turn
	var hidden hiddenSet
	if !sec && !p.App.Settings().TurnsOpen {
		heads, hidden = turnsOf(items, st, w, d.Busy) // turns.go
	}
	var files map[int][]fileSum
	if !sec {
		files = turnFiles(items, d.Busy) // turnfiles.go
	}
	shownN := 0
	for i := range items {
		if !hidden.has(i) {
			shownN++
		}
	}
	rows = slices.Grow(rows, shownN+8) // a row an item at most, and a few
	for i := 0; i < len(items); i++ {
		if hidden.has(i) {
			continue
		}
		if t := heads[i]; t != nil {
			rows = append(rows, row{kind: rowItem, it: &items[i], key: items[i].ID}, row{kind: rowTurn, turn: t, key: t.key})
			continue
		}
		if end := imageRunEnd(items, i, anchored, hidden); end > i+1 {
			key := items[i].ID + "\x00images"
			var run []*client.Item
			for j := i; j < end; j++ {
				it := &items[j]
				run = append(run, it)
				if st.find.show == it.ID || (st.find.open && st.find.at < len(st.find.ids) && st.find.ids[st.find.at] == it.ID) {
					st.open[key] = true
				}
			}
			rows = append(rows, row{kind: rowImageRun, run: run, key: key})
			if st.open[key] {
				for _, it := range run {
					rows = append(rows, row{kind: rowItem, it: it, key: it.ID, imageDetail: true})
				}
			}
			i = end - 1
			continue
		}
		if !sec && runMember(items, i, anchored, d.Busy) {
			if j, ok := stepRunAt(items, i, anchored, d.Busy); ok {
				var run []*client.Item
				for x := i; x < j; x++ {
					run = append(run, &items[x])
				}
				key := items[i].ID + "\x00steps"
				// A search's match inside opens the run.
				for _, it := range run {
					if st.find.show == it.ID || (st.find.open && st.find.at < len(st.find.ids) && st.find.ids[st.find.at] == it.ID) {
						st.open[key] = true
					}
				}
				rows = append(rows, row{kind: rowStepRun, run: run, key: key})
				if st.open[key] {
					for _, it := range run {
						rows = append(rows, row{kind: rowItem, it: it, key: it.ID})
					}
				}
				i = j - 1
				continue
			}
		}
		if sec && quietTool(&items[i]) {
			var run []*client.Item
			j := i
			for ; j < len(items) && quietTool(&items[j]); j++ {
				run = append(run, &items[j])
			}
			rows = append(rows, row{kind: rowSecRun, run: run, key: items[i].ID + "\x00run"})
			i = j - 1
			continue
		}
		rows = append(rows, row{kind: rowItem, it: &items[i], key: items[i].ID})
		if sums := files[i]; len(sums) > 0 {
			rows = append(rows, row{kind: rowFiles, files: sums, key: items[i].ID + "\x00files"})
		}
	}
	if ss != nil && len(items) > 0 && hasRest(ss, ids) {
		rows = append(rows, row{kind: rowRest, key: "\x00rest"})
	}
	if m := st.comp.sent; m != nil && (sentArrived(d.Items, m) || sentQueued(d.Queue, m)) {
		st.comp.sent = nil // its place taken by the Hub's copy, or by its line in the queue
	}
	if st.comp.sent != nil {
		rows = append(rows, row{kind: rowSent, key: "\x00sent"})
	}
	if thinkingNow(d, st) {
		rows = append(rows, row{kind: rowThinking, key: "\x00thinking"})
	}
	rows = append(rows, queueRows(d)...)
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
	// The latest finished reply shows its actions always; the others on
	// hover. A turn running has not finished its reply.
	st.latest = ""
	running := d.Busy
	for i := len(items) - 1; i >= 0; i-- {
		it := &items[i]
		if running && it.Kind == "user" && !it.Steered {
			running = false // before the turn running
		} else if !running && it.Kind == "agent" {
			st.latest = it.ID
			break
		}
	}

	// The match to show: its fold opens, and the list goes to it.
	if id := st.find.show; id != "" {
		st.find.show = ""
		for i := range rows {
			if rows[i].kind == rowItem && rows[i].it.ID == id {
				if foldable(rows[i].it) {
					st.open[id] = true
				}
				st.list.HoldPlace()
				st.list.ScrollTo(i, ui.Center)
				break
			}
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
			loadOlder(p, st, all)
		}
	}

	pad := float32(24)
	if p.Phone {
		pad = 12
	}
	if st.find.open {
		findBar(c, p, st, searching)
	}
	box := ui.Box(c).Grow(1).MinHeight(0)
	// Jump to latest floats at the bottom right: where the column has no
	// room beside it, the list keeps a margin for it, so that it never
	// lies over text.
	right, jumpX := pad, float32(24)
	if bw := box.LayoutBounds().W; bw > 0 && bw < 760+2*(pad+40) {
		right, jumpX = pad+28, 6
	}
	box.Children(func() {
		list := ui.List(c, &st.list, len(rows), func(i int) {
			r := rows[i]
			switch r.kind {
			case rowHanded:
				column(c, func() { handedLine(c, p, r.it.ID, r.it.Text) })
			case rowOlder:
				ui.Row(c).Justify(ui.Center).Children(func() {
					b := nui.Btn(c, nui.T("Load earlier messages"), "restore", nui.BtnGhost, nui.BtnSm).Disabled(st.loadingOlder)
					if b.Clicked() {
						loadOlder(p, st, all)
					}
				})
			case rowItem:
				itemRow(c, p, st, d, w, ss, r.it, r.it.ID == streaming, full, r.imageDetail, secretaryCards[r.it.ID])
			case rowImageRun:
				column(c, func() { imageRunCard(c, p, st, r.key, r.run) })
			case rowSecRun:
				column(c, func() { secRun(c, p, st, r.key, r.run) })
			case rowStepRun:
				column(c, func() { stepRun(c, st, r.key, r.run) })
			case rowRest:
				column(c, func() { splitInline(c, p, st, ss, "", ids) })
			case rowSignIn:
				column(c, func() { signInPanel(c, p, d, w, full) })
			case rowAllow:
				column(c, func() { allowancePanel(c, p, d, full) })
			case rowFiles:
				column(c, func() { turnFilesLine(c, p, st, d, w, r.files) })
			case rowTurn:
				column(c, func() { turnLine(c, st, r.turn) })
			case rowSent:
				column(c, func() { sentBubble(c, p, st, d) })
			case rowThinking:
				column(c, func() { thinkingRow(c, st, d) })
			}
		}).Fill().Padding(pad, right, 8, pad).Gap(16).Justify(listJustify(p.App, p.Phone)).Selectable().Label(nui.T("Conversation"))
		nui.Vertical(list, nil) // a gesture down over a wide table or code moves it
		list.Children(func() {
			if len(rows) == 0 {
				if why := startFailure(d.Agent); why != "" {
					// it failed to start (or ended by itself) before saying
					// anything: why, not "send the first prompt", which waits
					// for an agent that is not there
					text, raw := nui.PlainError(why)
					ui.Column(c).Gap(6).Padding(8, 12).Radius(nui.RTile).Background(k.RedBG).Border(1, k.Red.Alpha(.4)).Children(func() {
						ui.Text(c, nui.T("The agent did not start")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.RedFG)
						ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.RedFG).Tooltip(raw)
						ui.Text(c, nui.T("Send a message to start it again.")).FontSize(nui.FSXs).TextColor(k.Text3)
					})
					return
				}
				nui.Empty(c, nui.T("No messages yet"), func() { ui.Text(c, nui.T("Send the first prompt below.")) })
			}
		})
		// A selection in the conversation can be split out: the header's
		// Split becomes "Split out" (head.go splitChip), never over the text.
		st.selText, st.selItems = "", nil
		shown := false
		if sel := list.SelectedTexts(); len(sel) > 0 {
			var parts []string
			for _, s := range sel {
				rs := []rune(s.Text)
				if s.Start >= 0 && s.End <= len(rs) && s.Start < s.End {
					parts = append(parts, string(rs[s.Start:s.End]))
				}
			}
			st.selText = strings.TrimSpace(strings.Join(parts, "\n"))
			st.selItems = itemsOf(all, parts)
			shown = st.selText != "" && !list.Selecting() && full
		}
		if shown != st.selShown {
			st.selShown = shown
			c.Invalidate() // the header was drawn before the list
		}
		if !st.list.AtEnd() && len(rows) > 4 {
			b := nui.Glass(c, ui.ButtonBase(c)).Absolute().Bottom(12).Right(jumpX).Size(32, 32).Radius(16).Center().
				TextColor(k.Text2).Label(nui.T("Jump to latest")).Tooltip(nui.T("Jump to latest"))
			b.Children(func() { nui.Icon(c, "chevron.down", 16) })
			if b.Clicked() {
				st.list.ScrollToEnd()
			}
		}
	})
	dock(c, p, st, d, w) // dock.go: approvals, plan, queue, goal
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
// fork there. A message shows its actions while the pointer is on it; a
// right-click (a long press on a phone) opens them as a menu, with
// splitting from it.
// mdListIndent is the room of a list's markers, in ems: the library
// measures a number without the tabular figures it draws it with, and at
// its own 1.6 the point of "44." fell to a line of its own.
const mdListIndent = 2.2

func itemRow(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace, ss *client.SplitState, it *client.Item, streaming, full, imageDetail bool, cards []client.SecretaryAction) {
	k := nui.Tok(c)
	ui.Column(c).AlignItems(ui.Center).Children(func() {
		col := ui.Column(c).FillWidth().MaxWidth(760).Gap(16)
		msg, split := isMessage(it), full && splittable(it)
		var menu func(m *ui.Menu)
		if msg || split {
			cur := *it
			menu = func(m *ui.Menu) {
				if msg {
					messageItems(m, c, p, st, d, &cur, full)
				}
				if split {
					if msg {
						m.Separator()
					}
					if m.Item(nui.T("Split out")).Chosen() {
						openSplit(st, client.SplitSelection{Items: []string{cur.ID}}, "")
					}
					if m.Item(nui.T("Split from here…")).Chosen() {
						openSplit(st, client.SplitSelection{From: cur.ID}, cur.ID)
					}
					if !msg && !cur.Time.IsZero() {
						if m.Item(nui.T("Fork from here")).Tooltip(nui.T("A new conversation from this point")).Chosen() {
							forkFrom(p, d, &cur)
						}
					}
				}
				m.Separator()
				m.EditItems()
			}
			col.PopoverMenu(menu, nui.ContextLook(c))
			if p.Phone && col.LongPressed() {
				if msg {
					st.menuOpen, st.menuItem = true, it.ID
				} else {
					openSplit(st, client.SplitSelection{Items: []string{it.ID}}, "")
				}
			}
		}
		// What a search found: the current match in the accent, the others
		// tinted.
		if f := &st.find; f.open && f.hit[it.ID] {
			col.Radius(nui.RTile).Padding(4, 8).Margin(-4, -8)
			if f.at < len(f.ids) && f.ids[f.at] == it.ID {
				col.Background(k.AccentSoft).Border(1, k.Accent)
			} else {
				col.Background(k.Hover)
			}
		}
		menuOpen := st.menuOpen && st.menuItem == it.ID
		shown := menuOpen || col.Hovered() || it.ID == st.latest
		col.Children(func() {
			if msg && !p.Phone {
				// The actions are a row of the message's own, under it, kept
				// whether shown or not: they never lie over its text or the
				// next message's, and showing them moves nothing.
				ui.Column(c).Gap(4).Children(func() {
					itemView(c, p, st, w, it, streaming)
					line := ui.Row(c).Height(barH).Margin(0, -5)
					if it.Kind == "user" {
						line.Justify(ui.End)
					}
					line.Opacity(line.Animate("bar", b2f(shown), 120e6))
					line.Children(func() {
						if shown {
							msgBar(c, p, st, d, it, full, menu)
						}
					})
				})
			} else if imageDetail {
				card(c).Children(func() { toolRow(c, p, st, it.ID, it.Tool, it.Duration, 36, true) })
			} else {
				itemView(c, p, st, w, it, streaming)
			}
			for _, card := range cards {
				secretaryActionCard(c.Key(card.ID), p, st, w, card)
			}
			if p.Phone && menuOpen {
				msgAnchor(c, st, menu)
			}
			if ss != nil {
				splitInline(c, p, st, ss, it.ID, nil)
			}
			if w != nil {
				branchSwitch(c, p, d, w, it.ID)
			}
		})
	})
}

var toolIcon = map[string]string{"edit": "code", "execute": "terminal", "read": "doc", "fetch": "globe", "search": "search",
	"think": "brain", "delete": "trash", "move": "arrow.right"}

// kindIcon is a deliverable's icon by its kind.
var kindIcon = map[string]string{"image": "image", "pdf": "doc", "markdown": "doc", "code": "code", "diff": "code", "html": "globe"}

// thoughtHead is a thought's folded line: "Thinking", with how long it
// took once that is a second or more (Codex sends its summary at once:
// "Thinking · 0s" said nothing).
func thoughtHead(seconds float64) string {
	if seconds < 1 {
		return nui.T("Thinking")
	}
	return nui.T("Thinking") + " · " + nui.DurationText(seconds)
}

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
		if it.Resumed {
			// Paddock's "continue" once the allowance is back: a quiet line
			// in the page's words, the prompt in its tooltip.
			quietLine(c, "clock", nui.T("Allowance is back; carrying on with the work"), it.Text)
			return
		}
		if it.Goal {
			// Sent by the goal, not typed: a quiet line, the prompt in its
			// tooltip.
			text := it.Text
			if obj, _ := client.GoalReply(text); obj != "" {
				text = strings.TrimPrefix(obj, "/goal ") // the objective, not Paddock's note
			}
			quietLine(c, "pin", nui.T("Goal")+" · "+nui.MidTrunc(strings.Join(strings.Fields(text), " "), 80), it.Text)
			return
		}
		if n, ok := client.ReadPaddockNote(it.Text); ok && len(it.Images) == 0 {
			// The marks before 0.0.7 keep their own labels; the five of
			// now are labelled by kind.
			label := nui.T("Paddock told the agent")
			if l, ok := sysLabel[n.Mark]; ok {
				label = nui.T(l)
			}
			if l := noteFrom(n); l != "" {
				label = l // a review sent back, a rule's message: whose
			}
			icon := n.Mark
			if n.Messages {
				icon = "team bus"
				msgs := busMessages(n.Body)
				if fromPerson(msgs) {
					// The person's own message to this agent: theirs, as
					// they wrote it, marked as come through the team.
					ui.Column(c).Gap(4).Children(func() {
						ui.Text(c, nui.T("From you, through the team")).FontSize(nui.FSXs).TextColor(k.Text3)
						own := *it
						var texts []string
						for _, x := range msgs {
							texts = append(texts, x.text)
						}
						own.Text = strings.Join(texts, "\n\n")
						userBubble(c, p, st, &own)
					})
					return
				}
				label = busLabel(msgs)
			}
			fold(c, st, it.ID, true, func() {
				nui.Icon(c, iconOr(sysIcon, icon, "suggest"), 13).TextColor(k.Text2)
				ui.Text(c, label).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(1)
			}, func() {
				ui.Text(c, n.Body).FontSize(nui.FSSm).TextColor(k.Text2)
			})
			return
		}
		if brief, task, ok := teamBrief(it.Text); ok {
			// What Paddock put before the task (who the agent is on the
			// team, the tools it has) is folded away: the message is the task.
			ui.Column(c).Gap(6).Children(func() {
				fold(c, st, it.ID+"\x00brief", true, func() {
					nui.Icon(c, "people", 13).TextColor(k.Text2)
					ui.Text(c, nui.T("Paddock's team instructions")).FontSize(nui.FSSm).TextColor(k.Text2).SingleLine().Shrink(1)
				}, func() {
					ui.Text(c, brief).FontSize(nui.FSSm).TextColor(k.Text2)
				})
				if task != "" || len(it.Images) > 0 || len(it.Files) > 0 {
					own := *it
					own.Text = task
					userBubble(c, p, st, &own)
				}
			})
			return
		}
		userBubble(c, p, st, it)
	case "agent":
		// A goal's echo and verdict are Paddock's machinery: the goal's
		// prompt above is its quiet line already (one per round), the
		// verdict is the goal strip's state.
		echo, reply := client.GoalReply(it.Text)
		if echo != "" {
			if strings.TrimSpace(reply) == "" && len(it.Images) == 0 {
				break
			}
			own := *it
			own.Text = reply
			itemView(c, p, st, w, &own, streaming)
			break
		}
		if strings.TrimSpace(reply) == "" && len(it.Images) == 0 {
			break // the verdict alone
		}
		show := func() {
			text := linkLocalImages(reply)
			if streaming {
				markdown.Stream(c, text, &st.md)
			} else {
				markdown.View(c, text, &st.md)
			}
		}
		if len(it.Images) == 0 {
			show()
			break
		}
		// The images the agent shows, under what it says.
		ui.Column(c).Gap(8).Children(func() {
			if it.Text != "" {
				show()
			}
			thumbs(c, p, st, it.ID, imageRefs(nil, it.Images))
		})
	case "thought":
		head := thoughtHead(it.Duration)
		fold(c, st, it.ID, true, func() {
			nui.Icon(c, "brain", 13).TextColor(k.Text2)
			ui.Text(c, head).FontSize(nui.FSSm).TextColor(k.Text2)
		}, func() {
			markdown.View(c, it.Text, &st.mdSoft)
		})
	case "tool":
		if consultTool(it) {
			consultLine(c, st, it) // advisor.go
		} else if it.Tool != nil {
			toolCard(c, p, st, it)
		}
	case "subagent":
		if it.Sub != nil {
			subAgent(c, p, st, w, it)
		}
	case "review":
		if it.Review != nil && it.Review.ID != "" {
			agentReviewCard(c, p, st, it) // review.go: another agent's
		} else if it.Review != nil {
			reviewCard(c, p, st, it)
		}
	case "deliverable":
		deliverable(c, p, st, w, it)
	case "permission":
		if w != nil {
			for _, ap := range w.Approvals {
				if ap.ID == it.Approval {
					approvals.Item(c, p, w, ap)
					return
				}
			}
		}
		if it.Approval == "" {
			// Answered, with no call of its own to mark (approvalmarks.go):
			// one faint line, the command cut to its first line.
			quietLine(c, "checkmark.shield", answeredLine(it), it.Text)
			return
		}
		nui.Card(c).Padding(10, 12).BorderColor(k.Orange.Alpha(.55)).Children(func() {
			ui.Row(c).Gap(8).Children(func() {
				nui.Icon(c, "checkmark.shield", 14).TextColor(k.Text2)
				ui.Text(c, it.Text).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Grow(1).Shrink(1)
				ui.Text(c, nui.T("Answered")).FontSize(nui.FSSm).TextColor(k.Text3)
			})
		})
	case "checkpoint":
		quietLine(c, "restore", it.Text+" · "+nui.Clock(it.Time), it.Detail)
	case "error":
		// An agent's protocol error in plain words; its own in the tooltip.
		text, raw := nui.PlainError(it.Text)
		ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.RedFG).Padding(8, 12).Radius(nui.RTile).Background(k.RedBG).
			Border(1, k.Red.Alpha(.4)).Tooltip(raw)
	default:
		if it.Note != nil && advisorNoteKind(it.Note) {
			advisorNote(c, st, it) // advisor.go
			return
		}
		if it.Note != nil {
			noteLine(c, it)
			return
		}
		text, raw := nui.PlainError(it.Text)
		notice(c, k.OrangeFG, k.OrangeBG, "", text).Tooltip(raw)
	}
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
// its images and the files it attached. One sent while the agent worked
// and read by that turn says so under it.
func userBubble(c *ui.Context, p *nui.Page, st *state, it *client.Item) {
	if !it.Steered {
		userBubbleBody(c, p, st, it)
		return
	}
	k := nui.Tok(c)
	ui.Column(c).Gap(3).Children(func() {
		userBubbleBody(c, p, st, it)
		ui.Row(c).Justify(ui.End).Gap(4).AlignItems(ui.Center).Children(func() {
			nui.Icon(c, "bolt", 11).TextColor(k.Text3)
			nui.Faint(c, nui.T("Sent while working"))
		})
	})
}

func userBubbleBody(c *ui.Context, p *nui.Page, st *state, it *client.Item) {
	k := nui.Tok(c)
	ui.Row(c).Justify(ui.End).Children(func() {
		ui.Column(c).MaxWidthPercent(70).Padding(10, 14).Gap(8).Radius(16, 16, 4, 16).Background(k.Accent).
			SelectionColor(ui.RGBA(255, 255, 255, .35)).Children(func() {
			if it.Text != "" {
				ui.Text(c, it.Text).FontSize(nui.FSSm).LineHeight(1.45).TextColor(k.AccentFG)
			}
			refs := imageRefs(nil, it.Images)
			for i, ref := range refs {
				b := ui.ButtonBase(c.Key(i)).MaxWidth(220).Radius(10).Clip().Border(1, ui.RGBA(255, 255, 255, .5)).Label(nui.T("Image")).Tooltip(nui.T("Open larger"))
				if b.Clicked() {
					st.openImage(refs, i)
				}
				b.Children(func() {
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

// deliverable is a deliverable inline (.inlinedlv): a thumbnail of an
// image, else its kind's icon; it opens in the deliverables page.
func deliverable(c *ui.Context, p *nui.Page, st *state, w *client.Workspace, it *client.Item) {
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
	if dl.Kind == "image" {
		inlineImage(c, p, st, dl)
		return
	}
	b := nui.Frost(c, ui.ButtonBase(c)).Padding(8).Gap(10).Radius(nui.RCard).Justify(ui.Start).Label(dl.Title)
	if b.Hovered() {
		b.Background(k.Hover)
	}
	if b.Clicked() {
		if p.Phone {
			p.Go("/deliverables/" + dl.ID)
		} else {
			openDeliverableBeside(p, dl.ID) // changes.go
		}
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

// inlineImage is an image deliverable shown as the picture itself, as large
// as the column allows up to 360 high; a click opens the image viewer.
func inlineImage(c *ui.Context, p *nui.Page, st *state, dl *client.Deliverable) {
	k := nui.Tok(c)
	ref := "dlv:" + dl.ID
	pic := inlineOf(p, ref)
	b := ui.ButtonBase(c).Radius(10).Clip().Border(1, k.Hairline).MaxWidthPercent(100).Label(dl.Title).Tooltip(dl.Title)
	if b.Clicked() {
		st.openImage([]string{ref}, 0)
	}
	b.Children(func() {
		w, h := float32(0), float32(0)
		if pic.img != nil {
			w, h = ui.ImageSize(pic.img)
		}
		if w <= 0 || h <= 0 {
			picView(c, p, ref, 240, 150)
			return
		}
		if h > 360 {
			w, h = w*360/h, 360
		}
		if w > 560 {
			w, h = 560, h*560/w
		}
		ui.Image(c, pic.img).Fit(ui.Contain).Width(w).Height(h).MaxWidthPercent(100)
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

// openLink follows a link of the agent's text: a page of the app, a
// file (filelinks.go), else
// nothing (the web opens http links in the browser; MyGo's markdown does
// that itself when OnLink is not set, so it is set only for app paths).
func openLink(p *nui.Page, svc ui.Services, url string) {
	if to, ok := pagePath(url); ok {
		p.Go(to)
		return
	}
	if fp := linkedFile("", url); fp != "" {
		openFile(p, svc, fp, filesHere(p, p.Workspace(), ""))
		return
	}
	if ui.SafeToOpen(url) {
		svc.OpenURL(url)
	}
}

// relPath is the first of a tool's paths as the person names it: from the
// session's directory when it is under it.
func relPath(dir string, locs []string) string {
	if len(locs) == 0 {
		return ""
	}
	p := locs[0]
	if dir != "" {
		if rest, ok := strings.CutPrefix(p, strings.TrimRight(dir, "/")+"/"); ok {
			return rest
		}
	}
	return p
}

// TopAlign sets a short conversation at the top of the page instead of its
// bottom on a desktop too: for the store screenshots only.

// listJustify is where a conversation shorter than its page sits: at its
// bottom, by the composer, on a desktop; at its top on a phone, where its
// first line came under a screenful of nothing (the Secretary's brief).
func SetTopAlign(a *nui.App, top bool) { pageStateOf(a).topAlign = top }

func listJustify(a *nui.App, phone bool) ui.Align {
	if pageStateOf(a).topAlign || phone {
		return ui.Start
	}
	return ui.End
}

// startFailure is why agent a failed to start or ended by itself, for a
// conversation with nothing else to show; "" when it did not.
func startFailure(a client.Agent) string {
	if a.Status != client.StatusError && a.Status != client.StatusStopped {
		return ""
	}
	return strings.TrimSpace(a.Error)
}
