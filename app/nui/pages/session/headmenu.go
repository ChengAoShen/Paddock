package session

import (
	"cmp"
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The header's ⋯ (SPEC §4), in groups: View (a narrow column's header
// buttons), Conversation (find, rename, export, deliverables, undo, review,
// the goal), Team (add an agent or an advisor, the review when done, what to
// do when it finishes), End (stop the turn, archive, delete, stop the team)
// and, in a menu of its own, More (fork, split, merge into the lead, the
// terminal, the browser, the worktree). Handing off to another program is
// the composer's seat picker; compacting is the context bar's at 80%
// (compact.go); folding finished turns is a setting.

// menu is the ⋯'s items, by what the conversation is.
func (cv *convo) menu(m *nui.Menu) {
	switch cv.kind {
	case kindSecretary:
		cv.secretaryItems(m)
	case kindAdvisor:
		cv.findItem(m)
		cv.compactItem(m)
	default:
		cv.agentItems(m)
	}
	if !cv.p.Phone && !cv.alone() {
		m.Separator()
		m.Item(nui.T("Close this column")).Icon("xmark").Tooltip(nui.KeysText(nui.T("The conversation goes on · ⌘W"))).OnClick(cv.closeColumn)
	}
}

func (cv *convo) findItem(m *nui.Menu) {
	m.Item(nui.T("Find in conversation")).Icon("search").OnClick(func() {
		openFind(cv.st)
	})
}

func (cv *convo) compactItem(m *nui.Menu) {
	ok, why := canCompact(cv.d())
	m.Item(nui.T("Compact now")).Sub(nui.T("Summarize to free up context")).Disabled(!ok).Tooltip(why).OnClick(cv.compactNow)
}

func (cv *convo) agentItems(m *nui.Menu) {
	p, app, st, d, w := cv.p, cv.app, cv.st, cv.d(), cv.w()
	a := d.Agent
	item := func(label, icon, tip string, do func()) *nui.MenuItem {
		return m.Item(label).Icon(icon).Tooltip(tip).OnClick(do)
	}
	if cv.narrow.Get() && !p.Phone { // a phone's are phoneMenu's
		// The header's buttons, in a column too narrow for them
		changes := nui.T("Changes")
		if n := len(d.Files); n > 0 {
			changes += fmt.Sprintf(" · %d", n)
		}
		item(changes, "sidebar.right", "", func() { toggleChanges(app) }).Checked(sideOpen(app))
		item(nui.T("Side question"), "bubble", "", func() { toggleSide(st) }).Checked(st.btwOpen.Get())
		if n := runningTasks(d); n > 0 {
			item(nui.T("Background")+fmt.Sprintf(" · %d", n), "terminal", "", func() { cv.bgOpen.Set(!cv.bgOpen.Peek()) }).Checked(cv.bgOpen.Get())
		}
	}

	if cv.narrow.Get() {
		m.Separator()
	}
	cv.findItem(m)
	item(nui.T("Rename…"), "rename", "", func() { st.renaming.Set(true) })
	item(nui.T("Deliverables"), "photo.on.rectangle", "", func() { p.Go("/deliverables?session=" + a.ID) })
	m.Submenu(nui.T("Export…"), cv.exportItems).Icon("export")
	if p.Phone { // a computer's messages have Rewind to here
		item(nui.T("Undo last turn"), "arrow.uturn.backward", "", cv.undoTurn)
	}

	m.Separator()
	from := m.From()
	item(nui.T("Add an agent…"), "new", nui.T("It works alongside, then reports back"), func() { nui.AddAgentUnder(app, a.ID, from) })
	if canReview(d) {
		item(nui.T("Review…"), "eye", nui.T("By itself or another agent"), func() { cv.openReview(false) })
	}
	m.Submenu(nui.T("Team"), cv.teamItems).Icon("people")
	m.Submenu(nui.T("More"), cv.moreItems).Icon("more")

	m.Separator()
	app.KeepItems(m, nui.NodeOfAgent(w, a))
}

// teamItems are the ⋯'s "Team": who else works on it, and what follows.
func (cv *convo) teamItems(m *nui.Menu) {
	p, app, d, w := cv.p, cv.app, cv.d(), cv.w()
	a := d.Agent
	if cv.canAddAdvisor() {
		m.Item(nui.T("Add an advisor…")).Icon("plus").Tooltip(nui.T("A strong model the team's agents can consult")).OnClick(cv.addAdvisor)
	}
	if canReview(d) && a.TaskID != "" {
		label, on := ruleLabel(d, w)
		m.Item(label).Icon("loop").OnClick(func() { cv.openReview(true) }).Checked(on)
	}
	if app.CanMoreVersions(w, a) {
		app.MoreVersionsMenu(m, a) // its task done again by others, each in its own worktree
	}
	if !p.Phone {
		m.Item(nui.T("When done, automatically…")).Icon("bolt").Tooltip(nui.T("Hand its work on, or start other work")).OnClick(func() {
			nui.EditRule(app, client.AutoRule{When: client.AutoWhen{Kind: client.WhenDone, Place: a.ID}, What: client.AutoWhat{Do: client.DoHandoff}})
		})
	}
	cv.mergeItem(m)
	if len(d.Team) > 1 {
		task := d.Task.ID
		m.Separator()
		m.Item(nui.T("Stop the whole team")).Icon("stop").Danger().OnClick(func() {
			app.Ask(nui.T("Stop every agent of this task?"), nui.T("Stop"), func() {
				app.Do(func(ctx context.Context, src client.Source) error {
					t, err := teamOps(src)
					if err != nil {
						return err
					}
					return t.StopTask(ctx, task)
				}, nil)
			})
		})
	}
}

// undoTurn asks, then takes the last turn back.
func (cv *convo) undoTurn() {
	items := cv.d().Items
	last := -1
	for i, it := range items {
		if it.Kind == "user" || it.Note != nil && strings.HasPrefix(it.Note.Kind, "prompt_") {
			last = i
		}
	}
	if last < 0 {
		return
	}
	at := items[last]
	cv.app.Confirm(nui.Question{Text: nui.T("Undo the last turn? Files go back too. The undone part is kept as a branch."), OK: nui.T("Undo last turn"), Safe: true,
		Do: func() { cv.takeBack(at, false) }})
}

// moreItems are the ⋯'s "More": fork, split, merge into the lead (with the
// team's auto-merge, for its lead), the terminal, the browser where the
// agent has one, and its worktree folder (archive, delete, pin).
func (cv *convo) moreItems(m *nui.Menu) {
	d, phone := cv.d(), cv.p.Phone
	a := d.Agent
	goal := nui.T("Set a goal…")
	if d.Goal != nil {
		goal = nui.T("Edit the goal…")
	}
	m.Item(goal).Icon("result").Tooltip(nui.T("The agent keeps working toward it")).OnClick(cv.openGoal)
	cv.branchesItem(m)
	m.Item(nui.T("Fork…")).Icon("fork").Tooltip(nui.T("A new conversation with its own copy of the files")).OnClick(cv.openFork) // fork.go
	if !phone {
		m.Item(nui.T("Split into lines…")).Icon("split").Tooltip(nui.T("Give each line of work to a suitable agent")).Trailing(nui.KeysText("⇧⌘S")).
			OnClick(func() { cv.openSplit(cv.selection(), "") })
	}
	if !phone {
		cv.terminalItem(m)
	}
	if a.Browser != "" {
		cv.browserItem(m) // browser.go
	}
	cv.worktreeItems(m) // worktree.go
}

// branchesItem is "Branch 1/3" when this conversation has forks (or is one):
// a submenu of them, this one checked.
func (cv *convo) branchesItem(m *nui.Menu) {
	list, i := forkBranches(cv.d(), cv.w())
	if len(list) == 0 {
		return
	}
	m.Submenu(nui.T("Branch {0}/{1}", i+1, len(list)), func(m *nui.Menu) {
		for j, a := range list {
			m.Item(nui.RoleName(a)).ID("branch-" + a.ID).Checked(j == i).OnClick(func() {
				if j != i {
					cv.p.Replace("/session/" + a.ID)
				}
			})
		}
	}).Icon("fork")
}

// mergeItem is "Merge into lead", one line: a member's merges its work into
// the lead's; a team lead's is the team's auto-merge (whether its members'
// work merges into it by itself), a submenu (automerge.go).
func (cv *convo) mergeItem(m *nui.Menu) {
	d := cv.d()
	a, lead := d.Agent, d.Task.Lead
	switch label := nui.T("Merge into lead"); {
	case lead != "" && lead != a.ID:
		m.Item(label).Icon("rejoin").Tooltip(nui.T("The lead compares and merges")).OnClick(func() {
			cv.app.Do(func(ctx context.Context, src client.Source) error {
				t, err := teamOps(src)
				if err == nil {
					_, err = t.Merge(ctx, d.Task.ID, []string{a.ID, lead})
				}
				return err
			}, nil)
		})
	case a.Role == client.RoleLead && len(d.Team) > 1:
		cv.autoMergeItem(m, label)
	}
}

// terminalItem is "Open terminal", one line: the agent's own interface in
// the terminal panel under the page; where it has none, a shell in its
// folder there. While the agent's interface has the conversation, the way
// back is the line after it (the header has no switch).
func (cv *convo) terminalItem(m *nui.Menu) {
	a := cv.d().Agent
	term, hasTerm := cv.app.Backend().(nui.Terminals)
	sh, hasShell := cv.app.Backend().(nui.SessionShells)
	label := nui.T("Open terminal")
	switch {
	case hasTerm:
		m.Item(label).Icon("terminal").Tooltip(nui.T("The agent's own interface, in the panel under the page")).OnClick(func() { cv.setView("terminal", term) })
	case hasShell:
		m.Item(label).Icon("terminal").Tooltip(nui.T("A shell in its folder, in the panel under the page")).OnClick(func() {
			if err := sh.OpenShell(a.ID); err != nil {
				cv.app.Toast(nui.ErrText(err))
			}
		})
	}
	if a.View == client.ViewTerminal {
		m.Item(nui.T("Back to the conversation view")).Icon("bubble").Tooltip(nui.T("It is in its terminal now")).OnClick(func() { cv.setView("conversation", nil) }) // the terminal is not needed to leave it
	}
}

// setView gives the conversation to the agent's own interface in the
// terminal ("terminal") or takes it back.
func (cv *convo) setView(view string, term nui.Terminals) {
	was := "conversation"
	if cv.d().Agent.View == client.ViewTerminal {
		was = "terminal"
	}
	cv.app.Do(func(ctx context.Context, src client.Source) error {
		if v, ok := src.(client.SessionAPI); ok && view != was {
			if err := v.SetView(ctx, cv.id, view); err != nil {
				return err
			}
		}
		if view == "terminal" {
			return term.OpenTerminal(cv.id)
		}
		return nil
	}, nil)
}

// exportItems copy the conversation as Markdown, or save it to a file the
// person chooses where the app can.
func (cv *convo) exportItems(m *nui.Menu) {
	m.Item(nui.T("Copy as Markdown")).OnClick(func() { cv.exportMarkdown(nil) })
	if fs, ok := cv.app.Backend().(nui.FileSaver); ok {
		m.Item(nui.T("Save as a Markdown file…")).OnClick(func() { cv.exportMarkdown(fs) })
	}
}

func (cv *convo) exportMarkdown(fs nui.FileSaver) {
	var text, saved string
	c, name := ui.Current(), cmp.Or(strings.TrimSpace(cv.d().Agent.Name), "conversation")
	cv.app.Do(func(ctx context.Context, src client.Source) error {
		w, ok := src.(client.WorkspaceAPI)
		if !ok {
			return client.ErrUnsupported
		}
		r, err := w.Export(ctx, cv.id, "markdown", false)
		if err != nil {
			return err
		}
		text = r.Text
		if fs != nil {
			saved, err = fs.SaveFile(name+".md", []byte(text))
		}
		return err
	}, func() {
		switch {
		case fs == nil:
			c.WriteClipboard(text)
			cv.app.Toast(nui.T("Copied"))
		case saved != "":
			cv.app.Toast(nui.T("Saved to {0}", saved))
		}
	})
}
