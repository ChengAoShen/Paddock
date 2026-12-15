package sample

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"paddock/app/client"
)

func agentOf(t *testing.T, m *Mock, id string) client.Agent {
	t.Helper()
	w, _ := m.Workspace(context.Background())
	for _, a := range w.Agents {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("no agent %s on the workspace", id)
	return client.Agent{}
}

func taskOf(m *Mock, id string) *client.Task {
	w, _ := m.Workspace(context.Background())
	for _, t := range w.Tasks {
		if t.ID == id {
			return &t
		}
	}
	return nil
}

func rowIDs(rows []client.ConversationRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

func TestListFiltersAndSearch(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	all, err := m.List(ctx, client.ConvFilter{}, "")
	if err != nil {
		t.Fatal(err)
	}
	w, _ := m.Workspace(ctx)
	agents := slices.DeleteFunc(slices.Clone(w.Agents), func(a client.Agent) bool { return a.Role == client.RoleAdvisor })
	if len(all) != len(agents) {
		t.Fatalf("listed %d, want every agent but advisors (%d)", len(all), len(agents))
	}
	for i := 1; i < len(all); i++ {
		if all[i].Updated.After(all[i-1].Updated) {
			t.Fatal("not newest first")
		}
	}
	for _, r := range all {
		if r.Title == "" || r.Project == "" || r.RootID == "" {
			t.Errorf("%s: missing title/project/root: %+v", r.ID, r)
		}
	}
	codex, _ := m.List(ctx, client.ConvFilter{Program: "codex", Project: "web"}, "")
	if len(codex) == 0 || slices.ContainsFunc(codex, func(r client.ConversationRow) bool { return r.Program != "codex" || r.Project != "web" }) {
		t.Fatalf("program+project filter: %v", rowIDs(codex))
	}
	// Full-text: a phrase only in the Backend's conversation (its diff tool
	// or messages), not in any name.
	hit, _ := m.List(ctx, client.ConvFilter{}, "BeginLogin")
	if len(hit) == 0 {
		t.Fatal("full-text search found nothing")
	}
	for _, r := range hit {
		if r.Snippet == "" && !strings.Contains(strings.ToLower(r.Name+r.Title), "beginlogin") {
			t.Errorf("%s matched without a snippet", r.ID)
		}
	}
	two, _ := m.List(ctx, client.ConvFilter{Project: "paddock,infra"}, "")
	if len(two) == 0 || slices.ContainsFunc(two, func(r client.ConversationRow) bool { return r.Project != "paddock" && r.Project != "infra" }) {
		t.Fatalf("several projects: %v", rowIDs(two))
	}
	none, _ := m.List(ctx, client.ConvFilter{}, "zzz-no-such-text")
	if len(none) != 0 {
		t.Fatalf("nonsense query matched %v", rowIDs(none))
	}
}

func TestSplitLeavesLinkAndMakesTree(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	old := agentOf(t, m, "a-backend").TaskID
	if err := m.Split(ctx, "a-backend", "paddock"); err != nil {
		t.Fatal(err)
	}
	a := agentOf(t, m, "a-backend")
	if a.ParentID != "" || a.Origin != "" || a.SplitFrom != "a-lead" {
		t.Fatalf("after split: parent %q origin %q split_from %q", a.ParentID, a.Origin, a.SplitFrom)
	}
	nt := taskOf(m, a.TaskID)
	if a.TaskID == old || nt == nil || nt.ProjectID != "paddock" || nt.Lead != "a-backend" {
		t.Fatalf("new tree task: %+v", nt)
	}
	// The backend's approvals went with it.
	w, _ := m.Workspace(ctx)
	for _, ap := range w.Approvals {
		if ap.SessionID == "a-backend" && ap.TaskID != a.TaskID {
			t.Errorf("approval %s still in task %s", ap.ID, ap.TaskID)
		}
	}
	rows, _ := m.List(ctx, client.ConvFilter{}, "")
	for _, r := range rows {
		if r.ID == "a-lead" && !slices.Contains(r.SplitTo, "a-backend") {
			t.Errorf("lead's row has no split link: %v", r.SplitTo)
		}
	}
	// A root cannot be split again in place.
	if err := m.Split(ctx, "a-backend", ""); err == nil {
		t.Error("splitting a root in place should fail")
	}
}

func TestSplitTakesBranch(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	// a-lead-solo is a fork of the lead; splitting the lead's tree at the
	// lead is refused, but the whole tree can move.
	if err := m.Move(ctx, "a-lead", "infra"); err != nil {
		t.Fatal(err)
	}
	lead := agentOf(t, m, "a-lead")
	if taskOf(m, lead.TaskID).ProjectID != "infra" {
		t.Fatal("tree did not move")
	}
	for _, id := range []string{"a-explore", "a-backend", "a-lead-solo"} {
		if agentOf(t, m, id).TaskID != lead.TaskID {
			t.Errorf("%s did not move with its tree", id)
		}
	}
}

func TestMoveNodeSplitsIt(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	if err := m.Move(ctx, "a-pv-kimi", "infra"); err != nil {
		t.Fatal(err)
	}
	a := agentOf(t, m, "a-pv-kimi")
	if a.ParentID != "" || a.SplitFrom != "a-pv-claude" || taskOf(m, a.TaskID).ProjectID != "infra" {
		t.Fatalf("move of a node: %+v", a)
	}
	if err := m.Move(ctx, "a-pv-kimi", "nope"); err == nil {
		t.Error("moving to an unknown project should fail")
	}
}

func TestAttach(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	flakyTask := agentOf(t, m, "a-flaky").TaskID
	if err := m.Attach(ctx, "a-flaky", "a-lead"); err != nil {
		t.Fatal(err)
	}
	a := agentOf(t, m, "a-flaky")
	if a.ParentID != "a-lead" || a.TaskID != agentOf(t, m, "a-lead").TaskID {
		t.Fatalf("attach: %+v", a)
	}
	if taskOf(m, flakyTask) != nil {
		t.Error("the emptied task should be gone")
	}
	if err := m.Attach(ctx, "a-lead", "a-flaky"); err == nil {
		t.Error("attaching a tree under its own branch should fail")
	}
	// Splitting and attaching back clears the link.
	_ = m.Split(ctx, "a-backend", "")
	if err := m.Attach(ctx, "a-backend", "a-lead"); err != nil {
		t.Fatal(err)
	}
	if agentOf(t, m, "a-backend").SplitFrom != "" {
		t.Error("split link kept after attaching back")
	}
}

func TestArchiveAndRestore(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	if err := m.Archive(ctx, "a-pv-claude", true); err != nil {
		t.Fatal(err)
	}
	w, _ := m.Workspace(ctx)
	for _, a := range w.Agents {
		if a.TaskID == "t-pricing" {
			t.Fatalf("%s still on the board", a.ID)
		}
	}
	if taskOf(m, "t-pricing") != nil {
		t.Error("archived tree's task still on the board")
	}
	if slices.ContainsFunc(w.Approvals, func(a client.Approval) bool { return a.SessionID == "a-pv-claude" }) {
		t.Error("archived session's approvals still pending")
	}
	active, _ := m.List(ctx, client.ConvFilter{}, "")
	if slices.Contains(rowIDs(active), "a-pv-claude") {
		t.Error("archived conversation in the active list")
	}
	arch, _ := m.List(ctx, client.ConvFilter{Archived: "only"}, "Variant")
	if !slices.Contains(rowIDs(arch), "a-pv-agy") || !arch[0].Archived {
		t.Fatalf("archived search: %v", rowIDs(arch))
	}
	if _, err := m.Session(ctx, "a-pv-claude"); err != nil {
		t.Errorf("archived session should still open: %v", err)
	}
	if err := m.Split(ctx, "a-pv-agy", ""); err == nil || !strings.Contains(err.Error(), "archived") {
		t.Errorf("operating on an archived node: %v", err)
	}
	if err := m.Archive(ctx, "a-pv-claude", false); err != nil {
		t.Fatal(err)
	}
	if taskOf(m, "t-pricing") == nil || agentOf(t, m, "a-pv-kimi").ParentID != "a-pv-claude" {
		t.Fatal("restore did not bring the tree back")
	}
}

func TestDelete(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	_ = m.Split(ctx, "a-frontend", "")
	if err := m.Delete(ctx, "a-lead"); err != nil {
		t.Fatal(err)
	}
	w, _ := m.Workspace(ctx)
	for _, a := range w.Agents {
		if a.TaskID == "t-passkey" {
			t.Errorf("%s survived its tree's deletion", a.ID)
		}
		if a.SplitFrom == "a-lead" {
			t.Error("dangling split link")
		}
	}
	if _, err := m.Session(ctx, "a-explore"); err == nil {
		t.Error("deleted session still opens")
	}
	if slices.ContainsFunc(w.Deliverables, func(d client.Deliverable) bool { return d.SessionID == "a-lead" || d.SessionID == "a-backend" }) {
		t.Error("deliverables of deleted sessions kept")
	}
	if agentOf(t, m, "a-frontend").ID == "" {
		t.Error("the split-out tree should survive")
	}
	if err := m.Delete(ctx, "a-lead"); err == nil {
		t.Error("deleting twice should fail")
	}
}

func TestExport(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	md, err := m.Export(ctx, "a-lead", "markdown", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(md.Name, ".md") || !strings.HasPrefix(md.Text, "# Passkey") || !strings.Contains(md.Text, "**You**") {
		t.Fatalf("markdown export: %s\n%.300s", md.Name, md.Text)
	}
	js, err := m.Export(ctx, "a-lead", "json", true)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Conversations []exported `json:"conversations"`
	}
	if err := json.Unmarshal([]byte(js.Text), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Conversations) < 5 || doc.Conversations[0].Agent.ID != "a-lead" || doc.Conversations[1].Depth != 1 {
		t.Fatalf("tree export has %d conversations", len(doc.Conversations))
	}
	link, err := m.Export(ctx, "a-flaky", "link", false)
	if err != nil || link.Link == "" {
		t.Fatalf("link export: %+v %v", link, err)
	}
	if _, err := m.Export(ctx, "a-lead", "pdf", false); err == nil {
		t.Error("unknown format should fail")
	}
}

func TestImport(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	list, err := m.Importable(ctx)
	if err != nil || len(list) < 3 {
		t.Fatalf("importable: %d %v", len(list), err)
	}
	ids, err := m.Import(ctx, []string{"claude-6f1c2a9e", "codex-0f77b2"})
	if err != nil || len(ids) != 2 {
		t.Fatalf("import: %v %v", ids, err)
	}
	a := agentOf(t, m, ids[0])
	if taskOf(m, a.TaskID).ProjectID != "paddock" {
		t.Error("import did not land in the matching project")
	}
	w, _ := m.Workspace(ctx)
	if !slices.ContainsFunc(w.Projects, func(p client.Project) bool { return p.Path == "~/Projects/notes" }) {
		t.Error("import from an unknown folder should add its project")
	}
	after, _ := m.Importable(ctx)
	if len(after) != len(list)-2 {
		t.Errorf("imported ones still importable: %d", len(after))
	}
	rows, _ := m.List(ctx, client.ConvFilter{}, "weekly digest")
	if len(rows) != 1 || rows[0].Imported != "codex" {
		t.Errorf("imported conversation not searchable: %+v", rows)
	}
	if _, err := m.Import(ctx, []string{"nope"}); err == nil {
		t.Error("unknown candidate should fail")
	}
}
