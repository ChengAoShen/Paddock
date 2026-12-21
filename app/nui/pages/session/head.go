package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/kit"
)

// headState is the header's: renaming, a question waiting for a yes.
type headState struct {
	renaming bool
	name     string
	confirm  *confirmAsk
	// metaRoom is the room the name column had last frame (its width and
	// the spacer's after it); ctxW what the context use took of it when
	// last shown. The meta line fits in it (meta).
	metaRoom, ctxW float32
	// narrow: the header is a narrow column's (under 600): the name, its
	// state and the ⋯, which holds Changes, Side question and Background.
	narrow bool
	// col: "focused" or "other" in a row of columns (columns.go), "" alone.
	col string
}

// confirmAsk is an action that asks first (the web's confirm()).
type confirmAsk struct {
	text, ok string
	run      func()
	open     bool
}

func ask(st *state, text, ok string, run func()) {
	st.head.confirm = &confirmAsk{text: text, ok: ok, run: run, open: true}
}

// goTo runs an operation that may return a new session, then opens it.
func goTo(p *nui.Page, fn func(ctx context.Context, s client.Source) (string, error)) {
	var id string
	p.App.Do(func(ctx context.Context, s client.Source) error {
		var err error
		id, err = fn(ctx, s)
		return err
	}, func() {
		if id != "" {
			p.Go("/session/" + id)
		}
	})
}

func teamOps(s client.Source) (client.TeamAPI, error) {
	if t, ok := s.(client.TeamAPI); ok {
		return t, nil
	}
	return nil, client.ErrUnsupported
}

// header is the session's header in its panel (SPEC §4): the agent's
// name (double-click renames), its state and role, its task, its program,
// model, machine and context use; Changes · N, Side question, Background
// · N while there are background tasks, and the ⋯. In a row of columns
// every header has the same lines (the project's name on top, the task
// line kept even when empty), so their bodies start at the same height.
func header(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	if d.Agent.Role == client.RoleSubagent {
		subHead(c, p, st, d, w) // its own conversation, read-only (subview.go)
		return
	}
	k := nui.Tok(c)
	a := d.Agent
	width := float32(1000)
	hd := ui.Row(c).Gap(12).Padding(12, 16).MinHeight(64).Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(k.Hairline)
	if b := hd.LayoutBounds(); b.W > 0 {
		width = b.W
	}
	if p.Phone {
		hd.Gap(8).Padding(12) // the switch, the side question and the ⋯ beside the name
	}
	// The focused column's header looks as the others do (no tint): the
	// column bar and the composer's focus say which one has the keys.
	inCols := st.head.col != "" && !p.Phone
	full := nui.Can(w, "full")
	hd.Children(func() {
		if isSecretary(a) {
			nui.SecretaryAvatar(c, 28) // Paddock's mark, not its program's (secretary.go)
		} else {
			nui.Mark(c, a.Icon, a.ProgramName, 28)
		}
		col := ui.Column(c).Gap(2).MinWidth(0).Shrink(1)
		col.Children(func() {
			if inCols {
				// The project's line, kept when there is none: the columns'
				// headers are the same height.
				ui.Text(c, projectName(w, a)).FontSize(nui.FS2xs).TextColor(k.Text3).SingleLine().Height(colLineH).Shrink(1).MinWidth(0)
			}
			ui.Row(c).Gap(8).MinWidth(0).Children(func() {
				nameView(c, p, st, a, full)
				if p.Phone {
					return // the state goes under the name: beside the switch the name had no room
				}
				if w != nil {
					nui.StatePill(c, a, w)
				}
				roleChip(c, a)
				if a.Browser == client.BrowserOn {
					nui.Pill(c, nui.T("Browser"), nui.ToneGray).Tooltip(nui.T("The browser's tools are added to this conversation"))
				}
			})
			if task := taskText(d, w); task != "" && !p.Phone {
				// What it was given to do, always under its name.
				flat := strings.Join(strings.Fields(task), " ")
				tl := ui.Text(c, cutRunes(flat, 140)).FontSize(nui.FSXs).TextColor(k.Text2).SingleLine().Shrink(1).MinWidth(0).
					Tooltip(nui.T("Its task") + "\n" + task)
				if inCols {
					tl.Height(colTaskH) // as tall as the placeholder below
				}
			} else if inCols {
				ui.Box(c).Height(colTaskH) // no task: its line kept, as the other columns have one
			}
			if p.Phone {
				ui.Row(c).Gap(6).MinWidth(0).Children(func() {
					if w != nil {
						nui.StatePill(c, a, w).Shrink(0)
					}
					meta(c, p, st, d, w, width)
				})
			} else if width >= 560 { // two columns of a 1440 window (592) keep it
				meta(c, p, st, d, w, width)
			}
		})
		sp := ui.Spacer(c)
		if cb, sb := col.LayoutBounds(), sp.LayoutBounds(); cb.W > 0 {
			st.head.metaRoom = cb.W + sb.W
		}
		sec := bare(a) // secretary.go, advisor.go: none of a worktree's tools
		narrow := !p.Phone && width < 600 && full && !sec && !isSecretary(a) && !isAdvisor(a)
		// A phone under 360 wide (320, an iPhone SE's) keeps the name and
		// Chat | Changes in the row: Background and Side question go to the
		// ⋯, as in a narrow column.
		if p.Phone && width < 360 && full && !sec && !isSecretary(a) && !isAdvisor(a) {
			narrow = true
		}
		st.head.narrow = narrow
		// The header's buttons are Changes · N, Side question, Background
		// · N (only while there are background tasks) and the ⋯ (SPEC §4).
		// The terminal is the ⋯'s "Open terminal", splitting its "Split
		// into lines…" (⌘⇧S, which splits a selection too), the branches
		// of a forked conversation its "Branch i/n".
		if !p.Phone && !sec && !narrow {
			label := nui.T("Changes")
			if n := len(d.Files); n > 0 {
				label += fmt.Sprintf(" · %d", n)
			}
			kind := nui.BtnDefault
			b := nui.Btn(c, labelIf(width >= 760, label), "sidebar.right", kind, nui.BtnSm).Tooltip(nui.T("Changes and checkpoints"))
			if pageStateOf(p.App).side {
				b.Background(k.AccentSoft)
			}
			if b.Clicked() {
				toggleChanges(p.App)
			}
		}
		if p.Phone && !sec {
			headSwitch(c, st)
		}
		if !sec && !narrow {
			sideButton(c, p, st, width) // side.go
		}
		if !narrow {
			bgChip(c, p, st, d, width) // background.go: nothing without background tasks
		}
		if full && isSecretary(a) {
			secretaryMenu(c, p, st, d, w)
		} else if full && isAdvisor(a) {
			advisorMenu(c, p, st, d)
		} else if full {
			opsMenu(c, p, st, d, w)
		}
		// In a row of columns each has its own ✕ at the header's end (it
		// was only in the ⋯ and ⌘W): the conversation goes on.
		if st.head.col != "" && !p.Phone {
			label := nui.T("Close this column")
			if nui.IconBtn(c.Key("close-col"), "xmark", label, 14).Tooltip(nui.T("The conversation goes on · ⌘W")).Clicked() {
				closeColumnOf(p.App, st.id)
			}
		}
	})
	if cf := st.head.confirm; cf != nil {
		confirmView(c, st, cf)
	}
}

