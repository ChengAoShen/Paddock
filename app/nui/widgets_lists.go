package nui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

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
				to := n.ID
				if n.Role == client.RoleSubagent && n.ParentID != "" {
					to = a.seekSub(n.ParentID, n.ID) // its card in its parent's
				}
				OpenBeside(a, to)
			}
			m.Separator()
		}
		if n.Resumable && !n.Archived {
			if item("resume", "play", T("Resume"), false, T("Start its agent again where it left off")).Chosen() {
				a.ResumeNode(n.ID)
			}
			m.Separator()
		} else if n.HandedTo != "" {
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
			if n.Role == client.RoleLead && n.Children > 0 && item("close-idle", "stop", T("Close all idle"), false, "").Chosen() {
				a.ReclaimMembers(n.TaskID, "")
			}
			if !n.Root() && n.Role != client.RoleLead && n.Role != client.RoleSubagent && n.Role != client.RoleAdvisor && n.Role != client.RoleHistory &&
				n.HandedTo == "" && n.Status == client.StatusIdle && item("dismiss", "stop", DismissMemberText(), false, "").Chosen() {
				a.ReclaimMembers(n.TaskID, n.ID)
			}
		}
		if n.Role == client.RoleLead && n.Children > 0 && !n.Archived && a.CanCleanWorktrees() {
			if item("cleanwt", "trash", T("Clean up finished members' copies…"), false, T("Remove the git worktrees of members whose work is done")).Chosen() {
				a.OpenCleanWorktrees(n.TaskID, NodeLabel(n)) // cleanwt.go
			}
		}
		m.Separator()
		if item("export", "export", T("Export…"), false, "").Chosen() {
			a.OpenNodeDialog(n, "export")
		}
		if n.Archived {
			if item("unarchive", "unarchive", T("Restore from archive"), false, "").Chosen() {
				id := n.ID
				a.Do(func(ctx context.Context, s client.Source) error {
					cv, ok := s.(client.Conversations)
					if !ok {
						return client.ErrUnsupported
					}
					return cv.Archive(ctx, id, false)
				}, nil)
			}
		} else if item("archive", "archive", T("Archive"), false, "").Chosen() {
			a.OpenNodeDialog(n, "archive")
		}
		if item("delete", "trash", T("Delete…"), false, "").Danger().Chosen() {
			a.OpenNodeDialog(n, "delete")
		}
	}
}

// canAddUnder is whether an agent can be added under node n here: one of
// a team's agents (not a sub-agent its program runs, not archived) on a
// device with full permission.
func (a *App) canAddUnder(n TreeNode) bool {
	return AddAgentUnder != nil && n.Role != client.RoleSubagent && n.Role != client.RoleHistory && n.HandedTo == "" &&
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

// ── Dialogs ─────────────────────────────────────────────────

// Modal is a centered glass dialog (treeops.tsx Modal): a title with a
// close button, the body, and a row of buttons at its foot (nil for
// none). Escape and a click outside close it, except the click that brings
// the window to the front, and any with the Busy option.
func Modal(c *ui.Context, open *bool, title string, width float32, body, foot func(), opts ...DialogOpt) {
	k := Tok(c)
	GuardDialog(c, open, opts, func(backdrop, panel ui.Element, closed *bool) {
		backdrop.Background(k.Scrim)
		bg := k.SheetBG.Alpha(.97)
		panel.Width(width).MaxWidthPercent(94).MaxHeightPercent(90).Radius(16).Background(bg).Border(1, k.GlassBorder).
			Shadow(0, 20, 60, 0, ui.RGBA(0, 0, 0, .22)).Label(title)
		ui.Row(c).Padding(12, 12, 6, 18).Gap(8).Children(func() {
			ui.Text(c, title).FontWeight(600).FontSize(FSH2).TextColor(k.Text).Grow(1).SingleLine()
			if IconBtn(c, "xmark", T("Close"), 12).Clicked() {
				*closed = true
			}
		})
		Scroll(c).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).Padding(6, 18-ScrollGutter, 14, 18).Gap(10).Children(body)
		})
		if foot != nil {
			ui.Row(c).Padding(12, 18).Gap(8).BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline).Children(foot)
		}
	})
}

