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
// panel shows Queue for all projects; a phone what needs the person, one
// at a time on a sheet (Needs); a conversation, the Overview's needs and
// the report page show one card inline with Item.
package approvals

import (
	"context"
	"fmt"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"maps"
	"paddock/app/client"
	"paddock/app/nui"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// ── Answers ─────────────────────────────────────────────────

// run answers ids: their cards leave at once and stay away until the
// workspace no longer lists them (forgetLeft), or come back when the answer
// fails (its toast says why) or takes longer than leaveFor.
func run(p *nui.Page, ids []string, fn func(ctx context.Context, s client.Source) error) {
	now := time.Now()
	leaving := pageStateOf(p.App).leaving
	set := func(change func(m map[string]time.Time)) {
		m := maps.Clone(leaving.Peek())
		change(m)
		leaving.Set(m)
	}
	back := func() {
		set(func(m map[string]time.Time) {
			for _, id := range ids {
				if m[id] == now {
					delete(m, id)
					delete(pageStateOf(p.App).answered, id)
				}
			}
		})
	}
	set(func(m map[string]time.Time) {
		for _, id := range ids {
			m[id] = now
			pageStateOf(p.App).answered[id] = true
		}
	})
	time.AfterFunc(leaveFor, func() { p.App.Update(back) })
	p.App.DoErr(fn, func(err error) {
		if err != nil {
			back()
		}
	})
}

// leaveFor is how long an answered card stays away while the Hub still
// lists it (a slow answer), before it shows again.
const leaveFor = 30 * time.Second

// Leaving reports, followed, whether approval id is being answered: its
// card is not drawn.
func Leaving(a *nui.App, id string) bool {
	_, ok := pageStateOf(a).leaving.Get()[id]
	return ok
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

// group is one agent's requests in one task. First is on the first group
// of its task, which heads it.
type group struct {
	key    string
	agent  *client.Agent
	task   string
	taskID string
	first  bool
	top    bool // the queue's first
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
		out[i].top = i == 0
		out[i].first = i == 0 || groups[i-1].taskID != g.taskID
	}
	return out
}

// Opts choose how a queue shows.
type Opts struct {
	// Keys: the keyboard answers the selected card (the board's panel).
	Keys bool
	// Filter keeps some approvals only (nil: all).
	Filter func(client.Approval) bool
}

// Waiting are the approvals still to answer, without those being answered.
// Followed in a binding.
func Waiting(a *nui.App, w *client.Workspace, filter func(client.Approval) bool) []client.Approval {
	if w == nil {
		return nil
	}
	return staying(a, w.Approvals, filter)
}

func staying(a *nui.App, all []client.Approval, filter func(client.Approval) bool) []client.Approval {
	leaving := pageStateOf(a).leaving.Get()
	var list []client.Approval
	for _, p := range all {
		if _, left := leaving[p.ID]; !left && (filter == nil || filter(p)) {
			list = append(list, p)
		}
	}
	return list
}

// may: this device answers approvals.
func may(p *nui.Page) *ui.Memo[bool] {
	return nui.Pick(p, func(w *client.Workspace) bool { return nui.Can(w, "approve") })
}

// Queue is the approval queue: cards grouped by task and agent, or a word
// that nothing waits.
func Queue(p *nui.Page, o Opts) {
	list := nui.PickList(p, func(w *client.Workspace) []client.Approval { return Waiting(p.App, w, o.Filter) })
	groups := nui.PickList(p, func(w *client.Workspace) []group { return groupsOf(w, list.Get()) })
	// flat are the cards from the top down.
	flat := func() []client.Approval {
		var out []client.Approval
		for _, g := range groups.Get() {
			out = append(out, g.items...)
		}
		return out
	}
	sel := func() string {
		l, id := flat(), pageStateOf(p.App).sel.Get()
		if slices.ContainsFunc(l, func(ap client.Approval) bool { return ap.ID == id }) || len(l) == 0 {
			return id
		}
		return l[0].ID
	}
	can := may(p)
	if o.Keys {
		keys(p, flat, sel, can)
	}
	ui.Show(func() bool { return len(list.Get()) == 0 }, func() {
		nui.Empty(nui.T("Nothing to approve"), func() {
			nui.Note(nui.T("Agents ask here before risky steps")).Style(style.TextAlign(style.Center))
		})
	}, func() {
		ui.Column().Style(style.Gap(14)).Children(func() {
			ui.Show(func() bool { return !can.Get() }, func() {
				nui.Notice(nui.T("This device can only view. Ask the Hub's owner for approval rights."))
			})
			ui.ForStore(groups, func(g group) string { return g.key }, func(g *ui.Store[group]) { queueGroup(p, g, o, sel, can) })
		})
	})
	// Under the person's queue: what agents handle for them.
	AgentHandled(p, o.Filter, false)
}

func queueGroup(p *nui.Page, g *ui.Store[group], o Opts, sel func() string, can *ui.Memo[bool]) {
	k := nui.Tok()
	task := g.Select(func(g *group) string { return g.task })
	ui.Column().Style(style.Gap(8)).Label(task).Children(func() {
		ui.Show(func() bool { x := g.Get(); return x.first && x.task != "" }, func() {
			ui.Text(task).Style(style.FontSize(nui.FSXs), style.FontWeight(600), style.TextColor(k.Text3), style.LetterSpacing(.22), style.SingleLine(true), style.Padding(4, 2, 0, 2), style.BorderColor(k.Hairline),
				style.When(func() bool { return !g.Get().top }, style.Padding(12, 2, 0, 2), style.BorderWidth(1, 0, 0, 0)))
		})
		groupHead(p, g, can)
		ui.For(func() []client.Approval { return g.Get().items }, func(ap client.Approval) string { return ap.ID }, func(ap client.Approval) {
			card(p, ap, can, func() bool { return o.Keys && sel() == ap.ID }, look{})
		})
	})
}

// keys are the board's panel's: ↑↓ select, ⏎ allows, ⌘⏎ always allows, ⌫
// denies the card selected, while no field takes text.
func keys(p *nui.Page, flat func() []client.Approval, sel func() string, can *ui.Memo[bool]) {
	c, st := ui.Current(), pageStateOf(p.App)
	at := func(do func(l []client.Approval, i int)) func() {
		return func() {
			l := flat()
			if i := slices.IndexFunc(l, func(ap client.Approval) bool { return ap.ID == sel() }); i >= 0 && can.Peek() && !c.FocusTakesText() {
				do(l, i)
			}
		}
	}
	move := func(by int) func() {
		return at(func(l []client.Approval, i int) { st.sel.Set(l[min(max(i+by, 0), len(l)-1)].ID) })
	}
	answer := func(in func(ap client.Approval) (client.AnswerInput, bool)) func() {
		return at(func(l []client.Approval, i int) {
			ap := l[i]
			if ap.Kind == "question" || ap.Kind == "workflow_limit" || ap.Kind == "continue" {
				return
			}
			a, ok := in(ap)
			if !ok {
				return
			}
			switch {
			case i+1 < len(l):
				st.sel.Set(l[i+1].ID)
			case i > 0:
				st.sel.Set(l[i-1].ID)
			default:
				st.sel.Set("")
			}
			a.ID = ap.ID
			AnswerWith(p, a)
		})
	}
	deny := answer(func(client.Approval) (client.AnswerInput, bool) {
		return client.AnswerInput{Decision: "reject_once"}, true
	})
	// The keys are the window's while the panel shows and no field takes
	// text: a field keeps its own Enter and Backspace.
	ui.Show(func() bool { return can.Get() && len(flat()) > 0 }, func() {
		ui.Shortcut(0, ui.KeyDown, move(1))
		ui.Shortcut(0, ui.KeyUp, move(-1))
		ui.Shortcut(ui.Cmd, ui.KeyEnter, answer(func(ap client.Approval) (client.AnswerInput, bool) {
			return client.AnswerInput{Decision: "allow_always", Scope: defaultScope(ap), Pattern: CommandPattern(ap.Command)}, !ap.Danger && ap.Kind != "mode"
		}))
		ui.Shortcut(0, ui.KeyEnter, answer(func(client.Approval) (client.AnswerInput, bool) {
			return client.AnswerInput{Decision: "allow_once"}, true
		}))
		ui.Shortcut(0, ui.KeyBackspace, deny)
		ui.Shortcut(0, ui.KeyDelete, deny)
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

func groupHead(p *nui.Page, g *ui.Store[group], can *ui.Memo[bool]) {
	k := nui.Tok()
	items := func() []client.Approval { return g.Get().items }
	plain := func() []client.Approval { return plainOf(items()) }
	reads := func() []client.Approval {
		return slices.DeleteFunc(plain(), func(ap client.Approval) bool { return !ap.ReadOnly })
	}
	ui.Column().Style(style.Gap(6), style.MinWidth(0)).Children(func() {
		ui.Row().Style(style.Gap(6), style.MinWidth(0), style.Shrink(1)).Children(func() {
			type who struct{ name, icon, program string }
			ui.DynamicOn(func() who {
				x := g.Get()
				if x.agent == nil {
					return who{name: x.items[0].Agent}
				}
				return who{nui.RoleName(*x.agent), x.agent.Icon, x.agent.ProgramName}
			}, func(a who) {
				if a.program != "" {
					nui.Mark(a.icon, a.program, 20)
				}
				nui.Note(a.name).Style(style.FontWeight(600), style.TextColor(k.Text), style.SingleLine(true), style.Shrink(1)).Tooltip(a.name)
				if a.program != "" {
					nui.Note(a.program).Style(style.TextColor(k.Text3), style.SingleLine(true), style.Shrink(1))
				}
			})
			ui.Row().Style(style.Height(18), style.MinWidth(18), style.Padding(0, 5), style.Radius(9), style.Background(k.OrangeBG), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				ui.Text(func() string { return fmt.Sprint(len(items())) }).Style(style.FontSize(nui.FSXs), style.FontWeight(600), style.TextColor(k.OrangeFG))
			})
		})
		ui.Show(func() bool { return can.Get() && len(items()) > 1 }, func() {
			// The agent is named just above, so the buttons need not: Allow all,
			// Allow read-only, and a quiet Deny all at the end.
			ui.Row().Style(style.Gap(4), style.MinWidth(0)).Children(func() {
				ui.Show(func() bool { return len(plain()) > 0 }, func() {
					nui.Btn(nui.T("Allow all"), "", nui.BtnDefault, nui.BtnXs).
						Tooltip(nui.T("Dangerous operations and mode requests still ask")).OnClick(func() { AnswerBatch(p, ids(plain()), "allow_once") })
				})
				ui.Show(func() bool { n := len(reads()); return n > 0 && n < len(plain()) }, func() {
					nui.Btn(nui.T("Allow read-only"), "", nui.BtnDefault, nui.BtnXs).OnClick(func() { AnswerBatch(p, ids(reads()), "allow_once") })
				})
				ui.Spacer().Style(style.MinWidth(0))
				nui.Btn(nui.T("Deny all"), "", nui.BtnGhost, nui.BtnXs).OnClick(func() { AnswerBatch(p, ids(items()), "reject_once") })
			})
		})
	})
}