// headSwitch is a phone's Chat | Changes, in the header's row beside the
// side question: 28 high as the row's other buttons. The name gives way
// to it (it truncates), and under 360 wide Background and Side question
// go to the ⋯ (header).
func headSwitch(c *ui.Context, st *state) {
	k := nui.Tok(c)
	opts := nui.Opts("chat", nui.T("Chat"), "changes", nui.T("Changes"))
	at := 0
	if st.phoneTab == "changes" {
		at = 1
	}
	was := at
	seg := ui.SegmentedBase(c, &at, len(opts))
	nui.Frost(c, seg.Track.Height(28).Padding(2).Gap(2).Radius(nui.RBtn).Shrink(0)).Label(nui.T("Chat") + " / " + nui.T("Changes")).Children(func() {
		for i, o := range opts {
			s := seg.Segment(i).Height(24).Padding(0, 8).Radius(nui.RBtn - 2).Label(o.Label)
			on := i == at
			if on {
				s.Background(k.SegOn).Shadow(0, 1, 3, 0, k.SegOnShadow)
			}
			s.Children(func() {
				col := k.Text2
				if on {
					col = k.Text
				}
				t := ui.Text(c, o.Label).FontSize(nui.FSSm).SingleLine().TextColor(col)
				if on {
					t.FontWeight(600)
				}
			})
		}
	})
	if at != was && at >= 0 && at < len(opts) {
		st.phoneTab = opts[at].Value
	}
}

func labelIf(show bool, s string) string {
	if show {
		return s
	}
	return ""
}

