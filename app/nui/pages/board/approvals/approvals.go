// Package approvals is the approval queue (frontend/src/approvals.tsx):
// many agents asking at once, so cards are grouped by task and agent and
// sorted by time; each can be allowed once, always (with a scope), or
// denied with a reason the agent reads; a group can be answered together;
// the keyboard does it all (↑↓ select, ⏎ allow, ⌘⏎ always allow, ⌫ deny).
// Mode requests (an agent asking for bypass for a while, and why) and
// agents' questions are cards of their own. Dangerous operations always
// ask: no "always allow" for them.
//
// The board's right panel shows Queue for all projects; the phone's board
// shows Phone, whose cards have larger buttons; a
// conversation may show one card inline with Item.
package approvals

import (
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// ── Answers ─────────────────────────────────────────────────

// leaving are the approvals being answered, so their cards leave at once.

// cards keep each card's own state (its menu, the scope chosen, a reason
// being written, a question's answers) by approval id.

type cardState struct {
	open    bool   // the whole command or diff shows
	menu    string // "" | "always" | "deny"
	scope   string
	pattern string
	why     string
	ans     map[string][]string
	text    map[string]string
}

func stateOf(a *nui.App, p client.Approval) *cardState {
	s := pageStateOf(a).cards[p.ID]
	if s == nil {
		s = &cardState{scope: defaultScope(p), ans: map[string][]string{}, text: map[string]string{}}
		if p.Command != "" {
			s.pattern = CommandPattern(p.Command)
		}
		pageStateOf(a).cards[p.ID] = s
	}
	return s
}

// run answers ids: their cards leave at once and stay away until the
// workspace no longer lists them (prune), or come back when the answer
// fails (its toast says why). Clearing them on the next frame, before
// the Hub had answered, showed the card again as if the press were lost.
func run(p *nui.Page, ids []string, fn func(ctx context.Context, s client.Source) error) {
	now := time.Now()
	leaving := pageStateOf(p.App).leaving
	for _, id := range ids {
		leaving[id] = now
	}
	p.App.Do(func(ctx context.Context, s client.Source) error {
		err := fn(ctx, s)
		if err != nil {
			p.App.Update(func() {
				for _, id := range ids {
					if leaving[id] == now {
						delete(leaving, id)
					}
				}
			})
		}
		return err
	}, nil)
}

// leaveFor is how long an answered card stays away while the Hub still
// lists it (a slow answer), before it shows again.
const leaveFor = 30 * time.Second

// Leaving reports whether approval id is being answered: its card is not
// drawn.
func Leaving(a *nui.App, id string) bool {
	t, ok := pageStateOf(a).leaving[id]
	return ok && time.Since(t) < leaveFor
}

// forgetLeft drops the answers the workspace no longer lists, or that
// waited too long.
func forgetLeft(a *nui.App, w *client.Workspace) {
	if len(pageStateOf(a).leaving) == 0 {
		return
	}
	live := map[string]bool{}
	for _, ap := range w.Approvals {
		live[ap.ID] = true
	}
	for id, t := range pageStateOf(a).leaving {
		if !live[id] || time.Since(t) >= leaveFor {
			delete(pageStateOf(a).leaving, id)
		}
	}
}

// AnswerWith answers one approval (a scope, a reason, a question's answers).
func AnswerWith(p *nui.Page, in client.AnswerInput) {
	run(p, []string{in.ID}, func(ctx context.Context, s client.Source) error {
		if ap, ok := s.(client.SessionAPI); ok {
			return ap.AnswerWith(ctx, in)
		}
		return s.Answer(ctx, in.ID, in.Decision)
	})
}

// AnswerBatch answers several approvals the same way.
func AnswerBatch(p *nui.Page, ids []string, decision string) {
	run(p, ids, func(ctx context.Context, s client.Source) error {
		if ap, ok := s.(client.SessionAPI); ok {
			return ap.AnswerBatch(ctx, ids, decision)
		}
		for _, id := range ids {
			if err := s.Answer(ctx, id, decision); err != nil {
				return err
			}
		}
		return nil
	})
}

// defaultScope of "always allow": the kind of command, else the tool.
func defaultScope(p client.Approval) string {
	switch {
	case p.Command != "" && p.Tool == "Bash":
		return "pattern"
	case p.Tool != "":
		return "tool"
	}
	return "session"
}

var oddArg = regexp.MustCompile(`[/."']`)

// CommandPattern is a command's pattern for "commands like it", as the Go
// side makes it: "go test ./..." → "go test *".
func CommandPattern(cmd string) string {
	f := strings.Fields(cmd)
	switch {
	case len(f) == 0:
		return ""
	case len(f) == 1:
		return f[0]
	case strings.HasPrefix(f[1], "-") || oddArg.MatchString(f[1]):
		return f[0] + " *"
	}
	return f[0] + " " + f[1] + " *"
}

// ── The queue ───────────────────────────────────────────────

type group struct {
	key    string
	agent  *client.Agent
	task   string
	taskID string
	items  []client.Approval
}

func groupsOf(w *client.Workspace, list []client.Approval) []group {
	sorted := append([]client.Approval(nil), list...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Created.Before(sorted[j].Created) })
	var groups []*group
	by := map[string]*group{}
	for _, p := range sorted {
		var a *client.Agent
		for i := range w.Agents {
			if w.Agents[i].ID == p.SessionID {
				a = &w.Agents[i]
			}
		}
		taskID := p.TaskID
		if taskID == "" && a != nil {
			taskID = a.TaskID
		}
		key := taskID + "/" + p.SessionID
		g := by[key]
		if g == nil {
			g = &group{key: key, agent: a, taskID: taskID}
			for _, t := range w.Tasks {
				if t.ID == taskID {
					g.task = t.Title
				}
			}
			by[key] = g
			groups = append(groups, g)
		}
		g.items = append(g.items, p)
	}
	// Groups in the order their task's oldest request came; tasks together.
	first := map[string]time.Time{}
	for _, g := range groups {
		if _, ok := first[g.taskID]; !ok {
			first[g.taskID] = g.items[0].Created
		}
	}
	sort.SliceStable(groups, func(i, j int) bool {
		a, b := first[groups[i].taskID], first[groups[j].taskID]
		if !a.Equal(b) {
			return a.Before(b)
		}
		return groups[i].items[0].Created.Before(groups[j].items[0].Created)
	})
	out := make([]group, len(groups))
	for i, g := range groups {
		out[i] = *g
	}
	return out
}

