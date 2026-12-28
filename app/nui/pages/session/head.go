package session

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// goTo runs an operation that may return a new session, then opens it.
func goTo(p *nui.Page, fn func(ctx context.Context, src client.Source) (string, error)) {
	var id string
	p.App.Do(func(ctx context.Context, src client.Source) error {
		var err error
		id, err = fn(ctx, src)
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

// header is a computer's: the session's header in its panel (SPEC §4): the agent's name
// (double-click renames), its state and role, its task, its machine, account
// and context use; Changes · N, Side question, Background · N while there
// are background tasks, and the ⋯. The program and the model are the
// composer's (B22). In a row of columns every header has the same lines (the
// project's name on top, the task line kept even when empty), so their
// bodies start at the same height.
func (cv *convo) header() {
	if cv.kind == kindSub {
		cv.subHead() // its own conversation, read-only (subview.go)
		return
	}
	k, p := nui.Tok(), cv.p
	hd := ui.Row().Style(s.Gap(12), s.Padding(12, 16), s.MinHeight(64), s.NoShrink(true), s.Align(s.Center), s.BorderColor(k.Hairline), s.BorderWidth(0, 0, 1, 0))
	size := hd.Size()
	wider := func(w float32) *ui.Memo[bool] {
		return ui.NewMemo(func() bool { x := size.Get().Width; return x == 0 || x >= w })
	}
	words, most, meta := wider(760), wider(900), wider(560) // two columns of a 1440 window (592) keep the meta line
	// A header too narrow for its buttons (a column's)
	// keeps the name, its state and the ⋯, which holds Changes, Side
	// question and Background.
	roomy := wider(600)
	cv.narrow = ui.NewMemo(func() bool { return cv.full && !cv.bare() && !roomy.Get() })
	inCols := func() bool { return !cv.alone() }
	hd.Children(func() {
		if cv.kind == kindSecretary {
			nui.SecretaryAvatar(28) // Paddock's mark, not its program's (secretary.go)
		} else {
			ui.DynamicOn(func() [2]string { a := cv.ag.Get(); return [2]string{a.Icon, a.ProgramName} }, func(a [2]string) { nui.Mark(a[0], a[1], 28) })
		}
		ui.Column().Style(s.Gap(2), s.MinWidth(0), s.Shrink(1), s.Grow(1)).Children(func() {
			// The project's line, kept when there is none: the columns'
			// headers are the same height.
			ui.Show(inCols, func() {
				ui.Text(nui.Pick(p, func(w *client.Workspace) string { return projectName(w, cv.ag.Get()) })).Style(s.FontSize(nui.FS2xs), s.TextColor(k.Text3), s.SingleLine(true), s.Height(colLineH), s.Shrink(1), s.MinWidth(0))
			})
			ui.Row().Style(s.Gap(8), s.MinWidth(0), s.MinHeight(nameLineH), s.Align(s.Center)).Children(func() {
				cv.nameView()
				cv.statePill()
				ui.DynamicOn(func() client.Role { return cv.ag.Get().Role }, func(r client.Role) {
					if r != client.RoleLead { // its name or its team says it
						roleChip(client.Agent{Role: r})
					}
				})
				ui.Show(func() bool { return cv.ag.Get().Browser == client.BrowserOn }, func() {
					nui.Pill(nui.T("Browser"), nui.ToneGray).Tooltip(nui.T("The browser's tools are added to this conversation"))
				})
			})
			// What it was given to do, always under its name; none: its line
			// kept in a row of columns, as the others have one.
			task := nui.Pick(p, func(w *client.Workspace) string { return taskText(cv.d(), w) })
			ui.Show(func() bool { return task.Get() != "" || inCols() }, func() {
				ui.Text(func() string { return cutRunes(strings.Join(strings.Fields(task.Get()), " "), 140) }).Style(s.FontSize(nui.FSXs), s.TextColor(k.Text2), s.SingleLine(true), s.Shrink(1), s.MinWidth(0), s.When(inCols, s.Height(colTaskH))).
					Tooltip(func() string {
						if task.Get() == "" {
							return ""
						}
						return nui.T("Its task") + "\n" + task.Get()
					})
			})
			ui.Show(meta, cv.metaLine)
		})
		cv.headButtons(words, most)
	})
}

// headButtons are the header's: Changes · N, Side question, Background · N
// (only while there are background tasks) and the ⋯ (SPEC §4). The terminal
// is the ⋯'s "Open terminal", splitting its "Split into lines…" (⌘⇧S, which
// splits a selection too), the branches of a forked conversation its
// "Branch i/n".
func (cv *convo) headButtons(words, most *ui.Memo[bool]) {
	k, a := nui.Tok(), cv.app
	roomy := func() bool { return !cv.narrow.Get() }
	if !cv.bare() {
		ui.Show(roomy, func() {
			label := func() string {
				switch n := len(cv.d().Files); {
				case !words.Get():
					return ""
				case n > 0:
					return nui.T("Changes") + fmt.Sprintf(" · %d", n)
				}
				return nui.T("Changes")
			}
			nui.Btn(label, "sidebar.right", nui.BtnDefault, nui.BtnSm).Label(nui.T("Changes")).Tooltip(nui.T("Changes and checkpoints")).
				Style(s.NoShrink(true), s.When(func() bool { return sideOpen(a) }, s.Background(k.AccentSoft), s.Hover(s.Background(k.AccentSoft)))).OnClick(func() { toggleChanges(a) })
		})
		ui.Show(roomy, func() { cv.sideButton(most) }) // side.go
	}
	ui.Show(roomy, func() { cv.bgChip(words) }) // background.go: nothing without background tasks
	if cv.full {
		nui.MenuButton(nui.IconBtn("more", nui.T("More"), 18).Style(s.NoShrink(true)), cv.menu, nui.MenuEnd) // headmenu.go
	}
	// In a row of columns each has its own ✕ at the header's end: the
	// conversation goes on.
	ui.Show(func() bool { return !cv.alone() }, func() {
		nui.IconBtn("xmark", nui.T("Close this column"), 14).Key("close-col").Style(s.NoShrink(true)).Tooltip(nui.KeysText(nui.T("The conversation goes on · ⌘W"))).OnClick(cv.closeColumn)
	})
}

func (cv *convo) closeColumn() { closeColumnOf(cv.app, cv.column()) }

// column is the id the conversation's column has.
func (cv *convo) column() string { return cmp.Or(cv.st.colID, cv.id) }

// statePill is the agent's state in words.
func (cv *convo) statePill() {
	type state struct {
		a       client.Agent
		waiting bool
	}
	// What of the workspace its words go by (nui.StatePill): the words
	// themselves tell whether anything changed.
	words := nui.PickList(cv.p, func(w *client.Workspace) state {
		a := cv.ag.Get()
		if w == nil {
			return state{}
		}
		for _, ap := range w.Approvals {
			if ap.SessionID == a.ID {
				return state{a, true}
			}
		}
		return state{a, false}
	})
	coordinates := nui.Pick(cv.p, func(w *client.Workspace) bool { return coordinating(w, cv.ag.Get()) })
	ui.DynamicOnFunc(func() state { coordinates.Get(); return words.Get() }, func(state) {
		if w := ui.Untrack(cv.w); w != nil {
			nui.StatePill(ui.Untrack(cv.ag.Get), w).Style(s.NoShrink(true))
		}
	}, nil)
}

// coordinating: a lead whose teammates work.
func coordinating(w *client.Workspace, a client.Agent) bool {
	return w != nil && a.Role == client.RoleLead && slices.ContainsFunc(w.Agents, func(x client.Agent) bool {
		return x.TaskID == a.TaskID && x.Role != client.RoleLead && x.Role != client.RoleSubagent && x.Status == client.StatusRunning
	})
}

// nameView is the agent's name; a double click renames it. A lead's team is
// its task line, under the name (taskText): the name does not say it again.
func (cv *convo) nameView() {
	k, renaming := nui.Tok(), cv.st.renaming
	name := func() string { return nui.MidTrunc(nui.RoleName(cv.ag.Get()), 40) }
	ui.Show(func() bool { return renaming.Get() && cv.full }, func() {
		was := ui.Untrack(cv.ag.Get).Name
		text := ui.NewSignal(was)
		ui.TextInput(text).MaxLength(32).OnTextKey(func(tk ui.TextKey) bool {
			if tk.Key == ui.KeyEscape {
				renaming.Set(false)
				return true
			}
			return false
		}).OnSubmit(func() {
			renaming.Set(false)
			if to := strings.TrimSpace(text.Peek()); to != "" && to != was {
				cv.rename(to)
			}
		}).Style(s.Width(180), s.FontSize(15), s.FontWeight(600)).AutoFocus().Label(nui.T("Rename"))
	}, func() {
		t := ui.Text(name).Style(s.FontSize(15), s.FontWeight(600), s.TextColor(k.Text), s.SingleLine(true), s.Shrink(1), s.MinWidth(0))
		if cv.full {
			var last time.Time
			c := ui.Current()
			t.Tooltip(nui.T("Double-click to rename")).OnClick(func() {
				if now := c.Now(); now.Sub(last) < 500*time.Millisecond {
					renaming.Set(true)
				} else {
					last = now
				}
			})
		}
	})
}

func (cv *convo) rename(to string) {
	cv.session(func(ctx context.Context, api client.SessionAPI) error { return api.Rename(ctx, cv.id, to) })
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

// cutRunes is s cut to n runes, "…" where it was cut.
func cutRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// roleChip is the agent's role, grey, with what that role does and what
// the person can do with it in its tooltip (docs/INTERFACE.md 角色).
func roleChip(a client.Agent) {
	name, tip := roleInfo(a.Role)
	if name == "" {
		return
	}
	nui.Chip("", name).Label(name).Tooltip(tip)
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

// nameLineH is the name line's height, a chip beside the name or none.
const nameLineH = 23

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
