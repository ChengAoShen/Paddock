package sample

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"paddock/app/client"
)

// archivedLocked lists the archived agents, from their sessions.
func (m *Mock) archivedLocked() []client.Agent {
	on := map[string]bool{}
	for _, a := range m.st.ws.Agents {
		on[a.ID] = true
	}
	var out []client.Agent
	for id, d := range m.st.sessions {
		if !on[id] {
			out = append(out, d.Agent)
		}
	}
	slices.SortFunc(out, func(a, b client.Agent) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (m *Mock) List(ctx context.Context, f client.ConvFilter, query string) ([]client.ConversationRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nameAgentsLocked()
	archived := m.archivedLocked()
	w := m.st.ws
	w.Agents = append(slices.Clone(m.st.ws.Agents), archived...)
	w.Tasks = slices.Clone(m.st.ws.Tasks)
	for _, a := range archived {
		if d := m.st.sessions[a.ID]; d != nil && d.Task.ID != "" && !slices.ContainsFunc(w.Tasks, func(t client.Task) bool { return t.ID == d.Task.ID }) {
			w.Tasks = append(w.Tasks, d.Task)
		}
	}
	isArchived := map[string]bool{}
	for _, a := range archived {
		isArchived[a.ID] = true
	}
	query = strings.TrimSpace(query)
	rows := []client.ConversationRow{}
	for _, a := range w.Agents {
		if a.Role == client.RoleAdvisor {
			continue // a team's advisor is in no list, as on a Hub
		}
		r := client.RowOf(&w, a)
		r.Archived = isArchived[a.ID]
		if strings.HasPrefix(a.ID, "imp-") {
			r.Imported = a.Program
		}
		d := m.st.sessions[a.ID]
		if d != nil {
			r.Messages = 0
			for _, it := range d.Items {
				if it.Kind == "user" || it.Kind == "agent" {
					r.Messages++
				}
			}
		}
		if !f.Match(r) {
			continue
		}
		if query != "" {
			snip, ok := search(r, d, query)
			if !ok {
				continue
			}
			r.Snippet = snip
		}
		rows = append(rows, r)
	}
	client.SortRows(rows)
	return rows, nil
}

// search finds query in a conversation: its names first, then its
// messages and tool calls; it returns the text around the first match.
func search(r client.ConversationRow, d *client.SessionDetail, q string) (string, bool) {
	if containsFold(r.Name+"\n"+r.Title+"\n"+r.ProgramName+"\n"+r.Model, q) {
		return "", true
	}
	if d == nil {
		return "", false
	}
	for _, it := range d.Items {
		texts := []string{it.Text}
		if it.Tool != nil {
			texts = append(texts, it.Tool.Title, it.Tool.Input, it.Tool.Output)
		}
		if it.Sub != nil {
			texts = append(texts, it.Sub.Task, it.Sub.Summary)
		}
		for _, s := range texts {
			if i := strings.Index(strings.ToLower(s), strings.ToLower(q)); i >= 0 {
				return snippet(s, i, len(q)), true
			}
		}
	}
	return "", false
}

// snippet is the text around s[i:i+n] on one line.
func snippet(s string, i, n int) string {
	from, to := max(0, i-40), min(len(s), i+n+80)
	for from > 0 && !utf8Start(s[from]) {
		from--
	}
	for to < len(s) && !utf8Start(s[to]) {
		to++
	}
	out := strings.Join(strings.Fields(s[from:to]), " ")
	if from > 0 {
		out = "…" + out
	}
	if to < len(s) {
		out += "…"
	}
	return out
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

func (m *Mock) projectLocked(id string) *client.Project {
	for i := range m.st.ws.Projects {
		if m.st.ws.Projects[i].ID == id {
			return &m.st.ws.Projects[i]
		}
	}
	return nil
}

// newTreeTaskLocked makes the task of a new tree rooted at a, in project.
func (m *Mock) newTreeTaskLocked(a *client.Agent, project string) *client.Task {
	now := time.Now().UTC().Truncate(time.Second)
	old := m.taskLocked(a.TaskID)
	t := client.Task{ProjectID: project, Title: a.Name, Status: a.Status, Branch: a.Branch, Template: "solo", Lead: a.ID, Created: now, Updated: now}
	if old != nil {
		t.Title = old.Title + " · " + a.Name
		t.Progress = old.Progress
		t.Branch = nonEmpty(a.Branch, old.Branch)
	}
	for n := len(m.st.ws.Tasks) + 1; ; n++ {
		t.ID = fmt.Sprintf("t-%s-%d", strings.TrimPrefix(a.ID, "a-"), n)
		if m.taskLocked(t.ID) == nil {
			break
		}
	}
	i := slices.IndexFunc(m.st.ws.Tasks, func(x client.Task) bool { return x.ID == a.TaskID })
	m.st.ws.Tasks = slices.Insert(m.st.ws.Tasks, i+1, t)
	return &m.st.ws.Tasks[i+1]
}

// retaskLocked puts sessions ids, and their approvals and deliverables,
// in task.
func (m *Mock) retaskLocked(ids []string, task string) {
	for i := range m.st.ws.Agents {
		if slices.Contains(ids, m.st.ws.Agents[i].ID) {
			m.st.ws.Agents[i].TaskID = task
		}
	}
	for i := range m.st.ws.Approvals {
		if slices.Contains(ids, m.st.ws.Approvals[i].SessionID) {
			m.st.ws.Approvals[i].TaskID = task
		}
	}
	for i := range m.st.ws.Deliverables {
		if slices.Contains(ids, m.st.ws.Deliverables[i].SessionID) {
			m.st.ws.Deliverables[i].TaskID = task
		}
	}
}

// tidyTasksLocked drops tasks left without agents and gives a task whose
// lead left a lead of its own.
func (m *Mock) tidyTasksLocked() {
	m.st.ws.Tasks = slices.DeleteFunc(m.st.ws.Tasks, func(t client.Task) bool {
		return !slices.ContainsFunc(m.st.ws.Agents, func(a client.Agent) bool { return a.TaskID == t.ID })
	})
	for i := range m.st.ws.Tasks {
		t := &m.st.ws.Tasks[i]
		if a := m.agentLocked(t.Lead); a != nil && a.TaskID == t.ID {
			continue
		}
		t.Lead = ""
		for _, a := range m.st.ws.Agents {
			if a.TaskID == t.ID && (t.Lead == "" || a.ParentID == "" && a.Origin == "") {
				t.Lead = a.ID
				if a.ParentID == "" && a.Origin == "" {
					break
				}
			}
		}
	}
	m.recomputeTasksLocked()
}

func (m *Mock) changedLocked() {
	m.tidyTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
}

func (m *Mock) Split(ctx context.Context, id, projectID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.splitLocked(id, projectID)
}

func (m *Mock) splitLocked(id, projectID string) error {
	a := m.agentLocked(id)
	if a == nil {
		return m.missing(id)
	}
	if projectID != "" && m.projectLocked(projectID) == nil {
		return fmt.Errorf("no project %s", projectID)
	}
	cur := ""
	if t := m.taskLocked(a.TaskID); t != nil {
		cur = t.ProjectID
	}
	if a.ParentID == "" && a.Origin == "" {
		if projectID == "" || projectID == cur {
			return errors.New("this conversation is already an independent tree")
		}
		return m.moveTreeLocked(id, projectID)
	}
	from := nonEmpty(a.ParentID, a.Origin)
	ids := client.SubtreeIDs(m.st.ws.Agents, id)
	t := m.newTreeTaskLocked(a, nonEmpty(projectID, cur))
	m.retaskLocked(ids, t.ID)
	a = m.agentLocked(id)
	a.ParentID, a.Origin, a.OriginItem, a.SplitFrom = "", "", "", from
	m.addItemLocked(from, client.Item{Kind: "notice", Text: fmt.Sprintf("Split out “%s” into an independent tree", a.Name)})
	m.addItemLocked(id, client.Item{Kind: "notice", Text: "Split out into an independent tree; the conversation is unchanged"})
	m.changedLocked()
	return nil
}

// moveTreeLocked moves the tree rooted at id to project: its task, when
// the task holds only this tree, else a new task of its own.
func (m *Mock) moveTreeLocked(id, project string) error {
	a := m.agentLocked(id)
	ids := client.SubtreeIDs(m.st.ws.Agents, id)
	alone := !slices.ContainsFunc(m.st.ws.Agents, func(x client.Agent) bool { return x.TaskID == a.TaskID && !slices.Contains(ids, x.ID) })
	if t := m.taskLocked(a.TaskID); t != nil && alone {
		t.ProjectID = project
	} else {
		t := m.newTreeTaskLocked(a, project)
		m.retaskLocked(ids, t.ID)
	}
	m.changedLocked()
	return nil
}

func (m *Mock) Move(ctx context.Context, id, projectID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a := m.agentLocked(id)
	if a == nil {
		return m.missing(id)
	}
	if m.projectLocked(projectID) == nil {
		return fmt.Errorf("no project %q", projectID)
	}
	if a.ParentID != "" || a.Origin != "" {
		return m.splitLocked(id, projectID)
	}
	if t := m.taskLocked(a.TaskID); t != nil && t.ProjectID == projectID {
		return nil
	}
	return m.moveTreeLocked(id, projectID)
}

func (m *Mock) Attach(ctx context.Context, id, parentID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, p := m.agentLocked(id), m.agentLocked(parentID)
	if a == nil {
		return m.missing(id)
	}
	if p == nil {
		return m.missing(parentID)
	}
	ids := client.SubtreeIDs(m.st.ws.Agents, id)
	if slices.Contains(ids, parentID) {
		return errors.New("a conversation cannot go under itself or its own branches")
	}
	task, pname := p.TaskID, p.Name
	a.ParentID, a.Origin, a.OriginItem, a.SplitFrom = parentID, "", "", ""
	if a.Role == client.RoleLead {
		a.Role = client.RoleWorker
	}
	name := a.Name
	m.retaskLocked(ids, task)
	m.addItemLocked(parentID, client.Item{Kind: "notice", Text: fmt.Sprintf("“%s” was attached under this conversation", name)})
	m.addItemLocked(id, client.Item{Kind: "notice", Text: fmt.Sprintf("Attached under %s; the conversation is unchanged", pname)})
	m.changedLocked()
	return nil
}

func (m *Mock) missing(id string) error {
	if _, ok := m.st.sessions[id]; ok {
		return fmt.Errorf("conversation %s is archived; restore it first", id)
	}
	return fmt.Errorf("no conversation %s", id)
}

// exported is one conversation of an export.
type exported struct {
	Agent client.Agent  `json:"agent"`
	Task  client.Task   `json:"task"`
	Depth int           `json:"depth"`
	Items []client.Item `json:"items"`
}

func (m *Mock) Export(ctx context.Context, id, format string, tree bool) (*client.ExportResult, error) {
	m.mu.Lock()
	all := append(slices.Clone(m.st.ws.Agents), m.archivedLocked()...)
	d := m.st.sessions[id]
	if d == nil {
		m.mu.Unlock()
		return nil, fmt.Errorf("no conversation %s", id)
	}
	ids := []string{id}
	if tree {
		ids = client.SubtreeIDs(all, id)
	}
	var convs []exported
	depth := map[string]int{id: 0}
	for _, sid := range ids {
		s := m.st.sessions[sid]
		if s == nil {
			continue
		}
		m.syncSessionLocked(s)
		if s.Agent.ID == "" {
			s.Agent.ID = sid
		}
		up := nonEmpty(s.Agent.ParentID, s.Agent.Origin)
		if sid != id {
			depth[sid] = depth[up] + 1
		}
		convs = append(convs, exported{Agent: s.Agent, Task: s.Task, Depth: depth[sid], Items: slices.Clone(s.Items)})
	}
	m.mu.Unlock()

	title := nonEmpty(convs[0].Task.Title, convs[0].Agent.Name)
	base := slug(title)
	if len(convs) > 1 {
		base += "-tree"
	}
	switch format {
	case "markdown", "md", "":
		return &client.ExportResult{Name: base + ".md", Mime: "text/markdown", Text: exportMarkdown(title, convs)}, nil
	case "json":
		b, err := json.MarshalIndent(map[string]any{"format": "paddock.conversations/v1", "exported": time.Now().UTC().Truncate(time.Second), "title": title, "conversations": convs}, "", "  ")
		if err != nil {
			return nil, err
		}
		return &client.ExportResult{Name: base + ".json", Mime: "application/json", Text: string(b) + "\n"}, nil
	case "link":
		// A share link goes through the relay and is private until shared
		// (docs/archive/CONCEPTS-愿景-2026-11.md §5.4); the mock makes one up.
		return &client.ExportResult{Name: title, Mime: "text/uri-list", Link: fmt.Sprintf("paddock://share/%s-%x", base, time.Now().UnixNano()&0xffffff)}, nil
	}
	return nil, fmt.Errorf("unknown export format %q", format)
}

func exportMarkdown(title string, convs []exported) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "_Exported from Paddock on %s · %d conversation%s_\n", time.Now().Format("2006-01-02 15:04"), len(convs), plural(len(convs)))
	for _, c := range convs {
		a := c.Agent
		fmt.Fprintf(&b, "\n%s %s · %s\n\n", strings.Repeat("#", min(2+c.Depth, 6)), a.Name, a.ProgramName)
		meta := []string{}
		for _, s := range []string{a.Model, a.Device, string(a.Status), a.Branch} {
			if s != "" {
				meta = append(meta, s)
			}
		}
		if !a.Started.IsZero() {
			meta = append(meta, "started "+a.Started.Local().Format("2006-01-02 15:04"))
		}
		fmt.Fprintf(&b, "_%s_\n", strings.Join(meta, " · "))
		for _, it := range c.Items {
			at := it.Time.Local().Format("15:04")
			switch it.Kind {
			case "user":
				fmt.Fprintf(&b, "\n**You** · %s\n\n%s\n", at, it.Text)
			case "agent":
				fmt.Fprintf(&b, "\n**%s** · %s\n\n%s\n", a.Name, at, it.Text)
			case "thought":
				fmt.Fprintf(&b, "\n> _Thinking:_ %s\n", strings.ReplaceAll(it.Text, "\n", "\n> "))
			case "tool":
				if it.Tool != nil {
					fmt.Fprintf(&b, "\n- Tool: %s (%s)\n", it.Tool.Title, it.Tool.Status)
					if it.Tool.Input != "" {
						fmt.Fprintf(&b, "\n  ```\n  %s\n  ```\n", strings.ReplaceAll(it.Tool.Input, "\n", "\n  "))
					}
				}
			case "subagent":
				if it.Sub != nil {
					fmt.Fprintf(&b, "\n- Sub-agent %s: %s (%s)\n", it.Sub.Name, it.Sub.Task, it.Sub.Status)
				}
			case "deliverable":
				fmt.Fprintf(&b, "\n- Deliverable: %s\n", nonEmpty(it.Text, it.Deliverable))
			default:
				if it.Text != "" {
					fmt.Fprintf(&b, "\n_%s_\n", it.Text)
				}
			}
		}
	}
	return b.String()
}

// importables are the sample's agent histories found on this machine.
func importables(now time.Time) []client.ImportCandidate {
	h := func(d time.Duration) time.Time { return now.Add(-d).UTC().Truncate(time.Second) }
	return []client.ImportCandidate{
		{ID: "claude-6f1c2a9e", Program: "claude", ProgramName: "Claude Code", Icon: "claudecode", Model: "claude-opus-5-5",
			Path: "~/.claude/projects/-Users-me-Projects-research/6f1c2a9e-41d7-4c11-9a0e-2b7d1f5e8c43.jsonl", Dir: "~/Projects/research",
			Title: "Why does the quota bar flicker when the window resizes?", Messages: 42, Size: 318_000, Updated: h(3 * time.Hour)},
		{ID: "claude-b83e07d1", Program: "claude", ProgramName: "Claude Code", Icon: "claudecode", Model: "claude-sonnet-5-5",
			Path: "~/.claude/projects/-Users-me-Projects-Paddock/b83e07d1-9f2a-4e60-8d1c-7a4b5c6d2e19.jsonl", Dir: "~/Projects/Paddock",
			Title: "Draft the release notes for the passkey launch", Messages: 18, Size: 96_400, Updated: h(26 * time.Hour)},
		{ID: "codex-1203a9", Program: "codex", ProgramName: "Codex", Icon: "codex", Model: "gpt-6.2-sol",
			Path: "~/.codex/sessions/2026/12/05/rollout-2026-12-05T21-14-03-0193a9c2-7d1e-7b60-a1f4-9e2c8d7b6a51.jsonl", Dir: "~/Projects/platform",
			Title: "Write a Terraform module for the arm64 runner pool", Messages: 27, Size: 204_800, Updated: h(20 * time.Hour)},
		{ID: "codex-0f77b2", Program: "codex", ProgramName: "Codex", Icon: "codex", Model: "gpt-6-luna",
			Path: "~/.codex/sessions/2026/12/02/rollout-2026-12-02T08-40-51-0193812f-2c4b-7e11-b0d9-3f6a1e5c7d28.jsonl", Dir: "~/Projects/notes",
			Title: "Summarize my reading notes into a weekly digest", Messages: 9, Size: 41_200, Updated: h(4 * 24 * time.Hour)},
		{ID: "opencode-9f2c", Program: "opencode", ProgramName: "OpenCode", Icon: "opencode", Model: "glm-5.3",
			Path: "~/.local/share/opencode/storage/session/ses_9f2c41a7e3.json", Dir: "~/Projects/Paddock",
			Title: "Profile the sign-in page bundle and cut what it does not need", Messages: 14, Size: 72_900, Updated: h(2 * 24 * time.Hour)},
	}
}

func (m *Mock) Importable(ctx context.Context) ([]client.ImportCandidate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []client.ImportCandidate{}
	for _, c := range importables(time.Now()) {
		if _, done := m.st.sessions["imp-"+c.ID]; done {
			continue
		}
		for _, p := range m.st.ws.Projects {
			if p.Path == c.Dir {
				c.Project = p.ID
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func (m *Mock) Import(ctx context.Context, ids []string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	byID := map[string]client.ImportCandidate{}
	for _, c := range importables(time.Now()) {
		byID[c.ID] = c
	}
	var out []string
	for _, cid := range ids {
		c, ok := byID[cid]
		if !ok {
			return out, fmt.Errorf("no importable conversation %s", cid)
		}
		sid := "imp-" + c.ID
		if _, done := m.st.sessions[sid]; done {
			continue
		}
		proj := ""
		for _, p := range m.st.ws.Projects {
			if p.Path == c.Dir {
				proj = p.ID
			}
		}
		if proj == "" {
			name := path.Base(c.Dir)
			proj = slug(name)
			for m.projectLocked(proj) != nil {
				proj += "-1"
			}
			m.st.ws.Projects = append(m.st.ws.Projects, client.Project{ID: proj, Name: name, Path: c.Dir})
		}
		now := time.Now().UTC().Truncate(time.Second)
		start := c.Updated.Add(-time.Duration(c.Messages) * 2 * time.Minute)
		t := client.Task{ID: "t-" + sid, ProjectID: proj, Title: firstLine(c.Title, 60), Status: client.StatusIdle, Template: "solo", Lead: sid, Created: now, Updated: c.Updated}
		a := client.Agent{ID: sid, TaskID: t.ID, Name: "导入对话", NameSource: "auto", TaskDesc: c.Title, Role: client.RoleLead, Program: c.Program, ProgramName: c.ProgramName, Icon: c.Icon,
			Model: c.Model, ModelIcon: client.IconFor(c.Model), Device: nonEmpty(m.st.ws.Hub.Name, "Studio Mac"), Mode: "ask", Status: client.StatusIdle,
			Activity: "Imported from " + c.ProgramName + "'s history", Dir: c.Dir, Turns: c.Messages / 2, Started: start, Updated: c.Updated}
		m.st.ws.Tasks = append([]client.Task{t}, m.st.ws.Tasks...)
		m.st.ws.Agents = append(m.st.ws.Agents, a)
		m.st.sessions[sid] = &client.SessionDetail{Agent: a, Task: t, Models: []client.ModelOption{{Value: c.Model, Name: c.Model}}, Items: []client.Item{
			{ID: sid + "-1", Kind: "user", Time: start, Text: c.Title},
			{ID: sid + "-2", Kind: "agent", Time: start.Add(time.Minute), Text: "Here is what I found, step by step. (The rest of the conversation was imported as it was.)"},
			{ID: sid + "-3", Kind: "notice", Time: now, Text: fmt.Sprintf("Imported %d messages from %s. Continue here, or hand it off to another agent.", c.Messages, c.Path)},
		}}
		out = append(out, sid)
	}
	if len(out) > 0 {
		m.changedLocked()
	}
	return out, nil
}

func (m *Mock) Archive(ctx context.Context, id string, archived bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if archived {
		if m.agentLocked(id) == nil {
			if _, ok := m.st.sessions[id]; ok {
				return nil // already archived
			}
			return fmt.Errorf("no conversation %s", id)
		}
		ids := client.SubtreeIDs(m.st.ws.Agents, id)
		for _, sid := range ids {
			if d := m.st.sessions[sid]; d != nil {
				m.syncSessionLocked(d)
				switch d.Agent.Status {
				case client.StatusRunning, client.StatusWaiting, client.StatusStarting, client.StatusQueued:
					d.Agent.Status, d.Agent.Activity = client.StatusStopped, "Archived"
				}
				d.Busy = false
			}
		}
		m.st.ws.Approvals = slices.DeleteFunc(m.st.ws.Approvals, func(a client.Approval) bool { return slices.Contains(ids, a.SessionID) })
		m.st.ws.Agents = slices.DeleteFunc(m.st.ws.Agents, func(a client.Agent) bool { return slices.Contains(ids, a.ID) })
		m.changedLocked()
		return nil
	}
	if m.agentLocked(id) != nil {
		return nil // not archived
	}
	if m.st.sessions[id] == nil {
		return fmt.Errorf("no conversation %s", id)
	}
	ids := client.SubtreeIDs(m.archivedLocked(), id)
	for _, sid := range ids {
		d := m.st.sessions[sid]
		a := d.Agent
		if sid == id && m.agentLocked(nonEmpty(a.ParentID, a.Origin)) == nil {
			a.ParentID, a.Origin, a.OriginItem = "", "", "" // its parent is gone: a tree of its own
		}
		if m.taskLocked(a.TaskID) == nil {
			t := d.Task
			if t.ID == "" {
				t = client.Task{ID: a.TaskID, Title: a.Name, Status: a.Status, Lead: a.ID, Created: a.Started, Updated: a.Updated}
			}
			if t.ID != a.TaskID {
				a.TaskID = t.ID
			}
			if m.taskLocked(t.ID) == nil {
				m.st.ws.Tasks = append(m.st.ws.Tasks, t)
			}
		}
		d.Agent = a
		m.st.ws.Agents = append(m.st.ws.Agents, a)
	}
	if a := m.agentLocked(id); a != nil {
		if p := m.agentLocked(nonEmpty(a.ParentID, a.Origin)); p != nil {
			m.retaskLocked(ids, p.TaskID) // back in its parent's tree
		}
	}
	m.changedLocked()
	return nil
}

func (m *Mock) Delete(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.sessions[id] == nil && m.agentLocked(id) == nil {
		return fmt.Errorf("no conversation %s", id)
	}
	all := append(slices.Clone(m.st.ws.Agents), m.archivedLocked()...)
	ids := client.SubtreeIDs(all, id)
	gone := func(s string) bool { return slices.Contains(ids, s) }
	for _, sid := range ids {
		delete(m.st.sessions, sid)
	}
	m.st.ws.Agents = slices.DeleteFunc(m.st.ws.Agents, func(a client.Agent) bool { return gone(a.ID) })
	m.st.ws.Approvals = slices.DeleteFunc(m.st.ws.Approvals, func(a client.Approval) bool { return gone(a.SessionID) })
	m.st.ws.Deliverables = slices.DeleteFunc(m.st.ws.Deliverables, func(d client.Deliverable) bool { return gone(d.SessionID) })
	m.st.ws.Messages = slices.DeleteFunc(m.st.ws.Messages, func(t client.TeamMessage) bool { return gone(t.From) || gone(t.To) })
	for i := range m.st.ws.Agents {
		if gone(m.st.ws.Agents[i].SplitFrom) {
			m.st.ws.Agents[i].SplitFrom = ""
		}
	}
	for _, d := range m.st.sessions {
		if gone(d.Agent.SplitFrom) {
			d.Agent.SplitFrom = ""
		}
	}
	m.changedLocked()
	return nil
}

// ImportBatched imports a batch at a time, as a Hub does.
func (m *Mock) ImportBatched(ctx context.Context, ids []string, progress client.ImportProgress) ([]string, error) {
	return client.ImportInBatches(ctx, ids, client.ImportBatchSize, progress, func(ctx context.Context, batch []string) ([]string, []string, error) {
		got, err := m.Import(ctx, batch)
		return got, nil, err
	})
}