// Opts choose how a queue shows.
type Opts struct {
	// Keys: the keyboard answers the selected card (the board's panel).
	Keys bool
	// Phone: buttons are larger.
	Phone bool
	// Filter keeps some approvals only (nil: all).
	Filter func(client.Approval) bool
	// Most shows the first Most cards only, whole (0: all); a group's
	// head still answers its whole group.
	Most int
}

// queueSel is the card the keys act on, kept while the app runs.

// Waiting are the approvals still to answer, without those being answered.
func Waiting(a *nui.App, w *client.Workspace, filter func(client.Approval) bool) []client.Approval {
	forgetLeft(a, w)
	var list []client.Approval
	for _, p := range w.Approvals {
		if !Leaving(a, p.ID) && (filter == nil || filter(p)) {
			list = append(list, p)
		}
	}
	return list
}

// Queue is the approval queue: cards grouped by task and agent, or a word
// that nothing waits.
func Queue(c *ui.Context, p *nui.Page, w *client.Workspace, o Opts) {
	k := nui.Tok(c)
	list := Waiting(p.App, w, o.Filter)
	if len(list) == 0 {
		nui.Empty(c, nui.T("Nothing to approve"), func() {
			ui.Text(c, nui.T("Agents ask here before risky steps")).
				FontSize(nui.FSSm).TextColor(k.Text2).TextAlign(ui.Center)
		})
		return
	}
	// Forget the state of cards answered.
	if len(pageStateOf(p.App).cards) > 64 {
		live := map[string]bool{}
		for _, ap := range w.Approvals {
			live[ap.ID] = true
		}
		for id := range pageStateOf(p.App).cards {
			if !live[id] {
				delete(pageStateOf(p.App).cards, id)
			}
		}
	}
	groups := groupsOf(w, list)
	var flat []client.Approval
	for _, g := range groups {
		flat = append(flat, g.items...)
	}
	may := nui.Can(w, "approve")
	cur := -1
	for i, ap := range flat {
		if ap.ID == pageStateOf(p.App).queueSel {
			cur = i
		}
	}
	if cur < 0 {
		cur = 0
	}
	if o.Keys && may {
		keys(c, p, flat, cur)
	}
	ui.Column(c).Gap(14).Children(func() {
		if !may {
			notice(c, nui.T("This device can only view. Ask the Hub's owner for approval rights."))
		}
		shown := 0
		for gi, g := range groups {
			g := g
			if o.Most > 0 && shown >= o.Most {
				break
			}
			ui.Column(c.Key(g.key)).Gap(8).Label(g.task).Children(func() {
				if (gi == 0 || groups[gi-1].taskID != g.taskID) && g.task != "" {
					t := ui.Text(c, g.task).FontSize(nui.FSXs).FontWeight(600).TextColor(k.Text3).LetterSpacing(.22).SingleLine().Padding(4, 2, 0, 2)
					if gi > 0 {
						t.PaddingTop(12).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline)
					}
				}
				groupHead(c, p, g, may)
				for _, ap := range g.items {
					ap := ap
					if o.Most > 0 && shown >= o.Most {
						break
					}
					shown++
					sel := o.Keys && flat[cur].ID == ap.ID
					// Phone: the same card, larger buttons; tapped, not swiped.
					card(c.Key(ap.ID), p, w, ap, g.agent, may, sel && !o.Phone, o.Phone)
				}
			})
		}
	})
}