// listOverlays builds the dialogs of the lists over the frame.
func (a *App) listOverlays(c *ui.Context) {
	a.projectOverlay(c)
	d := &a.lists.dlg
	if !d.open {
		return
	}
	a.nodeDialogView(c, d)
}

func (a *App) nodeDialogView(c *ui.Context, d *nodeDialog) {
	k := Tok(c)
	w := a.Workspace()
	n := d.node
	ids := []string{n.ID}
	below := n.Children
	if w != nil {
		for _, ag := range w.Agents {
			if ag.ID == n.ID {
				ids = subtree(w.Agents, n.ID)
				below = max(below, len(ids)-1)
			}
		}
	}
	running := 0 // of them, working or waiting now (a delete stops them first)
	if w != nil {
		for _, ag := range w.Agents {
			if slices.Contains(ids, ag.ID) && (ag.Status == client.StatusRunning || ag.Status == client.StatusStarting || ag.Status == client.StatusWaiting) {
				running++
			}
		}
	}
	name := NodeLabel(n)
	what := T("“{0}”", name)
	if below > 0 {
		what = T("“{0}” and the {1} conversations under it", name, below)
	}
	run := func(fn func(ctx context.Context, cv client.Conversations) error, after func()) {
		a.dlgRun(d, func(ctx context.Context, s client.Source) error {
			cv, ok := s.(client.Conversations)
			if !ok {
				return client.ErrUnsupported
			}
			return fn(ctx, cv)
		}, after)
	}
	cancel := func() {
		if Btn(c, T("Cancel"), "", BtnDefault, BtnMd).Clicked() {
			d.open = false
		}
	}
	errLine := func() {
		if d.err != "" {
			ErrorText(c, d.err)
		}
	}
	para := func(s string) { ui.Text(c, s).TextColor(k.Text).Wrap() }
	muted := func(s string) { ui.Text(c, s).FontSize(FSSm).TextColor(k.Text2).Wrap() }
	projectPick := func(value *string, cur string) {
		var opts []Option
		if w != nil {
			for _, p := range w.Projects {
				hint := p.Path
				if p.ID == cur {
					hint = T("Current")
				}
				opts = append(opts, Option{Value: p.ID, Label: p.Name, Icon: "folder", Hint: hint})
			}
		}
		Dropdown(c, value, opts, DropdownOpts{Placeholder: T("Choose a project"), Width: 300})
	}

	switch d.step {
	case "rename":
		Modal(c, &d.open, T("Rename"), 400, func() {
			in := ui.TextInput(c, &d.value).Placeholder(T("What it does, e.g. Backend or Tests")).AutoFocus()
			if in.Submitted() {
				a.renameNode(d)
			}
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			if Btn(c, T("Rename"), "", BtnPrimary, BtnMd).Disabled(d.busy || strings.TrimSpace(d.value) == "").Clicked() {
				a.renameNode(d)
			}
		})
	case "split":
		Modal(c, &d.open, T("Split out as its own tree"), 480, func() {
			para(T("{0} becomes a tree of its own. A link stays at the old place.", what))
			SectLabel(c, T("Into project"))
			projectPick(&d.value, n.Project)
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			if Btn(c, T("Split out"), "", BtnPrimary, BtnMd).Disabled(d.busy).Clicked() {
				p, id := d.value, n.ID
				if p == n.Project {
					p = ""
				}
				run(func(ctx context.Context, cv client.Conversations) error { return cv.Split(ctx, id, p) }, nil)
			}
		})
	case "move":
		Modal(c, &d.open, T("Move to project"), 480, func() {
			para(T("Move {0} to:", what))
			projectPick(&d.value, n.Project)
			if !n.Root() {
				muted(T("It is split out into its own tree first. A link stays at the old place."))
			}
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			if Btn(c, T("Move"), "", BtnPrimary, BtnMd).Disabled(d.busy || d.value == "" || d.value == n.Project).Clicked() {
				p, id := d.value, n.ID
				run(func(ctx context.Context, cv client.Conversations) error { return cv.Move(ctx, id, p) }, nil)
			}
		})
	case "attach":
		Modal(c, &d.open, T("Attach under…"), 480, func() {
			para(T("Put {0} under another conversation, in that tree.", what))
			Dropdown(c, &d.value, attachOptions(w, n, ids), DropdownOpts{Placeholder: T("Find a conversation"), Width: 360})
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			if Btn(c, T("Attach here"), "", BtnPrimary, BtnMd).Disabled(d.busy || d.value == "" || d.value == n.up()).Clicked() {
				p, id := d.value, n.ID
				run(func(ctx context.Context, cv client.Conversations) error { return cv.Attach(ctx, id, p) }, nil)
			}
		})
	case "export":
		a.exportDialog(c, d, below)
	case "archive":
		Modal(c, &d.open, T("Archive"), 460, func() {
			para(T("Archive {0}?", what))
			muted(T("It leaves the board and sidebar. You can restore it from Conversations."))
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			if Btn(c, T("Archive"), "", BtnPrimary, BtnMd).Disabled(d.busy).Clicked() {
				id := n.ID
				run(func(ctx context.Context, cv client.Conversations) error { return cv.Archive(ctx, id, true) }, nil)
			}
		})
	case "delete":
		Modal(c, &d.open, T("Delete"), 460, func() {
			para(T("Delete {0}?", what))
			if n.Role == client.RoleLead && below > 0 {
				muted(T("It is a team's lead: its members are deleted too."))
			}
			if running > 0 {
				muted(T("{0} running now will be stopped first.", running))
			}
			muted(T("Attachments and deliverables go too. This cannot be undone. Archive keeps them."))
			errLine()
		}, func() {
			cancel()
			ui.Spacer(c)
			b := Btn(c, T("Delete"), "", BtnPrimary, BtnMd).Disabled(d.busy).Background(k.Red)
			if b.Clicked() {
				id := n.ID
				head, rest := splitPath(a.Router.Path())
				open := false
				for _, x := range ids {
					if head == "session" && rest == x {
						open = true
					}
				}
				run(func(ctx context.Context, cv client.Conversations) error { return cv.Delete(ctx, id) }, func() {
					if open {
						a.Router.Replace("/sessions")
					}
				})
			}
		})
	}
}

