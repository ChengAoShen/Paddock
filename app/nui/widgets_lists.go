package nui

import (
	"context"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"strings"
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

// listsState is the App's state for the lists' shared dialogs.
type listsState struct {
	dlg  nodeDialog
	proj projectDialog // projectmenu.go
}

// nodeDialog is the dialog a node's menu opened.
type nodeDialog struct {
	open   bool
	step   string // rename | split | move | attach | export | archive | delete
	node   TreeNode
	value  string // the new name, the project or parent chosen
	busy   bool
	err    string
	format string // export: markdown | json | link
	tree   bool
	link   string
	msg    string
}

// OpenNodeDialog opens one of a node's dialogs ("rename", "split", "move",
// "attach", "export", "archive", "delete").
func (a *App) OpenNodeDialog(n TreeNode, step string) {
	d := nodeDialog{open: true, step: step, node: n, format: "markdown"}
	switch step {
	case "rename":
		d.value = n.Name
	case "split":
		d.value = n.Project
	}
	a.lists.dlg = d
}

// NodeMenu is a node's menu, for a row's PopoverMenu (right-click) and
// its "…" button's PopoverMenuButton alike.
func (a *App) NodeMenu(n TreeNode) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		m.MaxWidth(280)
		head := m.Item(NodeLabel(n)).ID("head").Disabled(true)
		head.Content(func(x ui.MenuItemContent) {
			ui.Text(x.Context, NodeLabel(n)).FontSize(FSXs).FontWeight(600).TextColor(x.Muted).SingleLine()
		})
		item := func(id, icon, label string, disabled bool, hint string) *ui.MenuItem {
			it := m.Item(label).ID(id).Disabled(disabled)
			if hint != "" {
				it.Tooltip(hint)
			}
			it.Content(func(x ui.MenuItemContent) {
				ui.Row(x.Context).Gap(8).Children(func() {
					Icon(x.Context, icon, 14)
					ui.Text(x.Context, label).TextColor(x.Text).SingleLine()
				})
			})
			return it
		}
		restore := ""
		if n.Archived {
			restore = T("Restore it first")
		}
		splitHint := restore
		if n.Root() {
			splitHint = T("Already an independent tree")
		}
		if a.canAddUnder(n) {
			if item("addagent", "plus", T("Add an agent under it…"), false, T("It works under {0} and reports to it", NodeLabel(n))).Chosen() {
				AddAgentUnder(a, n.ID)
			}
		}
		if OpenBeside != nil && !a.platform.Phone {
			if item("beside", "sidebar.right", T("Open beside"), false, T("In a column of its own · ⌘-click")).Chosen() {
				OpenAgentID(a, n.ID, true) // a sub-agent: its record beside its parent (openagent.go)
			}
			m.Separator()
		}
		if n.HandedTo != "" {
			if item("handed", "arrow.right", HandedOffText(n.HandedToName), false, T("Open the conversation that took it over")).Chosen() {
				a.Go("/session/" + n.HandedTo)
			}
			m.Separator()
		}
		if item("rename", "rename", T("Rename…"), false, "").Chosen() {
			a.OpenNodeDialog(n, "rename")
		}
		if item("split", "cut", T("Split out as its own tree…"), n.Archived || n.Root(), splitHint).Chosen() {
			a.OpenNodeDialog(n, "split")
		}
		if item("move", "folder", T("Move to project…"), n.Archived, restore).Chosen() {
			a.OpenNodeDialog(n, "move")
		}
		if item("attach", "attach", T("Attach under…"), n.Archived, restore).Chosen() {
			a.OpenNodeDialog(n, "attach")
		}
		if n.TaskID != "" && !n.Archived && a.CanReclaimMembers() {
			if n.Role == client.RoleLead && n.Children > 0 && item("close-idle", "moon", T("Put all idle to sleep"), false, "").Chosen() {
				a.ReclaimMembers(n.TaskID, "")
			}
		}
		if n.Role == client.RoleLead && !n.Archived && a.CanCompareVersions() && IsVersionsTask(a.Workspace(), n.TaskID) {
			if item("versions", "split", T("Compare versions…"), false, T("Keep one: it is merged, the others are archived")).Chosen() {
				a.OpenVersions(n.TaskID, NodeLabel(n)) // versionsheet.go
			}
		}
		if n.Role == client.RoleLead && n.Children > 0 && !n.Archived && a.CanCleanWorktrees() {
			if item("cleanwt", "trash", T("Clean up finished members' copies…"), false, T("Remove the git worktrees of members whose work is done")).Chosen() {
				a.OpenCleanWorktrees(n.TaskID, NodeLabel(n)) // cleanwt.go
			}
		}
		if OpenGoal != nil && !n.Archived && Can(a.Workspace(), "full") {
			if item("goal", "stars_2", T("Give to the Secretary Bot…"), !a.secretaryOn(), a.goalHint()).Chosen() {
				in := client.GoalInput{Session: n.ID, Title: NodeLabel(n)}
				if n.Role == client.RoleLead && n.TaskID != "" {
					in = client.GoalInput{Task: n.TaskID}
				}
				OpenGoal(a, in)
			}
		}
		m.Separator()
		if item("export", "export", T("Export…"), false, "").Chosen() {
			a.OpenNodeDialog(n, "export")
		}
		m.Separator()
		a.CloseItems(m, n, true) // closeitems.go: stop this turn, put to sleep, archive, delete…
	}
}

// canAddUnder is whether an agent can be added under node n here: one of
// a team's agents (not a sub-agent its program runs, not archived) on a
// device with full permission.
func (a *App) canAddUnder(n TreeNode) bool {
	return n.Role != client.RoleSubagent && n.Role != client.RoleHistory && n.HandedTo == "" &&
		!n.Archived && Can(a.Workspace(), "full")
}

// ResumeNode starts a stopped conversation's agent again; a failure is
// toasted.
func (a *App) ResumeNode(id string) {
	a.Do(func(ctx context.Context, s client.Source) error { return s.Control(ctx, id, "resume") }, nil)
}

// NodeMenuButton is a node's "…" button opening its menu; size is its
// side (18 in the tree, 24 in a list).
func (a *App) NodeMenuButton(c *ui.Context, n TreeNode, size float32) ui.Element {
	k := Tok(c)
	b := ui.ButtonBase(c).Size(size, size).Radius(RBtn - 2).Center().Shrink(0).TextColor(k.Text3).Label(T("More")).Tooltip(T("More"))
	if b.Hovered() {
		b.Background(k.Hover).TextColor(k.Text)
	}
	b.Children(func() { Icon(c, "more", size*0.7) })
	b.PopoverMenuButton(a.NodeMenu(n), MenuLook(c))
	return b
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