func keys(c *ui.Context, p *nui.Page, flat []client.Approval, i int) {
	if c.FocusTakesText() || len(flat) == 0 {
		return
	}
	cur := flat[i]
	next := func() {
		switch {
		case i+1 < len(flat):
			pageStateOf(p.App).queueSel = flat[i+1].ID
		case i > 0:
			pageStateOf(p.App).queueSel = flat[i-1].ID
		default:
			pageStateOf(p.App).queueSel = ""
		}
	}
	plain := cur.Kind != "question" && cur.Kind != "workflow_limit" && cur.Kind != "continue"
	switch {
	case c.Shortcut(0, ui.KeyDown):
		pageStateOf(p.App).queueSel = flat[min(len(flat)-1, i+1)].ID
	case c.Shortcut(0, ui.KeyUp):
		pageStateOf(p.App).queueSel = flat[max(0, i-1)].ID
	case c.Shortcut(ui.Cmd, ui.KeyEnter):
		if !cur.Danger && cur.Kind != "mode" && plain {
			next()
			AnswerWith(p, client.AnswerInput{ID: cur.ID, Decision: "allow_always", Scope: defaultScope(cur), Pattern: CommandPattern(cur.Command)})
		}
	case c.Shortcut(0, ui.KeyEnter):
		if plain {
			next()
			AnswerWith(p, client.AnswerInput{ID: cur.ID, Decision: "allow_once"})
		}
	case c.Shortcut(0, ui.KeyBackspace) || c.Shortcut(0, ui.KeyDelete):
		if plain {
			next()
			AnswerWith(p, client.AnswerInput{ID: cur.ID, Decision: "reject_once"})
		}
	}
}

func notice(c *ui.Context, s string) {
	k := nui.Tok(c)
	nui.Frost(c, ui.Row(c).Gap(8).Padding(10, 12).Radius(nui.RTile).AlignItems(ui.Start)).Children(func() {
		nui.Icon(c, "bolt", 13).TextColor(k.Text2)
		ui.Text(c, s).FontSize(nui.FSXs).TextColor(k.Text2).Grow(1).MinWidth(0)
	})
}

func plainOf(items []client.Approval) []client.Approval {
	var out []client.Approval
	for _, p := range items {
		if !p.Danger && p.Kind != "mode" && p.Kind != "question" && p.Kind != "continue" && p.Kind != "workflow_limit" {
			out = append(out, p)
		}
	}
	return out
}

func ids(list []client.Approval) []string {
	out := make([]string, len(list))
	for i, p := range list {
		out[i] = p.ID
	}
	return out
}

func groupHead(c *ui.Context, p *nui.Page, g group, may bool) {
	k := nui.Tok(c)
	a := g.agent
	plain := plainOf(g.items)
	var reads []client.Approval
	for _, x := range plain {
		if x.ReadOnly {
			reads = append(reads, x)
		}
	}
	ui.Column(c).Gap(6).MinWidth(0).Children(func() {
		ui.Row(c).Gap(6).MinWidth(0).Shrink(1).Children(func() {
			name := g.items[0].Agent
			if a != nil {
				nui.Mark(c, a.Icon, a.ProgramName, 20)
				name = nui.RoleName(*a)
			}
			ui.Text(c, name).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).Tooltip(name)
			if a != nil {
				ui.Text(c, a.ProgramName).FontSize(nui.FSSm).TextColor(k.Text3).SingleLine().Shrink(1)
			}
			ui.Row(c).Height(18).MinWidth(18).Padding(0, 5).Radius(9).Background(k.OrangeBG).Justify(ui.Center).Shrink(0).Children(func() {
				ui.Text(c, fmt.Sprint(len(g.items))).FontSize(nui.FSXs).FontWeight(600).TextColor(k.OrangeFG)
			})
		})
		if may && len(g.items) > 1 {
			// The agent is named just above, so the buttons need not: Allow all,
			// Allow read-only, and a quiet Deny all at the end.
			ui.Row(c).Gap(4).MinWidth(0).Children(func() {
				if len(plain) > 0 {
					if nui.Btn(c, nui.T("Allow all"), "", nui.BtnDefault, nui.BtnXs).
						Tooltip(nui.T("Dangerous operations and mode requests still ask")).Clicked() {
						AnswerBatch(p, ids(plain), "allow_once")
					}
				}
				if len(reads) > 0 && len(reads) < len(plain) {
					if nui.Btn(c, nui.T("Allow read-only"), "", nui.BtnDefault, nui.BtnXs).Clicked() {
						AnswerBatch(p, ids(reads), "allow_once")
					}
				}
				ui.Spacer(c).MinWidth(0)
				if nui.Btn(c, nui.T("Deny all"), "", nui.BtnGhost, nui.BtnXs).Clicked() {
					AnswerBatch(p, ids(g.items), "reject_once")
				}
			})
		}
	})
}

// ── A card ──────────────────────────────────────────────────

var stdIDs = map[string]bool{"allow": true, "always": true, "reject": true, "allow_once": true, "allow_always": true, "reject_once": true, "reject_always": true}
var stdKinds = map[string]bool{"allow_once": true, "allow_always": true, "reject_once": true, "reject_always": true}