func (a *App) renameNode(d *nodeDialog) {
	v := strings.TrimSpace(d.value)
	if v == "" || v == d.node.Name {
		d.open = false
		return
	}
	id := d.node.ID
	a.dlgRun(d, func(ctx context.Context, s client.Source) error {
		r, ok := s.(client.Renamer)
		if !ok {
			return client.ErrUnsupported
		}
		return r.Rename(ctx, id, v)
	}, nil)
}

// dlgRun runs a dialog's action off the main thread: busy meanwhile, its
// error in the dialog, which closes when it succeeds.
func (a *App) dlgRun(d *nodeDialog, fn func(ctx context.Context, s client.Source) error, after func()) {
	d.busy, d.err = true, ""
	src := a.b.Source()
	exec := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		err := fn(ctx, src)
		cancel()
		a.Update(func() {
			d.busy = false
			if err != nil {
				d.err = failText(err)
				return
			}
			d.open = false
			a.reloadWorkspace()
			if after != nil {
				after()
			}
		})
	}
	if a.opts.Sync {
		exec()
		return
	}
	go exec()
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

func (a *App) exportDialog(c *ui.Context, d *nodeDialog, below int) {
	k := Tok(c)
	n := d.node
	var preview Data[*client.ExportResult]
	if d.format != "link" {
		id, format, tree := n.ID, d.format, d.tree
		preview = Load(a, fmt.Sprintf("export:%s:%s:%v", id, format, tree), func(ctx context.Context, s client.Source) (*client.ExportResult, error) {
			cv, ok := s.(client.Conversations)
			if !ok {
				return nil, client.ErrUnsupported
			}
			return cv.Export(ctx, id, format, tree)
		})
	}
	Modal(c, &d.open, T("Export"), 560, func() {
		ui.Row(c).Gap(8).Wrap().Children(func() {
			if Seg(c, &d.format, Opts("markdown", "Markdown", "json", "JSON", "link", T("Share link"))).Changed() {
				d.msg, d.err, d.link = "", "", ""
			}
			if below > 0 {
				v := "one"
				if d.tree {
					v = "tree"
				}
				if Seg(c, &v, Opts("one", T("This conversation"), "tree", T("With its {0} branches", below))).Changed() {
					d.tree = v == "tree"
					d.msg, d.err, d.link = "", "", ""
				}
			}
		})
		if d.format != "link" {
			ui.Column(c).Gap(6).Padding(10, 12).Radius(RTile).Background(k.Well).Children(func() {
				switch {
				case preview.Ready && preview.Err == nil && preview.Value != nil:
					lines := strings.Split(preview.Value.Text, "\n")
					ui.Row(c).Gap(8).Children(func() {
						Faint(c, preview.Value.Name).Font(Mono).SingleLine().Grow(1)
						Faint(c, T("{0} lines", len(lines)))
					})
					shown := lines
					if len(shown) > 18 {
						shown = append(append([]string{}, shown[:18]...), "…")
					}
					ui.Text(c, strings.Join(shown, "\n")).Font(Mono).FontSize(FSXs).TextColor(k.Text2)
				case preview.Ready && preview.Err != nil:
					ErrorText(c, failText(preview.Err))
				default:
					Faint(c, T("Preparing…"))
				}
			})
		} else {
			label := T("“{0}”", NodeLabel(n))
			if d.tree && below > 0 {
				label = T("“{0}” and its branches", NodeLabel(n))
			}
			ui.Text(c, T("An end-to-end encrypted link to {0}. Private until you share it.", label)).
				FontSize(FSSm).TextColor(k.Text2).Wrap()
			if d.link != "" {
				ui.Row(c).Height(32).Padding(0, 10).Gap(8).Radius(RBtn).Background(k.Well).Children(func() {
					Icon(c, "link", 13).TextColor(k.Text3)
					ui.Text(c, d.link).Font(Mono).FontSize(FSSm).SingleLine().Grow(1).Selectable()
				})
			}
		}
		if d.msg != "" {
			Faint(c, d.msg)
		}
		if d.err != "" {
			ErrorText(c, d.err)
		}
	}, func() {
		if Btn(c, T("Close"), "", BtnDefault, BtnMd).Clicked() {
			d.open = false
		}
		ui.Spacer(c)
		ready := preview.Ready && preview.Err == nil && preview.Value != nil
		if d.format != "link" {
			if Btn(c, T("Copy"), "", BtnDefault, BtnMd).Disabled(!ready).Clicked() && ready {
				c.Services().WriteClipboard(preview.Value.Text)
				d.msg = T("Copied")
			}
			saver, can := a.b.(FileSaver)
			label := T("Save as…")
			if a.platform.Phone {
				label = T("Save…")
			}
			if Btn(c, label, "", BtnPrimary, BtnMd).Disabled(!ready || !can || d.busy).Clicked() && ready && can {
				r := preview.Value
				d.busy, d.err, d.msg = true, "", ""
				dd := d
				go func() {
					to, err := saver.SaveFile(r.Name, []byte(r.Text))
					a.Update(func() {
						dd.busy = false
						if err != nil {
							dd.err = failText(err)
						} else if to != "" {
							dd.msg = T("Saved to {0}", to)
						}
					})
				}()
			}
			return
		}
		if d.link != "" {
			if Btn(c, T("Copy link"), "", BtnPrimary, BtnMd).Clicked() {
				c.Services().WriteClipboard(d.link)
				d.msg = T("Copied")
			}
			return
		}
		if Btn(c, T("Create link"), "", BtnPrimary, BtnMd).Disabled(d.busy).Clicked() {
			id, tree := n.ID, d.tree
			d.busy, d.err = true, ""
			dd := d
			src := a.b.Source()
			go func() {
				var r *client.ExportResult
				err := client.ErrUnsupported
				if cv, ok := src.(client.Conversations); ok {
					ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
					r, err = cv.Export(ctx, id, "link", tree)
					cancel()
				}
				a.Update(func() {
					dd.busy = false
					if err != nil {
						dd.err = failText(err)
					} else if r != nil {
						dd.link = r.Link
					}
				})
			}()
		}
	})
}