// meta is the muted line under the name: program · machine · "N masked"
// (privacy masking) · branch · tokens · account; the usage in its
// tooltip. Where the room is short the
// last of them go first, whole, rather than the line becoming "…".
func meta(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace, width float32) {
	k := nui.Tok(c)
	a := d.Agent
	// The machine by its name; "This machine" beside it, in the tooltip.
	machine, here := nui.AgentMachine(w, a.Device)
	// Program · model · machine …: the model apart from the program that
	// runs it (Claude Code may run gpt-5.6-luna through the pool).
	parts := []string{a.ProgramName}
	if m := nui.ProgramModelName(client.ModelLabel(d.Models, a.Model)); m != "" {
		parts = append(parts, m)
	}
	parts = append(parts, machine)
	if width < 520 { // a phone: the program's name whole, the rest in the tooltip
		parts = parts[:1]
	}
	textW := func(s string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: s, Size: nui.FSXs})
		return w
	}
	// The route and the context use (with its compact button) always show,
	// as before; the words take what room is left, most needed first (the
	// program's name, then the machine, the branch, the tokens and the
	// account), each whole or not at all: none when not even the name fits
	// (the mark beside says the program; their tooltip goes to the route).
	// The room is the name column's (stable whatever the line holds); the
	// context use's width its own when last shown.
	// The route is in the tooltip on the desktop; a phone's line keeps it.
	showRoute := a.Role != client.RoleSubagent && p.Phone
	// A phone's row has its buttons beside the name: there too the words
	// are whole or left out.
	fit, whole := st.head.metaRoom > 0 && (width >= 520 || p.Phone), true
	if fit {
		budget := st.head.metaRoom - st.head.ctxW - 8
		if showRoute {
			budget -= textW(nui.RouteLabel(a)) + 8
		}
		if chip := accountChipText(d, w); chip != "" {
			budget -= min(textW(chip)+24, budget/2) // the account chip shrinks to half the room at most
		}
		parts = fitParts(parts, budget, textW)
		whole = textW(parts[0]) <= budget
	}
	tip := metaTip(d, machine, here, !p.Phone)
	mr := ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0)
	if !p.Phone {
		mr.Height(metaH) // with or without Compact now: split headers stay level
	}
	mr.Children(func() {
		if !fit || whole {
			info := ui.Text(c, strings.Join(parts, " · ")).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Tooltip(tip)
			if width < 520 || fit {
				info.Shrink(0) // whole: what does not fit is left out above
			}
		}
		accountChip(c, p, d, w)
		if showRoute {
			rt := routeTip(d)
			if fit && !whole {
				rt = a.ProgramName + " · " + tip + "\n\n" + rt
			}
			route := ui.Text(c, nui.RouteLabel(a)).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Shrink(0).Tooltip(rt)
			if p.Phone {
				route.Shrink(1) // a phone's header row has its buttons: the words give way
			}
		}
		cx := ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0)
		cx.Children(func() {
			contextUse(c, p, a)
			compactButton(c, p, d, w)
		})
		if b := cx.LayoutBounds(); b.W > 0 {
			st.head.ctxW = b.W
		}
	})
}

// cutRunes is s cut to n runes, "…" where it was cut.
func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// taskText is what the agent was given to do: a lead's task (its team's
// title), a member's delegated task.
func taskText(d *client.SessionDetail, w *client.Workspace) string {
	a := d.Agent
	if a.Role == client.RoleLead {
		if t := strings.TrimSpace(d.Task.Title); t != "" {
			return t
		}
		if t := leadTeam(w, a); t != "" {
			return t
		}
	}
	return strings.TrimSpace(a.TaskDesc)
}

// roleChip is the agent's role, grey, with what that role does and what
// the person can do with it in its tooltip (docs/INTERFACE.md 角色).
func roleChip(c *ui.Context, a client.Agent) {
	name, tip := roleInfo(a.Role)
	if name == "" {
		return
	}
	nui.Chip(c, "", name).Label(name).Tooltip(tip)
}

// roleInfo is a role's name and its explanation; "" for none shown.
func roleInfo(r client.Role) (string, string) {
	switch r {
	case client.RoleLead:
		return nui.T("Lead"), nui.T("Understands the task, splits it, gives the parts to teammates, merges the results and reports to you. You can talk with it and add to the task.")
	case client.RoleWorker:
		return nui.T("Teammate"), nui.T("Does one part in its own branch and reports to the lead when done. You can talk with it, stop it or move it.")
	case client.RoleReviewer:
		return nui.T("Reviewer"), nui.T("Looks at teammates' changes and gives its opinion. You can talk with it.")
	case client.RoleAdvisor:
		return nui.T("Advisor"), nui.T("A strong model that only reads; it advises agents when they ask or finish. It never messages you. You can read its questions and answers.")
	case client.RoleSubagent:
		return nui.T("Sub-agent"), nui.T("A helper Claude Code or Codex opened itself; it hands its result back when done. You can read it.")
	case client.RoleSecretary:
		return nui.T("Secretary Bot"), nui.T("Watches all teams, sorts out what matters for you, makes schedules and rules. You talk with it on the Overview.")
	}
	return "", ""
}