// Item is one card on its own, e.g. inline in a conversation.
func Item(c *ui.Context, p *nui.Page, w *client.Workspace, ap client.Approval) {
	var a *client.Agent
	for i := range w.Agents {
		if w.Agents[i].ID == ap.SessionID {
			a = &w.Agents[i]
		}
	}
	if forgetLeft(p.App, w); Leaving(p.App, ap.ID) {
		// Answered here: it says so until the Hub has it, rather than a
		// card that seems to ignore the press.
		nui.Faint(c.Key(ap.ID), nui.T("Answering…"))
		return
	}
	card(c.Key(ap.ID), p, w, ap, a, nui.Can(w, "approve"), false, false)
}

// shell is a card's material (.apcard.frost and its kinds).
func shell(a *nui.App, c *ui.Context, ap client.Approval, sel, phone bool) ui.Element {
	k := nui.Tok(c)
	pad := float32(12)
	if phone {
		pad = 14
	}
	e := nui.Frost(c, ui.Column(c).Radius(nui.RCard).Padding(pad).Gap(8).MinWidth(0))
	switch {
	case ap.Kind == "mode" || ap.Kind == "continue":
		e.BorderColor(k.Gold.Alpha(.7)).Background(k.Gold.Alpha(.10).Mix(k.FrostBG, .5))
	case ap.Kind == "question":
		e.BorderColor(k.AccentLine)
	case ap.Danger:
		e.BorderColor(k.Red.Alpha(.45))
	}
	if sel {
		e.Shadow(0, 0, 0, 2, k.Accent)
	}
	if e.Clicked() {
		pageStateOf(a).queueSel = ap.ID
	}
	return e
}

