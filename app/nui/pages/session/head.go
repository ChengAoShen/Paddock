package session

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/pages/addagent"
	"paddock/app/nui/pages/rules"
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

// header is the session's header in its panel (session.tsx SessHead): the
// agent's name (double-click renames), its state, its program, machine,
// branch and tokens, the branches where the conversation forks, the
// conversation/terminal switch, Split, Changes and the operations menu.
func header(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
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
	if st.head.col == "focused" {
		hd.Background(k.AccentSoft.Alpha(.6)) // the focused column, quietly
	}
	full := nui.Can(w, "full")
	hd.Children(func() {
		if isSecretary(a) {
			nui.SecretaryAvatar(c, 28) // Paddock's mark, not its program's (secretary.go)
		} else {
			nui.Mark(c, a.Icon, a.ProgramName, 28)
		}
		col := ui.Column(c).Gap(2).MinWidth(0).Shrink(1)
		col.Children(func() {
			ui.Row(c).Gap(8).MinWidth(0).Children(func() {
				nameView(c, p, st, a, full)
				if w != nil {
					nui.StatePill(c, a, w)
				}
				if a.Browser == client.BrowserOn {
					nui.Pill(c, nui.T("Browser"), nui.ToneGray).Tooltip(nui.T("The browser's tools are added to this conversation"))
				}

			})
			if width >= 560 || p.Phone { // two columns of a 1440 window (592) keep it

				meta(c, p, st, d, w, width)
			}
		})
		sp := ui.Spacer(c)
		if cb, sb := col.LayoutBounds(), sp.LayoutBounds(); cb.W > 0 {
			st.head.metaRoom = cb.W + sb.W
		}
		if w != nil && width >= 600 {
			headBranches(c, p, d, w)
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
		if term, ok := p.App.Backend().(nui.Terminals); ok && !p.Phone && width >= 600 && !sec {
			view := "conversation"
			if a.View == client.ViewTerminal {
				view = "terminal"
			}
			was := view
			if nui.Seg(c, &view, nui.Opts("conversation", nui.T("Conversation"), "terminal", nui.T("Terminal"))).Changed() && full {
				st.comp.err = ""
				setView(p, a.ID, view, was, term)
			}
		}
		// Split has a button where the header has the room for a word on
		// it; narrower, it is a line of the ⋯ menu (an icon alone said
		// nothing, and crowded the name).
		if full && st.selShown {
			splitChip(c, st, d)
		} else if full && !p.Phone && width >= 760 && !sec {
			if nui.Btn(c, nui.T("Split"), "split", nui.BtnDefault, nui.BtnSm).Tooltip(nui.T("Split into lines of work · ⌘⇧S")).Clicked() {
				openSplit(st, selectionOf(st, d), "")
			}
		}
		if !narrow {
			bgChip(c, p, st, d, width) // background.go
		}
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

// splitChip is "Split out" while text of the conversation is selected: in
// the header, where Split is, so that it never lies over the messages.
func splitChip(c *ui.Context, st *state, d *client.SessionDetail) {
	k := nui.Tok(c)
	b := nui.Glass(c, ui.ButtonBase(c)).Height(28).Padding(0, 12).Gap(6).Radius(14).Shrink(0).
		Label(nui.T("Split out")).TextColor(k.Text).Tooltip(nui.T("Split the selection into lines of work · ⌘⇧S"))
	b.Children(func() {
		nui.Icon(c, "split", 13)
		ui.Text(c, nui.T("Split out")).FontSize(nui.FSSm).FontWeight(500).SingleLine()
		if n := len(st.selItems); n > 0 {
			nui.Faint(c, nui.T("{0} msgs", n)).SingleLine()
		}
	})
	if b.Clicked() {
		openSplit(st, selectionOf(st, d), "")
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
	if d.Masked > 0 && width >= 520 { // privacy masking kept secrets from the vendor
		parts = append(parts, nui.T("{0} masked", d.Masked))
	}
	if a.Branch != "" && width >= 880 {
		parts = append(parts, a.Branch)
	}
	if width >= 760 && a.TokensIn+a.TokensOut > 0 {
		parts = append(parts, nui.TokensText(a.TokensIn+a.TokensOut)+" tokens")
	}
	if d.Account != "" && width >= 880 {
		parts = append(parts, d.Account)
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
	showRoute := a.Role != client.RoleSubagent
	// A phone's row has its buttons beside the name: there too the words
	// are whole or left out.
	fit, whole := st.head.metaRoom > 0 && (width >= 520 || p.Phone), true
	if fit {
		budget := st.head.metaRoom - st.head.ctxW - 8
		if showRoute {
			budget -= textW(nui.RouteLabel(a)) + 8
		}
		parts = fitParts(parts, budget, textW)
		whole = textW(parts[0]) <= budget
	}
	where := machine
	if here {
		where += " · " + nui.T("This machine")
	}
	tip := where + " · " + usageTip(a) + poolTip(d.PoolUse)
	if d.Masked > 0 {
		tip += "\n" + nui.T("{0} secrets went to the vendor as placeholders (Settings › Privacy)", d.Masked)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).MinWidth(0).Children(func() {
		if !fit || whole {
			info := ui.Text(c, strings.Join(parts, " · ")).FontSize(nui.FSXs).TextColor(k.Text3).SingleLine().Tooltip(tip)
			if width < 520 || fit {
				info.Shrink(0) // whole: what does not fit is left out above
			}
		}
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

// usageTip is the agent's usage in full: input (and how much of it the
// cache gave), output, cost, turns.
func usageTip(a client.Agent) string {
	in := nui.TokensText(a.TokensIn) + " " + nui.T("Input")
	if a.TokensCached > 0 {
		in += " (" + nui.T("{0} cached", nui.TokensText(a.TokensCached)) + ")"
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
			ui.Box(c).Width(40).Height(3).Radius(2).Background(k.Track).Clip().Children(func() {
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
	name := nui.RoleName(a)
	if team := leadTeam(p.Workspace(), a); st.head.col != "" && team != "" {
		// In a row of columns every lead read "Lead": its team says which
		// conversation it is (the breadcrumb names only the focused one).
		name += " · " + team
	}
	t := ui.Text(c, nui.MidTrunc(name, 40)).FontSize(15).FontWeight(600).TextColor(k.Text).SingleLine().Shrink(1)
	if full {
		t.Tooltip(nui.T("Double-click to rename"))
		if t.DoubleClicked() {
			st.head.renaming, st.head.name = true, a.Name
		}
	}
}

// headBranches is "Branch 1/3" when this conversation has forks (or is
// one); the arrows move between them.
func headBranches(c *ui.Context, p *nui.Page, d *client.SessionDetail, w *client.Workspace) {
	k := nui.Tok(c)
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
		return
	}
	i := 0
	var names []string
	for j, a := range list {
		if a.ID == d.Agent.ID {
			i = j
		}
		names = append(names, nui.RoleName(a))
	}
	goTo := func(j int) { p.Replace("/session/" + list[(j+len(list))%len(list)].ID) }
	ui.Row(c).Gap(2).Shrink(0).TextColor(k.Text2).Tooltip(strings.Join(names, " · ")).Label(nui.T("Branches")).Children(func() {
		if nui.IconBtn(c, "chevron.left", nui.T("Previous branch"), 14).Clicked() {
			goTo(i - 1)
		}
		ui.Text(c, nui.T("Branch {0}/{1}", i+1, len(list))).FontSize(nui.FSSm).TextColor(k.Text2)
		if nui.IconBtn(c, "chevron.right", nui.T("Next branch"), 14).Clicked() {
			goTo(i + 1)
		}
	})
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

// opsMenu is the header's ⋯: fork (with another program or model, as
// chosen in its dialog), undo the last turn, merge into the lead, compact
// now, review and the goal, rename, export, the terminal, stop the team.
// Handing off to another program is the composer's seat picker.
func opsMenu(c *ui.Context, p *nui.Page, st *state, d *client.SessionDetail, w *client.Workspace) {
	a := d.Agent
	svc := c.Services()
	b := nui.IconBtn(c, "more", nui.T("More"), 18)
	b.PopoverMenuButton(func(m *ui.Menu) {
		full := nui.Can(w, "full")
		item := func(label, icon, sub string) *ui.MenuItem {
			return nui.MenuLine(m.Item(label), icon, label, sub)
		}
		sub := func(label, icon string, build func(m *ui.Menu)) {
			nui.MenuLine(m.Submenu(label, build), icon, label, "")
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
		fold := !p.App.Settings().TurnsOpen
		if m.Item(nui.T("Fold finished turns")).Checked(fold).Tooltip(nui.T("A finished turn shows its answer; its work opens with a click")).Chosen() {
			p.App.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = fold })
		}
		if item(nui.T("Rename…"), "rename", "").Chosen() {
			st.head.renaming, st.head.name = true, a.Name
		}
		sub(nui.T("Export…"), "export", func(m *ui.Menu) {
			if m.Item(nui.T("Copy as Markdown")).Chosen() {
				exportMarkdown(p, a.ID, a.Name, svc, nil)
			}
			if fs, ok := p.App.Backend().(nui.FileSaver); ok {
				if m.Item(nui.T("Save as a Markdown file…")).Chosen() {
					exportMarkdown(p, a.ID, a.Name, svc, fs)
				}
			}
		})
		if item(nui.T("Copy this conversation's diagnostics…"), "wrench", nui.T("For a problem report: kinds and times, no contents")).Chosen() {
			p.Go("/settings?diagnose=" + a.ID) // settings/diagnose.go
		}
		if item(nui.T("Deliverables"), "photo.on.rectangle", "").Chosen() {
			p.Go("/deliverables?session=" + a.ID)
		}
		if a.Browser != "" {
			browserItem(m, p, a)
		}
		if full {
			ok, why := canCompact(d)
			if item(nui.T("Compact now"), "collapse", nui.T("Summarize to free up context")).Disabled(!ok).Tooltip(why).Chosen() && ok {
				compactNow(p, d)
			}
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

		nui.MenuGroup(m, "branch", nui.T("Branch out"), false)
		if item(nui.T("Fork…"), "fork", nui.T("A new conversation with its own copy of the files")).Chosen() {
			openFork(st, d) // fork.go
		}
		if !p.Phone {
			it := item(nui.T("Split into lines…"), "split", "").Tooltip(nui.T("Give each line of work to a suitable agent"))
			if full {
				it.Shortcut(ui.Cmd|ui.Shift, ui.KeyS)
			}
			if it.Chosen() {
				openSplit(st, selectionOf(st, d), "")
			}
		}
		if item(nui.T("Add an agent…"), "new", nui.T("It works alongside, then reports back")).Chosen() {
			addagent.Open(p.App, w, a.ID)
		}
		if canAddAdvisor(p, d, w) {
			if item(nui.T("Add an advisor…"), "plus", nui.T("A strong model the team's agents can consult")).Chosen() {
				addAdvisor(p, d, w)
			}
		}

		lead := d.Task.Lead
		merge := lead != "" && lead != a.ID
		askAdv := canAskAdvisor(p, d, w)
		if merge || askAdv || full && (a.Role == client.RoleLead && len(d.Team) > 1 || canReview(p, d) || canGoal(d)) {
			nui.MenuGroup(m, "team", nui.T("Team"), false)
		}
		if askAdv {
			if item(nui.T("Ask the advisor…"), "bubble", nui.T("Its answer shows in this conversation")).Chosen() {
				openAskAdvisor(st)
			}
		}
		if merge {
			if item(nui.T("Merge into lead"), "rejoin", nui.T("The lead compares and merges")).Chosen() {
				goTo(p, func(ctx context.Context, s client.Source) (string, error) {
					t, err := teamOps(s)
					if err != nil {
						return "", err
					}
					_, err = t.Merge(ctx, d.Task.ID, []string{a.ID, lead})
					return "", err
				})
			}
		}
		if full && a.Role == client.RoleLead && len(d.Team) > 1 {
			autoMergeItem(m, p, d) // automerge.go
		}
		if full {
			codexMenu(m, p, st, d, w) // background.go: review (review.go), goal
		}
		if !p.Phone && a.Role != client.RoleSubagent && item(nui.T("New rule for when it finishes…"), "bolt", nui.T("Hand its work on, or start other work")).Chosen() {
			rules.Edit(p.App, client.AutoRule{When: client.AutoWhen{Kind: client.WhenDone, Place: a.ID}, What: client.AutoWhat{Do: client.DoHandoff}})
			p.App.Go("/rules")
		}

		term, hasTerm := p.App.Backend().(nui.Terminals)
		sh, hasShell := p.App.Backend().(nui.SessionShells)
		if (hasTerm || hasShell) && !p.Phone {
			nui.MenuGroup(m, "terminal", nui.T("Terminal"), false)
		}
		if hasTerm && !p.Phone {
			if item(nui.T("Agent's terminal"), "cpu", "").Tooltip(nui.T("Open the agent's own interface in a terminal")).Chosen() {
				was := "conversation"
				if a.View == client.ViewTerminal {
					was = "terminal"
				}
				setView(p, a.ID, "terminal", was, term)
			}
		}
		if hasShell && !p.Phone {
			if item(nui.T("Open a shell here"), "terminal", "").Tooltip(nui.T("In this conversation's folder")).Chosen() {
				if err := sh.OpenShell(a.ID); err != nil {
					p.App.Toast(nui.ErrText(err))
				}
			}
		}

		closeColumnItem(m, p, st)
		if len(d.Team) > 1 {
			m.Separator()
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
		if a.Role != client.RoleSubagent {
			// The four close items, as the sidebar's and the Graph's menus
			// have them (nui/closeitems.go).
			m.Separator()
			p.App.CloseItems(m, nui.NodeOfAgent(w, a), true)
		}
	}, nui.MenuLook(c, ui.PopoverMenuButtonOptions{At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd}))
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
		panel.Width(400).Padding(20).Gap(16).Radius(nui.RCard).Background(k.SheetBG).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow)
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