// metaTip is the meta line's tooltip: where it runs, its usage, and what
// the line leaves out (the secrets masked, the branch, the account and,
// with route, how it reaches its models and what it used of the pool).
func metaTip(d *client.SessionDetail, machine string, here, route bool) string {
	a := d.Agent
	where := machine
	if here {
		where += " · " + nui.T("This machine")
	}
	lines := []string{where + " · " + usageTip(a)}
	if a.Branch != "" {
		lines = append(lines, nui.T("Branch")+": "+a.Branch)
	}
	if d.Account != "" {
		lines = append(lines, nui.T("Account")+": "+d.Account)
	}
	if d.Masked > 0 {
		lines = append(lines, nui.T("{0} secrets went to the vendor as placeholders (Settings › Privacy)", d.Masked))
	}
	if route && a.Role != client.RoleSubagent {
		lines = append(lines, nui.RouteLabel(a)+" · "+routeTip(d))
	}
	return strings.Join(lines, "\n") + poolTip(d.PoolUse)
}

// fitParts keeps the first of parts (in their order of importance) whose
// words, joined by " · ", fit in room; the first always stays.
func fitParts(parts []string, room float32, width func(string) float32) []string {
	for n := len(parts); n > 1; n-- {
		if width(strings.Join(parts[:n], " · ")) <= room {
			return parts[:n]
		}
	}
	return parts[:min(1, len(parts))]
}

// routeTip is how the session reaches its models, what that means for its
// usage, and whose sign-in it began on when that is known.
func routeTip(d *client.SessionDetail) string {
	return signInTip(nui.RouteTip(d.Agent), d.Agent)
}

// usageTip is the agent's usage in full: input (and how the cache split
// it, as the context card does), output, cost, turns.
func usageTip(a client.Agent) string {
	in := nui.TokensText(a.TokensIn) + " " + nui.T("Input")
	if s := client.SplitTokens(a.TokensIn, a.TokensCached, a.TokensCacheWrite, a.TokensOut); s.Read+s.Write > 0 {
		in += " (" + nui.CacheText(s) + ")"
	}
	return fmt.Sprintf("%s · %s %s · $%.2f · %d %s", in, nui.TokensText(a.TokensOut), nui.T("Output"), a.CostUSD, a.Turns, nui.T("turns"))
}

// poolTip is, for a pooled session, what it used of each account of the
// pool: its share of each of the account's windows ("this session used
// 23% of Claude Max's 5h window"), the gateway's estimate.
func poolTip(uses []client.PoolUse) string {
	var lines []string
	for _, u := range uses {
		for _, w := range u.Windows {
			name := nui.T(windowNames[w.Kind])
			if name == "" {
				name = w.Kind
			}
			if w.Scope != "" {
				name += " · " + nui.T(w.Scope)
			}
			lines = append(lines, nui.T("This conversation used {0} of {1}'s {2} window, {3} in all",
				percent(w.Share), u.Account, name, percent(w.Used)))
		}
		if len(u.Windows) == 0 && u.Requests > 0 {
			lines = append(lines, nui.T("This conversation used {0} tokens of {1}", nui.TokensText(u.TokensIn+u.TokensOut), u.Account))
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return "\n" + strings.Join(lines, "\n")
}

var windowNames = map[string]string{"5h": "5h", "day": "Day", "week": "Week", "month": "Month"}

// percent is a share as people read it: a tenth below 10 %, whole above.
func percent(p float64) string {
	if p > 0 && p < 10 {
		return fmt.Sprintf("%.1f%%", p)
	}
	return fmt.Sprintf("%.0f%%", p)
}

// contextUse is how full the model's window is: faint, orange from 80%,
// red from 95%; nothing while the size is unknown. A phone shows only the
// percentage.
func contextUse(c *ui.Context, p *nui.Page, a client.Agent) {
	if a.ContextSize <= 0 {
		return
	}
	k := nui.Tok(c)
	pct := float32(a.ContextUsed) * 100 / float32(a.ContextSize)
	col := k.Text3
	bar := k.Accent
	switch {
	case pct >= 95:
		col, bar = k.Red, k.Red
	case pct >= 80:
		col, bar = k.Orange, k.Orange
	}
	label := fmt.Sprintf("%.0f%%", pct)
	if !p.Phone {
		label = nui.T("Context") + " " + label
	}
	tip := contextTip(a)
	ui.Row(c).Gap(6).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, label).FontSize(nui.FSXs).TextColor(col).SingleLine()
		if !p.Phone {
			kit.Fill(ui.Box(c).Width(40).Height(3), k.Track, 2).Clip().Children(func() {
				ui.Box(c).WidthPercent(max(0, min(100, pct))).FillHeight().Background(bar)
			})
		}
	}).Tooltip(tip)
}