func card(c *ui.Context, p *nui.Page, w *client.Workspace, ap client.Approval, a *client.Agent, may, sel, phone bool) {
	k := nui.Tok(c)
	st := stateOf(p.App, ap)
	switch ap.Kind {
	case "question":
		questionCard(c, p, ap, st, may, sel, phone)
		return
	case "workflow_limit":
		limitCard(c, p, ap, sel, phone)
		return
	case "continue":
		shell(p.App, c, ap, sel, phone).Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				nui.Pill(c, nui.T("Paused"), nui.ToneWarn)
				title := ap.Title
				if title == "" {
					title = nui.T("Continue?")
				}
				ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
				nui.Faint(c, nui.Ago(ap.Created))
			})
			if ap.Reason != "" {
				reason(c, ap.Reason)
			}
			if may {
				opts := ap.Options
				if len(opts) == 0 {
					opts = []client.ApprovalOption{{ID: "allow", Name: nui.T("Continue"), Kind: "allow_once"}, {ID: "reject", Name: nui.T("Stop"), Kind: "reject_once"}}
				}
				ui.Row(c).Gap(8).Children(func() {
					for _, o := range opts {
						if strings.HasPrefix(o.Kind, "reject") {
							if nui.Btn(c.Key(o.ID), o.Name, "", nui.BtnDefault, nui.BtnMd).Clicked() {
								AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: o.ID})
							}
						}
					}
					ui.Spacer(c)
					for _, o := range opts {
						if !strings.HasPrefix(o.Kind, "reject") {
							kind := nui.BtnDefault
							if strings.HasPrefix(o.Kind, "allow") {
								kind = nui.BtnPrimary
							}
							if nui.Btn(c.Key(o.ID), o.Name, "", kind, nui.BtnMd).Clicked() {
								AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: o.ID})
							}
						}
					}
				})
			}
		})
		return
	case "mode":
		shell(p.App, c, ap, sel, phone).Children(func() {
			ui.Row(c).Gap(6).Children(func() {
				nui.Pill(c, modeLabel(ap.Mode), nui.ToneGold).Tooltip(nui.T("Dangerous operations still ask. Ends when time is up or you revoke it."))
				ui.Text(c, nui.T("Asks for {0} for {1} min", modeLabel(ap.Mode), ap.Minutes)).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
				ui.Spacer(c)
				nui.Faint(c, nui.Ago(ap.Created))
			})
			if ap.Reason != "" {
				reason(c, ap.Reason)
			}
			suggestion(c, p, ap, may)
			if may {
				ui.Row(c).Gap(8).Children(func() {
					if nui.Btn(c, nui.T("Deny"), "", nui.BtnDefault, btnSize(phone)).Clicked() {
						st.menu = toggle(st.menu, "deny")
					}
					ui.Spacer(c)
					label := nui.T("Allow")
					if ap.Minutes > 0 {
						label = nui.T("Allow for {0} min", ap.Minutes)
					}
					if nui.Btn(c, label, "", nui.BtnPrimary, btnSize(phone)).Clicked() {
						AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once"})
					}
				})
			}
			if st.menu == "deny" {
				denyBox(c, p, ap, st)
			}
		})
		return
	}
	// The agent's own choices, beyond what the buttons already answer: an
	// option is covered when its id is a standard one or it is the only one
	// of a standard kind.
	perKind := map[string]int{}
	for _, o := range ap.Options {
		perKind[o.Kind]++
	}
	var own []client.ApprovalOption
	for _, o := range ap.Options {
		if !stdIDs[o.ID] && !(stdKinds[o.Kind] && perKind[o.Kind] == 1) {
			own = append(own, o)
		}
	}
	verb := nui.T("asks")
	switch {
	case ap.Command != "" && ap.ReadOnly:
		verb = nui.T("wants to read")
	case ap.Command != "":
		verb = nui.T("wants to run")
	case ap.Diff != "" || len(ap.Files) > 0:
		verb = nui.T("wants to edit")
	}
	long := len(ap.Command) > 90 || strings.Contains(ap.Command, "\n")
	shell(p.App, c, ap, sel, phone).Children(func() {
		ui.Row(c).Gap(6).MinWidth(0).Children(func() {
			ui.Row(c).Gap(0).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, verb).FontSize(nui.FSSm).TextColor(k.Text).SingleLine().Shrink(0)
				// what it is, in the words the conversation's card uses: its
				// title; the tool's own name only when it gives none
				if title := cmp.Or(ap.Title, ap.Tool); ap.Command == "" && title != "" {
					ui.Text(c, "·").FontSize(nui.FSSm).TextColor(k.Text3).Padding(0, 5).Shrink(0)
					ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1).Tooltip(title)
				}
			})
			if ap.Danger {
				nui.Pill(c, nui.T("Dangerous"), nui.ToneError).Tooltip(nui.T("Dangerous operations always ask"))
			}
			if ap.ReadOnly {
				nui.Pill(c, nui.T("Read-only"), nui.ToneGray)
			}
			nui.Faint(c, nui.Ago(ap.Created)).SingleLine()
		})
		if ap.Command != "" {
			cmd := ui.Text(c, ap.Command).Font(nui.Mono).FontSize(nui.FSSm).TextColor(k.Text).Padding(6, 8).Radius(nui.RTab).Background(k.Well).Selectable()
			if long && !st.open {
				cmd.MaxLines(2)
			}
			if long && cmd.Clicked() {
				st.open = !st.open
			}
		}
		if ap.Diff != "" {
			ui.Column(c).Gap(4).AlignItems(ui.Start).Children(func() {
				max := 6
				if st.open {
					max = 0
				}
				Diff(c, ap.Diff, max).AlignSelf(ui.Stretch)
				label := nui.T("Show the whole diff")
				if st.open {
					label = nui.T("Show less")
				}
				if link(c, label).Clicked() {
					st.open = !st.open
				}
			})
		}
		if len(ap.Files) > 0 && ap.Diff == "" {
			var names []string
			for _, f := range ap.Files {
				names = append(names, f.Path)
			}
			ui.Text(c, strings.Join(names, ", ")).FontSize(nui.FSSm).TextColor(k.Text3)
		}
		if ap.Dir != "" {
			// where; what (the tool's raw name: Edit, Bash) the line above says
			nui.Faint(c, ap.Dir).SingleLine()
		}
		suggestion(c, p, ap, may) // the secretary's advice (suggestion.go)
		if may {
			ui.Row(c).Gap(8).Children(func() {
				deny := nui.Btn(c, nui.T("Deny"), "", nui.BtnDefault, btnSize(phone)).
					Tooltip(nui.T("Deny") + " (⌫) · " + nui.T("Why, or what to do instead"))
				if st.menu == "deny" {
					deny.BorderColor(k.AccentLine)
				}
				if deny.Clicked() {
					st.menu = toggle(st.menu, "deny")
				}
				ui.Spacer(c)
				splitAllow(c, p, ap, st, phone)
			})
		}
		if may && len(own) > 0 {
			ui.Row(c).Gap(6).Wrap().GapY(6).Children(func() {
				nui.Faint(c, nui.T("The agent offers:"))
				for _, o := range own {
					if nui.Btn(c.Key(o.ID), o.Name, "", nui.BtnDefault, nui.BtnXs).Clicked() {
						AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: o.ID})
					}
				}
			})
		}
		if st.menu == "always" {
			scopeBox(c, p, ap, a, st)
		}
		if st.menu == "deny" {
			denyBox(c, p, ap, st)
		}
	})
}

func btnSize(phone bool) nui.BtnSize {
	return nui.BtnMd
}

func toggle(cur, v string) string {
	if cur == v {
		return ""
	}
	return v
}

// splitAllow is "Allow once" with its caret for "Always allow" (.split).
func splitAllow(c *ui.Context, p *nui.Page, ap client.Approval, st *cardState, phone bool) {
	k := nui.Tok(c)
	h := float32(32)
	if phone {
		h = 38
	}
	ui.Row(c).Gap(0).Shrink(0).Children(func() {
		once := nui.Btn(c, nui.T("Allow once"), "", nui.BtnPrimary, nui.BtnMd).Height(h).Tooltip("⏎").Padding(0, 14)
		if !ap.Danger {
			once.Radius(nui.RBtn, 0, 0, nui.RBtn)
		}
		if once.Clicked() {
			AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once"})
		}
		if ap.Danger {
			return
		}
		caret := ui.ButtonBase(c).Size(30, h).Radius(0, nui.RBtn, nui.RBtn, 0).Background(k.Accent).TextColor(k.AccentFG).Center().
			BorderWidth(0, 0, 0, 1).BorderColor(k.AccentFG.Alpha(.3)).Label(nui.T("Always allow")).Tooltip(nui.T("Always allow") + " (⌘⏎)")
		if caret.Hovered() || st.menu == "always" {
			caret.Opacity(.92)
		}
		caret.Children(func() { nui.Icon(c, "chevron.down", 12) })
		if caret.Clicked() {
			st.menu = toggle(st.menu, "always")
		}
	})
}