// ── The hover card ──────────────────────────────────────────

var nameSources = map[string]string{"user": "Named by you", "delegate": "Named by its lead", "auto": "Named from its task", "fallback": "Default name"}

// HoverCard shows an agent's card by anchor after the pointer rests on it
// (treeops.tsx AgentHoverCard): its name, vendor, model, machine, who
// delegated it and what it was asked to do.
func (a *App) HoverCard(c *ui.Context, anchor ui.Element, n TreeNode) {
	ui.TooltipBase(c, anchor, func(tip ui.Element) {
		tip.AttachTo(anchor, ui.AnchorBottomLeft, ui.AnchorTopLeft).Margin(6, 0, 0, 0)
		a.hoverCardBody(c, tip, n)
	})
}

// AgentNote is an agent in a few words: a sub-agent's state, what the
// agent is doing ("Wants to run npm install"), else its state.
func AgentNote(ag client.Agent) string {
	switch {
	case ag.Role == client.RoleSubagent:
		return T("Sub-agent") + " · " + StatusText(ag.Status)
	case ag.Asleep:
		return AsleepText(ag) + mergeWord(ag) // cleanwt.go
	case ag.Background:
		return T("Running in the background")
	case ag.Activity != "":
		return ShortPaths(ag.Activity)
	}
	return StatusText(ag.Status)
}