// contextTip is the context meter's tooltip: the tokens used, and where
// Paddock compacts when it does that itself (the agent has no threshold of
// its own).
func contextTip(a client.Agent) string {
	tip := nui.T("{0} of {1} tokens of context used", nui.TokensText(a.ContextUsed), nui.TokensText(a.ContextSize))
	if n := a.AutoCompact.Percent(a.ContextSize); n > 0 {
		tip += "\n" + nui.T("Compacts at {0}%", n)
	}
	return tip
}

// nameView is the agent's name; a double click renames it.
func nameView(c *ui.Context, p *nui.Page, st *state, a client.Agent, full bool) {
	k := nui.Tok(c)
	if st.head.renaming {
		in := ui.TextInput(c, &st.head.name).Width(180).FontSize(15).FontWeight(600).AutoFocus().MaxLength(32).Label(nui.T("Rename"))
		done := func(save bool) {
			st.head.renaming = false
			name := strings.TrimSpace(st.head.name)
			if !save || name == "" || name == a.Name {
				return
			}
			id := a.ID
			p.App.Do(func(ctx context.Context, s client.Source) error {
				r, ok := s.(client.SessionAPI)
				if !ok {
					return client.ErrUnsupported
				}
				return r.Rename(ctx, id, name)
			}, func() { p.App.Reload("session:" + id) })
		}
		in.OnTextKey(func(tk ui.TextKey) bool {
			if tk.Key == ui.KeyEscape {
				st.head.renaming = false
				return true
			}
			return false
		})
		if in.Submitted() {
			done(true)
		}
		return
	}
	// A lead's team is its task line, under the name (taskText): the name
	// does not say it again, in a row of columns either.
	name := nui.RoleName(a)
	t := ui.Text(c, nui.MidTrunc(name, 40)).FontSize(15).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
	if full {
		t.Tooltip(nui.T("Double-click to rename"))
		if t.DoubleClicked() {
			st.head.renaming, st.head.name = true, a.Name
		}
	}
}

// forkBranches are the conversations of this one's forks, the first it
// came from, and which of them this is; fewer than two: none.
func forkBranches(d *client.SessionDetail, w *client.Workspace) ([]client.Agent, int) {
	if w == nil {
		return nil, 0
	}
	origin := d.Agent.Origin
	if origin == "" {
		origin = d.Agent.ID
	}
	first, ok := findAgent(w.Agents, origin)
	if !ok {
		first = d.Agent
	}
	list := []client.Agent{first}
	for _, a := range w.Agents {
		if a.Origin == origin {
			list = append(list, a)
		}
	}
	if len(list) < 2 {
		return nil, 0
	}
	i := 0
	for j, a := range list {
		if a.ID == d.Agent.ID {
			i = j
		}
	}
	return list, i
}

// branchesItem is "Branch 1/3" in the ⋯'s Conversation group when this
// conversation has forks (or is one): a submenu of them, this one checked.
// It was arrows in the header, which keeps only its four buttons.
func branchesItem(m *ui.Menu, p *nui.Page, d *client.SessionDetail, w *client.Workspace) {
	list, i := forkBranches(d, w)
	if len(list) == 0 {
		return
	}
	label := nui.T("Branch {0}/{1}", i+1, len(list))
	nui.MenuLine(m.Submenu(label, func(m *ui.Menu) {
		for j, a := range list {
			if m.Item(nui.RoleName(a)).ID("branch-"+a.ID).Radio(j == i).Chosen() && j != i {
				p.Replace("/session/" + a.ID)
			}
		}
	}), "fork", label, "")
}

func setView(p *nui.Page, id, view, was string, term nui.Terminals) {
	p.App.Do(func(ctx context.Context, s client.Source) error {
		if v, ok := s.(client.SessionAPI); ok && view != was {
			if err := v.SetView(ctx, id, view); err != nil {
				return err
			}
		}
		if view == "terminal" {
			return term.OpenTerminal(id)
		}
		return nil
	}, nil)
}