func reason(c *ui.Context, s string) {
	k := nui.Tok(c)
	ui.Text(c, s).FontSize(nui.FSSm).TextColor(k.Text2).LineHeight(1.45).Padding(6, 10).Background(k.Well).
		BorderWidth(0, 0, 0, 3).BorderColor(k.Gold).Radius(0, nui.RTab, nui.RTab, 0)
}

func link(c *ui.Context, label string) ui.Element {
	k := nui.Tok(c)
	b := ui.ButtonBase(c).Label(label)
	b.Children(func() {
		t := ui.Text(c, label).FontSize(nui.FSXs).TextColor(k.AccentInk)
		if b.Hovered() {
			t.Underline()
		}
	})
	return b
}

// box is the inset of a card's menu (.scopebox).
func box(c *ui.Context) ui.Element {
	k := nui.Tok(c)
	return ui.Column(c).Gap(6).Padding(10).Radius(nui.RTile).Background(k.FieldBG).Border(1, k.FieldBorder)
}

func scopeBox(c *ui.Context, p *nui.Page, ap client.Approval, a *client.Agent, st *cardState) {
	k := nui.Tok(c)
	type opt struct{ key, label, detail string }
	var opts []opt
	if ap.Command != "" {
		opts = append(opts, opt{"command", "This command", ap.Command}, opt{"pattern", "Commands like it", ""})
	}
	if ap.Tool != "" {
		opts = append(opts, opt{"tool", "This tool", ap.Tool})
	}
	if ap.Dir != "" {
		opts = append(opts, opt{"dir", "This directory", ap.Dir})
	}
	sess := ""
	if a != nil {
		sess = a.Name + " · " + a.ProgramName
	}
	opts = append(opts, opt{"session", "This conversation", sess})
	box(c).Children(func() {
		nui.Faint(c, nui.T("Always allow for:"))
		for _, o := range opts {
			o := o
			on := st.scope == o.key
			row := ui.Row(c.Key(o.key)).Gap(8).AlignItems(ui.Start).Padding(3, 0)
			row.Children(func() {
				radio(c, on).MarginTop(2)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, nui.T(o.label)).FontSize(nui.FSSm).TextColor(k.Text)
					if o.key == "pattern" {
						in := ui.TextInput(c, &st.pattern).Font(nui.Mono).FontSize(nui.FSSm).Height(26).Label(nui.T("Pattern")).MarginTop(4)
						if in.Focused() {
							st.scope = "pattern"
						}
					} else if o.detail != "" {
						nui.Faint(c, o.detail).SingleLine()
					}
				})
			})
			if row.Clicked() {
				st.scope = o.key
			}
		}
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.menu = ""
			}
			if nui.Btn(c, nui.T("Always allow"), "", nui.BtnPrimary, nui.BtnSm).Clicked() {
				st.menu = ""
				pat := ""
				if st.scope == "pattern" {
					pat = st.pattern
				}
				AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_always", Scope: st.scope, Pattern: pat})
			}
		})
	})
}

// radio is a radio's ring, filled when on.
func radio(c *ui.Context, on bool) ui.Element {
	k := nui.Tok(c)
	r := ui.Box(c).Size(14, 14).Radius(7).Shrink(0).Center()
	if on {
		r.Border(1.5, k.Accent).Children(func() { ui.Box(c).Size(6, 6).Radius(3).Background(k.Accent) })
	} else {
		r.Border(1.5, k.Text3)
	}
	return r
}

func denyBox(c *ui.Context, p *nui.Page, ap client.Approval, st *cardState) {
	box(c).Children(func() {
		in := ui.TextArea(c, &st.why).Placeholder(nui.T("Why, or what to do instead")).FontSize(nui.FSSm).Lines(2, 6).AutoFocus()
		send := func() {
			st.menu = ""
			AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "reject_once", Reason: strings.TrimSpace(st.why)})
		}
		if in.Shortcut(ui.Cmd, ui.KeyEnter) {
			send()
		}
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnSm).Clicked() {
				st.menu = ""
			}
			label := nui.T("Deny")
			if strings.TrimSpace(st.why) != "" {
				label = nui.T("Deny and tell the agent")
			}
			if nui.Btn(c, label, "", nui.BtnDanger, nui.BtnSm).Clicked() {
				send()
			}
		})
	})
}

// questionsReady: the answers can go. A question with choices needs one
// (or the person's own words); one that only asks for words may stay
// empty, as long as something is answered: "anything to add?" after a
// choice is not a reason to hold the choice back.
func questionsReady(qs []client.Question, ans map[string][]string, text map[string]string) bool {
	any := false
	for _, q := range qs {
		if len(ans[q.ID]) > 0 || strings.TrimSpace(text[q.ID]) != "" {
			any = true
		} else if len(q.Options) > 0 {
			return false
		}
	}
	return any
}

