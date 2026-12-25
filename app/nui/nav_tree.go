package nui

import (
	"maps"
	"slices"
	"strings"
	"time"

	"paddock/app/client"
)

// ProjectOf is the project an agent works in, through its task.
func ProjectOf(w *client.Workspace, ag client.Agent) string {
	for _, t := range w.Tasks {
		if t.ID == ag.TaskID {
			return t.ProjectID
		}
	}
	return ""
}

// pendingFor is how many items the agent has waiting for the person
// (Agent.Waiting: the snapshot's, client/states.go).
func pendingFor(w *client.Workspace, id string) int {
	for _, x := range w.Agents {
		if x.ID == id {
			return x.Waiting
		}
	}
	return 0
}

// agentTree is the sidebar's tree of a workspace's agents. A conversation
// handed off is the history of the one that took it over (that one's
// first line opens it), not a row; what hung under it hangs where it did.
// The teammates a team was set up with and its lead has not started yet
// stand under the lead (planned, dimmed).
type agentTree struct {
	byID   map[string]client.Agent
	agents []client.Agent // the rows, history aside
	kids   map[string][]client.Agent
}

// treeMemo is the agent tree of the last workspace: the tree, the crumbs
// and their lists read it, and it is the same until another is read.
type treeMemo struct {
	w *client.Workspace
	t *agentTree
}

// agentTree is newAgentTree(w), built once for each workspace read.
func (a *App) agentTree(w *client.Workspace) *agentTree {
	if m := &a.nav.tree; m.t == nil || m.w != w {
		*m = treeMemo{w: w, t: newAgentTree(w)}
	}
	return a.nav.tree.t
}

func newAgentTree(w *client.Workspace) *agentTree {
	t := &agentTree{byID: map[string]client.Agent{}, kids: map[string][]client.Agent{}}
	for _, ag := range w.Agents {
		t.byID[ag.ID] = ag
		// The Secretary Bot is the tree's own first row (secretaryRow), not
		// a team of a project.
		if !IsHistory(ag) && ag.Role != client.RoleSecretary {
			t.agents = append(t.agents, ag)
		}
	}
	for _, ag := range append(slices.Clone(t.agents), client.PlannedAgents(w)...) {
		if p := t.up(ag); p != "" && p != ag.ID {
			t.kids[p] = append(t.kids[p], ag)
		}
	}
	return t
}

// up is the row ag stands under ("" for a team's root).
func (t *agentTree) up(ag client.Agent) string {
	p := parentOf(ag)
	for i := 0; i < 20; i++ {
		x, ok := t.byID[p]
		if !ok || !IsHistory(x) {
			break
		}
		p = parentOf(x)
	}
	return p
}

// rowOrder is where a row of the tree sorts: its class (something needs
// the person, at work, the rest) and the time it was placed at.
type rowOrder struct {
	class int
	at    time.Time
}

// placed is a row's place. A row is placed anew only when its class
// changes, and not while the pointer is over the tree: work going on,
// which moves its time, does not move it, and no row jumps from under
// the pointer.
func (a *App) placed(key string, class int, at time.Time) rowOrder {
	o, ok := a.nav.order[key]
	if !ok || (o.class != class && !a.nav.overTree.Get()) {
		o = rowOrder{class, at}
		a.nav.order[key] = o
	}
	return o
}

// rowWords are what the filter looks in for an agent's row: its name, its
// task's title, its program and its state.
func (a *App) rowWords(w *client.Workspace, ag client.Agent) string {
	words := []string{RoleName(ag), ag.ProgramName, StatusText(ag.Status), string(ag.Status)}
	for _, t := range w.Tasks {
		if t.ID == ag.TaskID && t.Lead == ag.ID {
			words = append(words, t.Title)
		}
	}
	if n := pendingFor(w, ag.ID); n > 0 {
		words = append(words, StatusText(client.StatusWaiting), T("Awaiting approval · {0}", n))
	}
	return strings.Join(words, " ")
}

// needsYou are the conversations the inbox has waiting on the person or
// failed: the sidebar counts what waits as the Conversations page's inbox
// does (hand-off history and sub-agents aside, marked read aside).
func (a *App) needsYou() map[string]bool {
	m := map[string]bool{}
	for _, it := range a.Inbox() {
		if it.Urgent() || it.Reason == client.InboxError {
			m[it.SessionID] = true
		}
	}
	return m
}

// InProgram is a sub-agent the agent's program runs itself (Claude Code's
// Task, Codex's spawned agents): its conversation is read from its
// parent's program (OpenAgent), read-only.
func InProgram(ag client.Agent) bool { return ag.Role == client.RoleSubagent && ag.ParentID != "" }

// OpenAgent opens ag's conversation for a click (⌘-click: beside the one
// shown). An in-program sub-agent's opens as OpenAgent opens it.
func (a *App) OpenAgent(ag client.Agent) {
	if InProgram(ag) {
		OpenAgent(a, ag, CmdClick())
		return
	}
	if !Beside(a, ag.ID) {
		a.Go("/session/" + ag.ID)
	}
}

// seekSub asks parent's conversation to show sub's card; it returns parent.
func (a *App) seekSub(parent, sub string) string {
	m := maps.Clone(a.subSeek.Peek())
	if m == nil {
		m = map[string]string{}
	}
	m[parent] = sub
	a.subSeek.Set(m)
	return parent
}

// SubSeek is the in-program sub-agent whose card the conversation of
// parent is to show, "" for none: OpenAgent asked for it. Followed; the
// conversation shows it once and says so with SubSeekDone.
func (a *App) SubSeek(parent string) string { return a.subSeek.Get()[parent] }

func (a *App) SubSeekDone(parent string) {
	m := maps.Clone(a.subSeek.Peek())
	delete(m, parent)
	a.subSeek.Set(m)
}

// IsHistory is a conversation that handed its work to another: the
// history of the one that took it over, not a row of a tree.
func IsHistory(a client.Agent) bool { return a.Role == client.RoleHistory || a.HandedTo != "" }

func parentOf(ag client.Agent) string {
	if ag.ParentID != "" {
		return ag.ParentID
	}
	return ag.Origin
}

func hasProject(ps []client.Project, id string) bool {
	for _, p := range ps {
		if p.ID == id {
			return true
		}
	}
	return false
}