// opsMenu is the header's ⋯ (SPEC §4, PLAN-整修 (git history) 3.1), in groups:
// View (a narrow column's header buttons), Conversation (find, rename,
// export, deliverables, undo), Team (add an agent or an advisor, what to
// do when it finishes), Codex (review and goal, a Codex conversation's
// only), End (stop the turn, sleep, stop the team, archive, delete) and
// More (fork, split, merge into the lead, the terminal). Handing off to
// another program is the composer's seat picker; compacting is the
// context bar's at 80% (compact.go); folding finished turns is a setting.
func opsMenu(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	b := nui.IconBtn(c, "more", nui.T("More"), 18)
	b.PopoverMenuButton(func(m *ui.Menu) {
		opsItems(m, c, p, st, d, w)
	}, nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}))
}

// codexGroup reports whether the ⋯ has the Codex group: Codex's review
// and goal, in a Codex conversation only (SPEC §4).
func codexGroup(p *nui.Page, d *client.SessionDetail, w *client.Workspace) bool {
	return d.Agent.Program == "codex" && nui.Can(w, "full") && (canReview(p, d) || canGoal(d))
}

// opsItems are the ⋯'s items (opsMenu).
func opsItems(m *ui.Menu, c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	a := d.Agent
	svc := c.Services()
	item := func(label, icon, tip string) *ui.MenuItem {
		it := nui.MenuLine(m.Item(label), icon, label, "")
		if tip != "" {
			it.Tooltip(tip)
		}
		return it
	}

	if st.head.narrow {
		// The header's buttons, in a column too narrow for them.
		nui.MenuGroup(m, "view", nui.T("View"), true)
		changes := nui.T("Changes")
		if n := len(d.Files); n > 0 {
			changes += fmt.Sprintf(" · %d", n)
		}
		if !p.Phone && nui.MenuLine(m.Item(changes).Checked(pageStateOf(p.App).side), "sidebar.right", changes, "").Chosen() {
			toggleChanges(p.App)
		}
		if nui.MenuLine(m.Item(nui.T("Side question")).Checked(st.btw.open), "bubble", nui.T("Side question"), "").Chosen() {
			if st.btw.open {
				st.btw.open = false
			} else {
				openSide(st)
			}
		}
		if len(d.Tasks) > 0 {
			bg := nui.T("Background") + fmt.Sprintf(" · %d", len(d.Tasks))
			if nui.MenuLine(m.Item(bg).Checked(st.bg.open), "terminal", bg, "").Chosen() {
				st.bg.open = !st.bg.open
			}
		}
	}

	nui.MenuGroup(m, "conversation", nui.T("Conversation"), !st.head.narrow)
	if item(nui.T("Find in conversation"), "search", "").Chosen() {
		st.phoneTab = "chat"
		openFind(st)
	}
	if item(nui.T("Rename…"), "rename", "").Chosen() {
		st.head.renaming, st.head.name = true, a.Name
	}
	nui.MenuLine(m.Submenu(nui.T("Export…"), func(m *ui.Menu) {
		if m.Item(nui.T("Copy as Markdown")).Chosen() {
			exportMarkdown(p, a.ID, a.Name, svc, nil)
		}
		if fs, ok := p.App.Backend().(nui.FileSaver); ok {
			if m.Item(nui.T("Save as a Markdown file…")).Chosen() {
				exportMarkdown(p, a.ID, a.Name, svc, fs)
			}
		}
	}), "export", nui.T("Export…"), "")
	if item(nui.T("Deliverables"), "photo.on.rectangle", "").Chosen() {
		p.Go("/deliverables?session=" + a.ID)
	}
	if item(nui.T("Undo last turn"), "arrow.uturn.backward", "").Chosen() {
		ask(st, nui.T("Undo the last turn? Files go back too. The undone part is kept as a branch."), nui.T("Undo last turn"), func() {
			p.App.Do(func(ctx context.Context, s client.Source) error {
				t, err := teamOps(s)
				if err != nil {
					return err
				}
				return t.Rewind(ctx, a.ID)
			}, func() { p.App.Reload("session:" + a.ID) })
		})
	}
	branchesItem(m, p, d, w)

	nui.MenuGroup(m, "team", nui.T("Team"), false)
	if item(nui.T("Add an agent…"), "new", nui.T("It works alongside, then reports back")).Chosen() {
		nui.AddAgentUnder(p.App, a.ID) // the "＋ New" menu, under it
	}
	if canAddAdvisor(p, d, w) {
		if item(nui.T("Add an advisor…"), "plus", nui.T("A strong model the team's agents can consult")).Chosen() {
			addAdvisor(p, d, w)
		}
	}
	if p.App.CanMoreVersions(w, a) {
		p.App.MoreVersionsMenu(m, a) // its task done again by others, each in its own worktree
	}
	if !p.Phone && a.Role != client.RoleSubagent && item(nui.T("When done, automatically…"), "bolt", nui.T("Hand its work on, or start other work")).Chosen() {
		nui.EditRule(p.App, client.AutoRule{When: client.AutoWhen{Kind: client.WhenDone, Place: a.ID}, What: client.AutoWhat{Do: client.DoHandoff}})
	}

	if codexGroup(p, d, w) {
		nui.MenuGroup(m, "codex", "Codex", false)
		codexMenu(m, p, st, d, w) // background.go: review (review.go), goal
	}

	if a.Role != client.RoleSubagent || len(d.Team) > 1 {
		nui.MenuGroup(m, "close", nui.T("End"), false)
	}
	if a.Role != client.RoleSubagent {
		// The close items, as the sidebar's and the Graph's menus have
		// them (nui/closeitems.go); then the whole team.
		p.App.CloseItems(m, nui.NodeOfAgent(w, a), true)
	}
	if len(d.Team) > 1 {
		if nui.MenuLine(m.Item(nui.T("Stop the whole team")).Danger(), "stop", nui.T("Stop the whole team"), "").Chosen() {
			ask(st, nui.T("Stop every agent of this task?"), nui.T("Stop"), func() {
				p.App.Do(func(ctx context.Context, s client.Source) error {
					t, err := teamOps(s)
					if err != nil {
						return err
					}
					return t.StopTask(ctx, d.Task.ID)
				}, nil)
			})
		}
	}

	nui.MenuGroup(m, "more", nui.T("More"), false)
	moreItems(m, p, st, d, w)
	closeColumnItem(m, p, st)
}