// questionCard: the agent asks; choose, or write, and send.
func questionCard(c *ui.Context, p *nui.Page, ap client.Approval, st *cardState, may, sel, phone bool) {
	k := nui.Tok(c)
	qs := ap.Questions
	ready := questionsReady(qs, st.ans, st.text)
	shell(p.App, c, ap, sel, phone).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			nui.Pill(c, nui.T("Question"), nui.ToneAccent)
			ui.Text(c, ap.Title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).SingleLine().Grow(1).MinWidth(0)
			nui.Faint(c, nui.Ago(ap.Created))
		})
		for _, q := range qs {
			q := q
			ui.Column(c.Key(q.ID)).Gap(6).MinWidth(0).Children(func() {
				ui.Row(c).Gap(6).Wrap().GapY(4).MarginBottom(6).Children(func() {
					if q.Header != "" {
						nui.Chip(c, "", q.Header)
					}
					ui.Text(c, q.Text).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text)
					if q.Multi {
						nui.Faint(c, "· "+nui.T("choose any"))
					}
				})
				ui.Column(c).Gap(4).Children(func() {
					for _, o := range q.Options {
						o := o
						on := slices.Contains(st.ans[q.ID], o.Label)
						b := ui.ButtonBase(c.Key(o.Label)).MinHeight(30).Padding(4, 10).Gap(8).Radius(nui.RBtn).Justify(ui.Start).
							Background(k.FieldBG).Border(1, k.FieldBorder).Disabled(!may).Label(o.Label).Tooltip(o.Description)
						if on {
							b.BorderColor(k.Accent).Background(k.AccentSoft)
						}
						b.Children(func() {
							tick := ui.Box(c).Size(14, 14).Radius(7).Shrink(0)
							if q.Multi {
								tick.Radius(4)
							}
							if on {
								tick.Background(k.Accent).Border(1.5, k.Accent).InsetShadow(0, 0, 0, 2, k.FieldBG)
							} else {
								tick.Border(1.5, k.Text3)
							}
							ui.Row(c).Grow(1).MinWidth(0).Wrap().Children(func() {
								ui.Text(c, o.Label).FontSize(nui.FSSm).TextColor(k.Text)
								if o.Description != "" {
									nui.Faint(c, " · "+o.Description)
								}
							})
						})
						if b.Clicked() {
							cur := st.ans[q.ID]
							switch {
							case !q.Multi:
								st.ans[q.ID] = []string{o.Label}
							case on:
								var next []string
								for _, x := range cur {
									if x != o.Label {
										next = append(next, x)
									}
								}
								st.ans[q.ID] = next
							default:
								st.ans[q.ID] = append(cur, o.Label)
							}
						}
					}
				})
				if q.Free || len(q.Options) == 0 {
					ph := nui.T("Your answer")
					if len(q.Options) > 0 {
						ph = nui.T("Or write your own answer")
					}
					v := st.text[q.ID]
					in := ui.TextInput(c, &v).Placeholder(ph).FontSize(nui.FSSm).Disabled(!may)
					_ = in
					st.text[q.ID] = v
				}
			})
		}
		if may {
			ui.Row(c).Gap(8).Children(func() {
				if nui.Btn(c, nui.T("Skip"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
					AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "reject_once"})
				}
				ui.Spacer(c)
				if nui.Btn(c, nui.T("Send answers"), "", nui.BtnPrimary, nui.BtnMd).Disabled(!ready).Clicked() && ready {
					final := map[string][]string{}
					for _, q := range qs {
						v := append([]string(nil), st.ans[q.ID]...)
						if t := strings.TrimSpace(st.text[q.ID]); t != "" {
							v = append(v, t)
						}
						if len(v) > 0 {
							final[q.ID] = v
						}
					}
					AnswerWith(p, client.AnswerInput{ID: ap.ID, Decision: "allow_once", Answers: final})
				}
			})
		}
	})
}

// limitCard: a workflow run reached its limit; continue or stop
// (workflows.tsx LimitCard).
func limitCard(c *ui.Context, p *nui.Page, ap client.Approval, sel, phone bool) {
	k := nui.Tok(c)
	li := ap.Limit
	unit := func(v float64) string {
		if li == nil {
			return ""
		}
		switch li.Limit {
		case "cost":
			return fmt.Sprintf("$%.2f", v)
		case "duration":
			return fmt.Sprint(int(v/60+.5)) + nui.T(" min")
		}
		return fmt.Sprint(int(v + .5))
	}
	pct := float32(100)
	if li != nil && li.Max > 0 {
		pct = float32(min(100, li.Used/li.Max*100))
	}
	e := nui.Card(c).Padding(12).Gap(8)
	if sel {
		e.Shadow(0, 0, 0, 2, k.Accent)
	}
	e.Children(func() {
		ui.Row(c).Gap(7).Children(func() {
			icon := "loop"
			if li != nil && li.Kind == "watch" {
				icon = "watch"
			}
			nui.Icon(c, icon, 14).TextColor(k.Text2)
			title := ap.Title
			if title == "" && li != nil {
				title = li.Message
			}
			ui.Text(c, title).FontSize(nui.FSSm).FontWeight(600).TextColor(k.Text).Grow(1).MinWidth(0)
		})
		if li != nil {
			ui.Row(c).Gap(8).Children(func() {
				name := li.RunName
				if name == "" {
					name = ap.Agent
				}
				nui.Faint(c, name).SingleLine().Grow(1).MinWidth(0)
				ui.Text(c, unit(li.Used)+" / "+unit(li.Max)).FontSize(nui.FSXs).TextColor(k.Text).SingleLine()
			})
			ui.Box(c).Height(4).Radius(2).Background(k.Track).Clip().Children(func() {
				ui.Box(c).HeightPercent(100).WidthPercent(pct).Background(k.Orange).Radius(2)
			})
		}
		ui.Row(c).Gap(6).Children(func() {
			ui.Spacer(c)
			if nui.Btn(c, nui.T("Stop"), "stop", nui.BtnDefault, nui.BtnSm).Clicked() {
				run(p, []string{ap.ID}, func(ctx context.Context, s client.Source) error { return s.Answer(ctx, ap.ID, "stop") })
			}
			if nui.Btn(c, nui.T("Continue"), "play", nui.BtnPrimary, nui.BtnSm).Clicked() {
				run(p, []string{ap.ID}, func(ctx context.Context, s client.Source) error { return s.Answer(ctx, ap.ID, "continue") })
			}
		})
	})
}

