package nui

import (
	"strings"

	"paddock/app/client"
)

// The shared pieces of the lists (treeops.tsx): a node of the agent
// forest and its menu (rename, split out, move, attach, export, archive,
// delete) with the dialogs it opens, the agent's hover card, the
// "Split out →" links, a tree's workflow badges, Modal, a search field
// and text with the query marked.

// ── Nodes ───────────────────────────────────────────────────

// TreeNode is a node of the agent forest: an agent of the workspace, or a
// row of the conversations page (archived conversations are only there).
type TreeNode struct {
	ID, Name, Title, TaskID, Project string
	Program, ProgramName, Icon       string
	Model, Device                    string
	ParentID, Origin, SplitFrom      string
	Role                             client.Role
	Status                           client.Status
	Archived                         bool
	Children                         int
	// Resumable: its agent is not running; Resume (or a message) brings it back.
	Resumable bool
	// HandedTo: the session that took its work over (HandedToName its agent):
	// it is not resumed, the successor is opened.
	HandedTo, HandedToName string
}

// HandedOffText says a conversation was handed off, and to whom.
func HandedOffText(name string) string {
	if name == "" {
		return T("Handed off")
	}
	return T("Handed off to {0}", name)
}

// NodeOfAgent is an agent as a node.
func NodeOfAgent(w *client.Workspace, ag client.Agent) TreeNode {
	n := TreeNode{ID: ag.ID, Name: ag.Name, TaskID: ag.TaskID, Program: ag.Program, ProgramName: ag.ProgramName, Icon: ag.Icon,
		Model: ag.Model, Device: ag.Device, ParentID: ag.ParentID, Origin: ag.Origin, SplitFrom: ag.SplitFrom, Role: ag.Role, Status: ag.Status}
	if w != nil {
		for _, t := range w.Tasks {
			if t.ID == ag.TaskID {
				n.Title, n.Project = t.Title, t.ProjectID
			}
		}
		n.Children = len(subtree(w.Agents, ag.ID)) - 1
	}
	n.Resumable = ag.Status == client.StatusStopped && ag.HandedTo == ""
	n.HandedTo, n.HandedToName = ag.HandedTo, ag.HandedToName
	return n
}

// NodeOfRow is a conversation row as a node.
func NodeOfRow(r client.ConversationRow) TreeNode {
	return TreeNode{ID: r.ID, Name: RowName(r), Title: r.Title, TaskID: r.TaskID, Project: r.Project, Program: r.Program,
		ProgramName: r.ProgramName, Icon: r.Icon, Model: r.Model, Device: r.Device, ParentID: r.ParentID, Origin: r.Origin,
		SplitFrom: r.SplitFrom, Role: r.Role, Archived: r.Archived, Children: r.Children, Resumable: r.Resumable, HandedTo: r.HandedTo, HandedToName: r.HandedToName}
}

func (n TreeNode) up() string {
	if n.ParentID != "" {
		return n.ParentID
	}
	return n.Origin
}

// Root tells whether the node is a tree's root.
func (n TreeNode) Root() bool { return n.up() == "" }

// NodeLabel names a node as the trees do: its tree's title at a root,
// else its name.
func NodeLabel(n TreeNode) string {
	if n.Root() && n.Title != "" {
		return n.Title
	}
	return n.Name
}

// subtree is id and the ids of every agent under it.
func subtree(agents []client.Agent, id string) []string {
	out := []string{id}
	seen := map[string]bool{id: true}
	for i := 0; i < len(out); i++ {
		for _, a := range agents {
			if a.ID != out[i] && parentOf(a) == out[i] && !seen[a.ID] {
				seen[a.ID] = true
				out = append(out, a.ID)
			}
		}
	}
	return out
}

// failText is an action's error for people: the operations a source does
// not have yet say so.
func failText(err error) string {
	if err == nil {
		return ""
	}
	if strings.Contains(strings.ToLower(err.Error()), "not supported") {
		return T("This Hub cannot do that yet.")
	}
	return ErrText(err)
}

// ── The node menu ───────────────────────────────────────────