// moreItems are the ⋯'s "More" group: fork, split, merge into the lead
// (with the team's auto-merge, for its lead), the terminal, the
// browser where the agent has one, and its worktree folder (archive,
// delete, pin).
func moreItems(m *ui.Menu, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	a := d.Agent
	full := nui.Can(w, "full")
	item := func(label, icon, tip string) *ui.MenuItem {
		it := nui.MenuLine(m.Item(label), icon, label, "")
		if tip != "" {
			it.Tooltip(tip)
		}
		return it
	}
	if item(nui.T("Fork…"), "fork", nui.T("A new conversation with its own copy of the files")).Chosen() {
		openFork(st, d) // fork.go
	}
	if !p.Phone {
		it := item(nui.T("Split into lines…"), "split", nui.T("Give each line of work to a suitable agent"))
		if full {
			it.Shortcut(ui.Cmd|ui.Shift, ui.KeyS)
		}
		if it.Chosen() {
			openSplit(st, selectionOf(st, d), "")
		}
	}
	mergeItem(m, p, d, w)
	if !p.Phone {
		terminalItem(m, p, a)
	}
	if a.Browser != "" {
		browserItem(m, p, a)
	}
	worktreeItems(m, p, st, d, w) // worktree.go: archive, delete, pin its folder
}

// mergeItem is "Merge into lead", one line: a member's merges its work
// into the lead's; a team lead's is the team's auto-merge (whether its
// members' work merges into it by itself), a submenu (automerge.go).
func mergeItem(m *ui.Menu, p *nui.Page, d *client.SessionDetail, w *client.Workspace) {
	a := d.Agent
	label := nui.T("Merge into lead")
	if lead := d.Task.Lead; lead != "" && lead != a.ID {
		if nui.MenuLine(m.Item(label), "rejoin", label, "").Tooltip(nui.T("The lead compares and merges")).Chosen() {
			goTo(p, func(ctx context.Context, s client.Source) (string, error) {
				t, err := teamOps(s)
				if err != nil {
					return "", err
				}
				_, err = t.Merge(ctx, d.Task.ID, []string{a.ID, lead})
				return "", err
			})
		}
	} else if nui.Can(w, "full") && a.Role == client.RoleLead && len(d.Team) > 1 {
		autoMergeItem(m, p, d, label)
	}
}