// Diff shows a unified diff (ui.tsx Diff), its first max lines when max > 0.
func Diff(c *ui.Context, text string, max int) ui.Element {
	k := nui.Tok(c)
	rows := strings.Split(text, "\n")
	if len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	cut := 0
	if max > 0 && len(rows) > max {
		cut = len(rows) - max
		rows = rows[:max]
	}
	bg2 := k.Well
	return ui.Column(c).Radius(9).Border(1, k.BtnBorder).Clip().Background(k.FieldBG).Children(func() {
		sc := nui.ScrollX(c, nil).PaddingBottom(nui.ScrollGutter)
		sc.Children(func() {
			// At least the box's width (its last frame's), so that a
			// line's color spans it.
			ui.Column(c).MinWidth(sc.LayoutBounds().W).Children(func() {
				for i, l := range rows {
					line := l
					if line == "" {
						line = " "
					}
					t := ui.Text(c.Key(i), line).Font(nui.Mono).FontSize(11.5).LineHeight(1.5).NoWrap().Padding(0, 10).TextColor(k.Text)
					switch {
					case strings.HasPrefix(l, "+++") || strings.HasPrefix(l, "---") || strings.HasPrefix(l, "diff ") || strings.HasPrefix(l, "index "):
						t.TextColor(k.Text2).FontWeight(600).Background(bg2)
					case strings.HasPrefix(l, "@@"):
						t.TextColor(k.Text3).Background(bg2)
					case strings.HasPrefix(l, "+"):
						t.Background(k.DiffAdd)
					case strings.HasPrefix(l, "-"):
						t.Background(k.DiffDel)
					}
				}
				if cut > 0 {
					ui.Text(c, nui.T("… {0} more lines", cut)).Font(nui.Mono).FontSize(11.5).LineHeight(1.5).Padding(0, 10).TextColor(k.Text3).Background(bg2)
				}
			})
		})
	})
}

// ── Phone ───────────────────────────────────────────────────

// phoneAll: the phone shows every approval, not the first few.

// phoneFolded is how many approvals the phone shows until "Show all".
const phoneFolded = 3

// Phone is the phone board's approvals: the same queue, larger buttons,
// the first few until "Show all".
func Phone(c *ui.Context, p *nui.Page, w *client.Workspace) {
	k := nui.Tok(c)
	n := len(Waiting(p.App, w, nil))
	if n == 0 {
		return
	}
	ui.Column(c).Gap(10).Label(nui.T("Approvals")).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			ui.Text(c, nui.T("Approvals")).FontSize(17).FontWeight(600).TextColor(k.Text)
			ui.Row(c).Height(20).MinWidth(20).Padding(0, 6).Radius(10).Background(k.Badge).Justify(ui.Center).Children(func() {
				ui.Text(c, fmt.Sprint(n)).FontSize(nui.FSXs).FontWeight(600).TextColor(ui.RGB(255, 255, 255))
			})
		})
		// Folded, the first few cards, whole: a cut and faded one read as
		// a card half there.
		most := phoneFolded
		if pageStateOf(p.App).phoneAll {
			most = 0
		}
		Queue(c, p, w, Opts{Phone: true, Most: most})
		if n > phoneFolded {
			label := nui.T("Show all {0}", n)
			if pageStateOf(p.App).phoneAll {
				label = nui.T("Show less")
			}
			if nui.Btn(c, label, "", nui.BtnDefault, nui.BtnMd).Height(44).Clicked() {
				pageStateOf(p.App).phoneAll = !pageStateOf(p.App).phoneAll
			}
		}
	})
}

// modeLabel is a mode as its chip shows it: capitalised, as the app's
// text names modes (the id stays lower case); in Chinese, the mode's name.
func modeLabel(mode string) string {
	s := nui.AgentChoice(mode, "")
	if nui.Lang() == "zh" || s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}