// NodeMenu is a node's menu, for a row's ContextMenu (right-click) and its
// "…" button's MenuButton alike.
func (a *App) NodeMenu(n TreeNode) func(m *Menu) {
	return func(m *Menu) {
		w := a.Workspace()
		m.MaxWidth(280).Head(NodeLabel(n)).ID("head")
		restore := ""
		if n.Archived {
			restore = T("Restore it first")
		}
		splitHint := restore
		if n.Root() {
			splitHint = T("Already an independent tree")
		}
		dialog := func(step string) func() { return func() { a.OpenNodeDialog(n, step) } }
		if a.canAddUnder(n) {
			m.Item(T("Add an agent under it…")).ID("addagent").Icon("plus").Tooltip(T("It works under {0} and reports to it", NodeLabel(n))).
				OnClick(func() { AddAgentUnder(a, n.ID, m.From()) })
		}
		if OpenBeside != nil && !a.platform.Phone {
			m.Item(T("Open beside")).ID("beside").Icon("sidebar.right").Tooltip(KeysText(T("In a column of its own · ⌘-click"))).
				OnClick(func() { OpenAgentID(a, n.ID, true) }) // a sub-agent: its record beside its parent (openagent.go)
			m.Separator()
		}
		if n.HandedTo != "" {
			m.Item(HandedOffText(n.HandedToName)).ID("handed").Icon("arrow.right").Tooltip(T("Open the conversation that took it over")).
				OnClick(func() { a.Go("/session/" + n.HandedTo) })
			m.Separator()
		}
		m.Item(T("Rename…")).ID("rename").Icon("rename").OnClick(dialog("rename"))
		m.Item(T("Split out as its own tree…")).ID("split").Icon("cut").Disabled(n.Archived || n.Root()).Tooltip(splitHint).OnClick(dialog("split"))
		m.Item(T("Move to project…")).ID("move").Icon("folder").Disabled(n.Archived).Tooltip(restore).OnClick(dialog("move"))
		m.Item(T("Attach under…")).ID("attach").Icon("attach").Disabled(n.Archived).Tooltip(restore).OnClick(dialog("attach"))
		if n.Role == client.RoleLead && !n.Archived && a.CanCompareVersions() && IsVersionsTask(w, n.TaskID) {
			m.Item(T("Compare versions…")).ID("versions").Icon("split").Tooltip(T("Keep one: it is merged, the others are archived")).
				OnClick(func() { a.OpenVersions(n.TaskID, NodeLabel(n)) }) // versionsheet.go
		}
		if n.Role == client.RoleLead && n.Children > 0 && !n.Archived && a.CanCleanWorktrees() {
			m.Item(T("Clean up finished members' copies…")).ID("cleanwt").Icon("trash").Tooltip(T("Remove the git worktrees of members whose work is done")).
				OnClick(func() { a.OpenCleanWorktrees(n.TaskID, NodeLabel(n)) }) // cleanwt.go
		}
		if OpenGoal != nil && !n.Archived && Can(w, "full") {
			m.Item(T("Give to the Secretary Bot…")).ID("goal").Icon("stars_2").Disabled(!a.secretaryOn()).Tooltip(a.goalHint()).OnClick(func() {
				in := client.GoalInput{Session: n.ID, Title: NodeLabel(n)}
				if n.Role == client.RoleLead && n.TaskID != "" {
					in = client.GoalInput{Task: n.TaskID}
				}
				OpenGoal(a, in)
			})
		}
		m.Separator()
		m.Item(T("Export…")).ID("export").Icon("export").OnClick(dialog("export"))
		m.Separator()
		a.CloseItems(m, n) // closeitems.go: stop this turn, archive, delete…
	}
}

// canAddUnder is whether an agent can be added under node n here: one of
// a team's agents (not a sub-agent its program runs, not archived) on a
// device with full permission.
func (a *App) canAddUnder(n TreeNode) bool {
	return n.Role != client.RoleSubagent && n.Role != client.RoleHistory && n.HandedTo == "" &&
		!n.Archived && Can(a.Workspace(), "full")
}

// attachOptions are the nodes a node can hang under: every node outside
// its branch, nested as the trees are, by project.
func attachOptions(w *client.Workspace, n TreeNode, exclude []string) []Option {
	var opts []Option
	if w == nil {
		return opts
	}
	ex := map[string]bool{}
	for _, id := range exclude {
		ex[id] = true
	}
	projName := map[string]string{}
	for _, p := range w.Projects {
		projName[p.ID] = p.Name
	}
	var walk func(x client.Agent, depth int, proj string)
	walk = func(x client.Agent, depth int, proj string) {
		if !ex[x.ID] {
			hint := ""
			if x.ID == n.up() {
				hint = T("Current parent")
			} else if depth == 0 {
				hint = projName[proj]
			}
			opts = append(opts, Option{Value: x.ID, Label: strings.Repeat(" ", depth) + NodeLabel(NodeOfAgent(w, x)), Logo: x.Icon, Hint: hint})
		}
		for _, ch := range w.Agents {
			if parentOf(ch) == x.ID && ch.ID != x.ID {
				walk(ch, depth+1, proj)
			}
		}
	}
	for _, p := range w.Projects {
		for _, x := range w.Agents {
			if parentOf(x) == "" && ProjectOf(w, x) == p.ID {
				walk(x, 0, p.ID)
			}
		}
	}
	return opts
}