// terminalItem is "Open terminal", one line: the agent's own interface in
// the terminal panel under the page; where it has none, a shell in its
// folder there. While the agent's interface has the conversation, the
// way back is the line after it (the header has no switch).
func terminalItem(m *ui.Menu, p *nui.Page, a client.Agent) {
	term, hasTerm := p.App.Backend().(nui.Terminals)
	sh, hasShell := p.App.Backend().(nui.SessionShells)
	label := nui.T("Open terminal")
	switch {
	case hasTerm && !bare(a):
		if nui.MenuLine(m.Item(label), "terminal", label, "").Tooltip(nui.T("The agent's own interface, in the panel under the page")).Chosen() {
			was := "conversation"
			if a.View == client.ViewTerminal {
				was = "terminal"
			}
			setView(p, a.ID, "terminal", was, term)
		}
	case hasShell:
		if nui.MenuLine(m.Item(label), "terminal", label, "").Tooltip(nui.T("A shell in its folder, in the panel under the page")).Chosen() {
			if err := sh.OpenShell(a.ID); err != nil {
				p.App.Toast(nui.ErrText(err))
			}
		}
	}
	if a.View == client.ViewTerminal && !bare(a) {
		back := nui.T("Back to the conversation view")
		if nui.MenuLine(m.Item(back), "bubble", back, "").Tooltip(nui.T("It is in its terminal now")).Chosen() {
			setView(p, a.ID, "conversation", "terminal", nil) // the terminal is not needed to leave it
		}
	}
}

// closeColumnItem is a column's "Close this column", in its header's ⋯
// while more than one is open (⌘W closes the focused one).
func closeColumnItem(m *ui.Menu, p *nui.Page, st *state) {
	if st.head.col == "" {
		return
	}
	m.Separator()
	label := nui.T("Close this column")
	if nui.MenuLine(m.Item(label), "xmark", label, "").Tooltip(nui.T("The conversation goes on · ⌘W")).Chosen() {
		closeColumnOf(p.App, st.id)
	}
}

// exportMarkdown copies the conversation as Markdown, or saves it to a
// file the person chooses when fs is given.
func exportMarkdown(p *nui.Page, id, name string, svc ui.Services, fs nui.FileSaver) {
	var text, saved string
	p.App.Do(func(ctx context.Context, s client.Source) error {
		cv, ok := s.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		r, err := cv.Export(ctx, id, "markdown", false)
		if err != nil {
			return err
		}
		text = r.Text
		if fs != nil {
			file := strings.TrimSpace(name)
			if file == "" {
				file = "conversation"
			}
			saved, err = fs.SaveFile(file+".md", []byte(text))
		}
		return err
	}, func() {
		switch {
		case fs == nil:
			svc.WriteClipboard(text)
			p.App.Toast(nui.T("Copied"))
		case saved != "":
			p.App.Toast(nui.T("Saved to {0}", saved))
		}
	})
}

// confirmView asks before an action (the web's confirm()).
func confirmView(c *ui.Context, st *state, cf *confirmAsk) {
	k := nui.Tok(c)
	nui.GuardDialog(c, &cf.open, nil, func(backdrop, panel ui.Element, _ *bool) {
		backdrop.Background(k.Scrim)
		kit.DialogPanel(c, panel.Width(400).Padding(20).Gap(16), nui.RCard)
		panel.Children(func() {
			ui.Text(c, cf.text).TextColor(k.Text)
			ui.Row(c).Gap(8).Justify(ui.End).Children(func() {
				if nui.Btn(c, nui.T("Cancel"), "", nui.BtnDefault, nui.BtnMd).Clicked() {
					cf.open = false
				}
				if nui.Btn(c, cf.ok, "", nui.BtnPrimary, nui.BtnMd).Clicked() {
					cf.open = false
					cf.run()
				}
			})
		})
	})
	if !cf.open {
		st.head.confirm = nil
	}
}

// leadTeam is the title of the team a leads; "" when a is no lead.
func leadTeam(w *client.Workspace, a client.Agent) string {
	if w == nil || a.Role != client.RoleLead {
		return ""
	}
	for _, t := range w.Tasks {
		if t.ID == a.TaskID {
			return t.Title
		}
	}
	return ""
}

// colLineH is the project line's height over the name in a row of columns;
// colTaskH the task line's, kept where an agent has no task.
const (
	colLineH = 14
	colTaskH = 16
	// metaH the meta line's on a computer: the Compact now button's height.
	metaH = 18
)

// projectName is the name of the project the agent works in; "" when it
// has none.
func projectName(w *client.Workspace, a client.Agent) string {
	if w == nil {
		return ""
	}
	id := nui.ProjectOf(w, a)
	for _, pr := range w.Projects {
		if pr.ID == id && id != "" {
			return pr.Name
		}
	}
	return ""
}
