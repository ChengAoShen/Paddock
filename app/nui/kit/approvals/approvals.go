// Package approvals is the approval queue (frontend/src/approvals.tsx):
// many agents asking at once, so cards are grouped by task and agent and
// sorted by time; each can be allowed once, always (with a scope), or
// denied with a reason the agent reads; a group can be answered together;
// the keyboard does it all (↑↓ select, ⏎ allow, ⌘⏎ always allow, ⌫ deny).
// Mode requests (an agent asking for bypass for a while, and why) and
// agents' questions are cards of their own. Dangerous operations always
// ask: no "always allow" for them.
//
// It is part of kit, the one set of shared controls: the board's right
// panel shows Queue for all projects; the phone's board shows Phone,
// whose cards have larger buttons; a conversation, the Overview's needs
// and the report page show one card inline with Item.
package approvals

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"paddock/app/nui"
	"regexp"
	"sort"
	"strings"
	"time"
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
	for _, ap := range w.Routed { // answered by the person stepping in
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
	// Under the person's queue: what agents handle for them (not while
	// the queue is folded: it shows under the whole queue).
	if o.Most == 0 || len(list) <= o.Most {
		defer AgentHandled(c, p, w, o.Filter, o.Phone)
	}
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
		if p.Batchable() {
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