func (a *App) hoverCardBody(c *ui.Context, card ui.Element, n TreeNode) {
	k := Tok(c)
	w := a.Workspace()
	var ag *client.Agent
	if w != nil {
		for i := range w.Agents {
			if w.Agents[i].ID == n.ID {
				ag = &w.Agents[i]
			}
		}
	}
	name, model, device, src, by, fork, desc := n.Name, n.Model, n.Device, "", "", "", ""
	if ag != nil {
		name, model, device = RoleName(*ag), ag.Model, ag.Device
		if s, ok := nameSources[ag.NameSource]; ok {
			src = T(s)
		}
		byID := ag.DelegatedBy
		if byID == "" && ag.Origin == "" {
			byID = ag.ParentID
		}
		by = WhoName(w, byID)
		for _, x := range w.Agents {
			if ag.Origin != "" && x.ID == ag.Origin {
				fork = RoleName(x)
			}
		}
		desc = ag.TaskDesc
	}
	bg := ui.RGBA(255, 255, 255, .97)
	if k.Dark {
		bg = ui.RGBA(40, 40, 44, .97)
	}
	card.Width(280).Padding(12, 14).Gap(6).Radius(RTile).Background(bg).Border(1, k.GlassBorder).Shadow(0, 8, 32, 0, k.GlassShadow)
	card.Children(func() {
		ui.Row(c).Gap(10).Children(func() {
			Mark(c, n.Icon, n.ProgramName, 28)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, name).FontWeight(600).TextColor(k.Text).SingleLine()
				sub := n.ProgramName
				if src != "" {
					sub += " · " + src
				}
				Faint(c, sub).SingleLine()
			})
		})
		row := func(label, value string, mono bool) {
			if value == "" {
				return
			}
			ui.Row(c).Gap(8).Children(func() {
				ui.Text(c, label).FontSize(FSXs).TextColor(k.Text3).Width(84).Shrink(0)
				t := ui.Text(c, value).FontSize(FSXs).TextColor(k.Text).SingleLine().Shrink(1)
				if mono {
					t.Font(Mono)
				}
			})
		}
		if ag != nil {
			// What it is doing, or its state: the line under its name the
			// session page's agent tree had.
			ui.Text(c, AgentNote(*ag)).FontSize(FSXs).TextColor(k.Text2).Wrap().MaxLines(2)
		}
		row(T("Model"), model, true)
		row(T("Machine"), device, false)
		row(T("Task from"), by, false)
		if ag != nil {
			row(T("Branch"), MergeText(*ag), false)
		}
		row(T("Forked from"), fork, false)
		if desc != "" {
			ui.Text(c, desc).FontSize(FSXs).TextColor(k.Text2).Wrap().MaxLines(4).Padding(6, 0, 0, 0).
				BorderWidth(1, 0, 0, 0).BorderColor(k.Hairline)
		}
	})
}

// ── Links ───────────────────────────────────────────────────

