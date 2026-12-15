package session

import (
	"context"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
	"slices"
	"strings"
	"time"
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
	rowPlanProp                // a plan the Secretary Bot proposes, 确认 / 取消 (secretary_plan_card.go)
)

type row struct {
	kind        rowKind
	it          *client.Item
	run         []*client.Item
	turn        *turn
	files       []fileSum
	key         string
	imageDetail bool
	planProp    *client.PlanProposal
	planItem    string // its item in the approval queue
}

// conversation is the timeline and the composer (session.tsx
// Conversation). The timeline is a virtualized list keyed by item, which
// follows its end as replies stream in until the person scrolls up, and
// keeps its place as older items load above.
func conversation(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace, panel ui.Element) {
	sub := d.Agent.Role == client.RoleSubagent // read-only (subview.go)
	if !nui.IsHistory(d.Agent) && nui.Can(w, "full") && !sub {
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
	full := nui.Can(w, "full") && !sub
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
	st.viewSrc = all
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
		found := false
		for i := range items {
			if items[i].Approval == st.apGo {
				st.find.show = items[i].ID
				found = true
			}
		}
		if !found {
			// Its card is not in the conversation (not loaded, or none):
			// it is answered on a sheet, never a Show that does nothing.
			st.apSheet = st.apGo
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
	if !sec && !sub && !p.App.Settings().TurnsOpen { // a sub-agent's is opened to read its work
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
	// The working state shows once (SPEC §4): on a desktop in the
	// composer's row in words ("Working for 2 min 52 s"), so the list has
	// no thinking line; a phone's composer has only the dot for it.
	if p.Phone && thinkingNow(d, st) {
		rows = append(rows, row{kind: rowThinking, key: "\x00thinking"})
	}
	rows = append(rows, queueRows(d)...)
	// The plans the Secretary Bot proposed wait at the end of its chat
	// until the person confirms or cancels them: the queue's items
	// (client.ProposalItems), as everywhere.
	if isSecretary(d.Agent) && w != nil && w.Secretary != nil && w.Secretary.Session == d.Agent.ID {
		for _, a := range client.ProposalItems(w) {
			if pr := a.Proposal; pr.Plan != nil && pr.ProposedBy != client.ProposedByPersonQuick {
				rows = append(rows, row{kind: rowPlanProp, key: "\x00plan:" + pr.ID, planProp: pr.Plan, planItem: a.ID})
			}
		}
	}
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
	st.list.FollowAnimation = st.followGlide(items, time.Now()) // follow.go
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
			case rowPlanProp:
				column(c, func() { planProposalCard(c.Key(r.key), p, st, w, r.planItem, *r.planProp) })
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
					kit.Fill(ui.Column(c).Gap(6).Padding(8, 12), k.RedBG, nui.RTile).Border(1, k.Red.Alpha(.4)).Children(func() {
						ui.Text(c, nui.T("The agent did not start")).FontSize(nui.FSSm).FontWeight(600).TextColor(k.RedFG)
						ui.Text(c, text).FontSize(nui.FSSm).TextColor(k.RedFG).Tooltip(raw)
						ui.Text(c, nui.T("Send a message to start it again.")).FontSize(nui.FSXs).TextColor(k.Text3)
					})
					return
				}
				nui.Empty(c, nui.T("No messages yet"), nil) // the composer is right under it
			}
		})
		// A selection in the conversation can be split out: ⌘⇧S and the
		// ⋯'s "Split into lines…" take it (selectionOf).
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
	dock(c, p, st, d, w)      // dock.go: approvals, plan, queue, goal
	acceptBar(c, p, st, d, w) // acceptbar.go: 待验收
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