// SplitLinks shows, at a node, the "Split out →" links to the trees split
// out of it, indented by indent.
func (a *App) SplitLinks(c *ui.Context, w *client.Workspace, id string, indent float32) {
	if w == nil {
		return
	}
	k := Tok(c)
	here := ""
	for _, x := range w.Agents {
		if x.ID == id {
			here = ProjectOf(w, x)
		}
	}
	for _, x := range w.Agents {
		if x.SplitFrom != id {
			continue
		}
		label := T("Split out →") + " " + NodeLabel(NodeOfAgent(w, x))
		if p := ProjectOf(w, x); p != here {
			for _, pr := range w.Projects {
				if pr.ID == p {
					label += " · " + pr.Name
				}
			}
		}
		to := "/session/" + x.ID
		b := ui.ButtonBase(c.Key("split:"+x.ID)).Height(22).Padding(0, 8, 0, indent).Gap(5).Radius(RItem).Justify(ui.Start).
			TextColor(k.Text3).Tooltip(T("Split out into its own tree"))
		if b.Hovered() {
			treeRowFill(b, indent, k.Hover).TextColor(k.AccentInk)
		}
		b.Children(func() {
			Icon(c, "cut", 11)
			ui.Text(c, label).FontSize(FSXs).SingleLine().Shrink(1)
		})
		if b.Clicked() {
			a.Go(to)
		}
	}
}

// ── Workflow badges ─────────────────────────────────────────

var workflowKinds = map[string][2]string{
	"single": {"people", "Single agent"}, "lead_workers": {"people", "Lead + workers"}, "versions": {"arrow.triangle.branch", "Best of versions"},
	"loop": {"loop", "Loop until done"}, "review": {"loop", "Implement + review loop"}, "pipeline": {"arrow.right", "Pipeline"},
	"schedule": {"schedule", "Scheduled"}, "trigger": {"trigger", "Event trigger"}, "watch": {"watch", "Watch"},
}

// WorkflowOf is the workflow a tree (a task) belongs to: its current run
// or one of its past runs.
func WorkflowOf(w *client.Workspace, taskID string) *client.WorkflowInfo {
	if w == nil {
		return nil
	}
	wid := ""
	for _, t := range w.Tasks {
		if t.ID == taskID {
			wid = t.Workflow
		}
	}
	for i := range w.Workflows {
		f := &w.Workflows[i]
		if (wid != "" && f.ID == wid) || f.TaskID == taskID {
			return f
		}
		for _, r := range f.Runs {
			if r.TaskID == taskID {
				return f
			}
		}
	}
	return nil
}

// TreeBadges are a tree's workflow marks (workflows.tsx TreeBadges): the
// kinds' icons, the next run or the round; they open the workflow's menu
// (pause, run now, turn off).
func (a *App) TreeBadges(c *ui.Context, w *client.Workspace, task client.Task) {
	if len(task.Badges) == 0 {
		return
	}
	k := Tok(c)
	f := WorkflowOf(w, task.ID)
	tip := ""
	if f != nil {
		kind := workflowKinds[f.Kind]
		parts := []string{T(kind[1]), f.Title}
		if f.Cron != "" {
			parts = append(parts, f.Cron)
		}
		if !f.NextRun.IsZero() {
			parts = append(parts, T("Next run: {0}", f.NextRun.Local().Format("Jan 2 15:04")))
		}
		tip = strings.Join(parts, "\n")
	}
	b := ui.ButtonBase(c).Height(18).Padding(0, 5).Gap(4).Radius(9).Shrink(0).Background(k.Well).TextColor(k.Text2)
	if f != nil {
		b.Tooltip(tip).Label(tip)
		if f.Paused || f.Disabled {
			b.Opacity(.6)
		}
		if f.Status == client.StatusWaiting {
			b.TextColor(k.OrangeFG)
		}
	}
	b.Children(func() {
		for _, key := range task.Badges {
			Icon(c, key, 11)
			if f == nil {
				continue
			}
			switch {
			case key == "schedule" && !f.NextRun.IsZero() && !f.Paused:
				ui.Text(c, f.NextRun.Local().Format("15:04")).FontSize(FS2xs).SingleLine()
			case key == "loop" && f.Round > 0:
				s := fmt.Sprint(f.Round)
				if f.Limits != nil && f.Limits.MaxRounds > 0 {
					s = fmt.Sprintf("%d/%d", f.Round, f.Limits.MaxRounds)
				}
				ui.Text(c, s).FontSize(FS2xs).SingleLine()
			}
		}
	})
	if f == nil {
		return
	}
	id, paused, disabled := f.ID, f.Paused, f.Disabled
	keepsGoing := f.Kind != "single" && f.Kind != "lead_workers" && f.Kind != "versions"
	do := func(fn func(ctx context.Context, wf client.Workflows) error) {
		a.Do(func(ctx context.Context, s client.Source) error {
			wf, ok := s.(client.Workflows)
			if !ok {
				return client.ErrUnsupported
			}
			return fn(ctx, wf)
		}, nil)
	}
	b.PopoverMenuButton(func(m *ui.Menu) {
		m.Item(f.Title).ID("title").Disabled(true)
		if !keepsGoing {
			return
		}
		pl := T("Pause")
		if paused {
			pl = T("Resume")
		}
		if m.Item(pl).ID("pause").Disabled(disabled).Chosen() {
			do(func(ctx context.Context, wf client.Workflows) error { return wf.Pause(ctx, id, !paused) })
		}
		if m.Item(T("Run now")).ID("run").Disabled(disabled).Chosen() {
			do(func(ctx context.Context, wf client.Workflows) error { return wf.RunNow(ctx, id) })
		}
		m.Separator()
		ol := T("Turn off")
		if disabled {
			ol = T("Turn on")
		}
		it := m.Item(ol).ID("off")
		if !disabled {
			it.Danger()
		}
		if it.Chosen() {
			do(func(ctx context.Context, wf client.Workflows) error { return wf.Disable(ctx, id, !disabled) })
		}
	}, MenuLook(c))
}

// ── Fields and text ─────────────────────────────────────────

// SearchField is the pages' search field (.field with a magnifier): an
// input in a well, with a clear button while it holds text.
func SearchField(c *ui.Context, q *string, placeholder string) ui.Element {
	k := Tok(c)
	f := ui.Row(c).Height(32).Padding(0, 4, 0, 10).Gap(6).Radius(RBtn).Background(k.FieldBG).Border(1, k.FieldBorder)
	f.Children(func() {
		Icon(c, "magnifyingglass", 14).TextColor(k.Text3)
		ui.TextInput(c, q).Placeholder(placeholder).Grow(1).Background(ui.Transparent).Border(0, ui.Transparent).Padding(0).Label(placeholder)
		if *q != "" {
			if IconBtn(c, "xmark", T("Clear"), 11).Clicked() {
				*q = ""
			}
		}
	})
	return f
}

// Highlight is text with every match of q marked (conversations.tsx Hl);
// base styles the whole text.
func Highlight(c *ui.Context, text, q string, base ui.Span) ui.Element {
	k := Tok(c)
	if q == "" {
		base.Text = text
		return ui.RichText(c, base)
	}
	var spans []ui.Span
	lo, ql := strings.ToLower(text), strings.ToLower(q)
	i := 0
	for n := 0; n < 20; n++ {
		j := strings.Index(lo[i:], ql)
		if j < 0 || len(lo) != len(text) {
			break
		}
		j += i
		s := base
		s.Text = text[i:j]
		spans = append(spans, s)
		m := base
		m.Text = text[j : j+len(q)]
		m.Background = k.Gold.Alpha(.3)
		m.Radius = 3
		spans = append(spans, m)
		i = j + len(q)
	}
	s := base
	s.Text = text[i:]
	spans = append(spans, s)
	return ui.RichText(c, spans...)
}

// SquareCheck is a square check of the pages (input type=checkbox).
func SquareCheck(c *ui.Context, on *bool, label string) ui.Element {
	k := Tok(c)
	b := ui.CheckboxBase(c, on).Size(16, 16).Radius(4).Shrink(0).Center().Label(label)
	if *on {
		b.Background(k.Accent).TextColor(k.AccentFG)
	} else {
		b.Background(k.FieldBG).Border(1.5, k.BtnBorder)
	}
	return b.Children(func() {
		if *on {
			Icon(c, "check", 12)
		}
	})
}

// Bytes is a size for people (lib.ts bytes).
func Bytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", float64(n)/1024/1024)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1024/1024/1024)
}
