package client

import (
	"context"
	"slices"
	"strings"
	"time"
)

// Conversations are independent records (docs/archive/CONCEPTS-愿景-2026-11.md §5.4): every session
// is a record of its own — its message tree, agent, model, device, usage,
// attachments and deliverables — and the board's trees are only the
// parent/child links between them. Changing the links (split, move,
// attach) never changes a conversation.
//
// A source may implement Conversations; the service falls back to rows
// built from the workspace (no full-text search, no archived records) and
// ErrUnsupported for the operations. agentd's endpoints are documented in
// docs/archive/PLAN-旧版.md when they land.
type Conversations interface {
	// List returns the conversations matching f whose text (titles,
	// messages, tool calls) contains query, newest first.
	List(ctx context.Context, f ConvFilter, query string) ([]ConversationRow, error)
	// Split cuts the node id and everything under it out of its tree into
	// an independent tree, in projectID ("" keeps its project). The old
	// parent keeps a link to it (Agent.SplitFrom).
	Split(ctx context.Context, id, projectID string) error
	// Move moves a tree to another project; a node that is not a tree's
	// root is split out into it first.
	Move(ctx context.Context, id, projectID string) error
	// Attach hangs the node id (and its subtree) under parentID.
	Attach(ctx context.Context, id, parentID string) error
	// Export renders a conversation, or its whole tree, as format
	// (markdown | json | link).
	Export(ctx context.Context, id, format string, tree bool) (*ExportResult, error)
	// Importable lists the agents' own local histories that can be
	// imported (~/.claude/projects/*/*.jsonl, ~/.codex/sessions…).
	Importable(ctx context.Context) ([]ImportCandidate, error)
	// Import makes independent conversations of candidates; it returns
	// their session ids.
	Import(ctx context.Context, ids []string) ([]string, error)
	// Archive takes a conversation and its subtree off the board (they
	// stay searchable); archived false brings them back.
	Archive(ctx context.Context, id string, archived bool) error
	// Delete removes a conversation and its subtree with their
	// attachments, deliverables and checkpoint references.
	Delete(ctx context.Context, id string) error
}

// ConvFilter narrows the conversation list. Empty fields match anything;
// Project, Program and Device may list several values, comma-separated.
type ConvFilter struct {
	Project string    `json:"project,omitempty"` // project ids
	Program string    `json:"program,omitempty"` // agent program ids
	Device  string    `json:"device,omitempty"`  // device names
	Status  string    `json:"status,omitempty"`
	Since   time.Time `json:"since,omitzero"` // updated since
	// Archived: "" active only, "only" archived only, "all" both.
	Archived string `json:"archived,omitempty"`
}

// ConversationRow is one conversation of the history page.
type ConversationRow struct {
	ID          string `json:"id"`
	Name        string `json:"name"`  // the agent's name: Lead, Backend…
	Title       string `json:"title"` // its tree's title (the task's)
	TaskID      string `json:"task_id"`
	Project     string `json:"project"` // project id
	ProjectName string `json:"project_name"`
	Role        Role   `json:"role"`
	Program     string `json:"program"`
	ProgramName string `json:"program_name"`
	Icon        string `json:"icon"`
	Model       string `json:"model,omitempty"`
	ModelIcon   string `json:"model_icon,omitempty"`
	Device      string `json:"device"`
	Status      Status `json:"status"`
	// Activity is what it last did; Snippet the text that matched the
	// search, if any.
	Activity string    `json:"activity,omitempty"`
	Snippet  string    `json:"snippet,omitempty"`
	Started  time.Time `json:"started"`
	Updated  time.Time `json:"updated"`
	Messages int       `json:"messages"`
	CostUSD  float64   `json:"cost_usd"`
	Archived bool      `json:"archived,omitempty"`
	// Resumable: its agent is not running (stopped, or ended on its own)
	// and Resume brings it back; sending a message does it too.
	Resumable bool `json:"resumable,omitempty"`
	// The tree: its parent (or the session it was forked from) and root.
	ParentID string `json:"parent_id,omitempty"`
	Origin   string `json:"origin,omitempty"`
	RootID   string `json:"root_id"`
	Children int    `json:"children"` // nodes under it
	// SplitFrom is the node this tree was split out of; SplitTo the trees
	// split out of this node.
	SplitFrom string `json:"split_from,omitempty"`
	// HandedTo: see Agent.HandedTo.
	HandedTo     string   `json:"handed_to,omitempty"`
	HandedToName string   `json:"handed_to_name,omitempty"`
	SplitTo      []string `json:"split_to,omitempty"`
	// Imported from an agent's own history (its program id), if so.
	Imported string `json:"imported,omitempty"`
}

// ExportResult is an exported conversation: a file (Name, Mime, Text) or a
// share link (Link).
type ExportResult struct {
	Name string `json:"name"`
	Mime string `json:"mime"`
	Text string `json:"text,omitempty"`
	Link string `json:"link,omitempty"`
}

// ImportCandidate is a conversation in an agent's own local history.
type ImportCandidate struct {
	ID          string    `json:"id"`
	Program     string    `json:"program"`
	ProgramName string    `json:"program_name"`
	Icon        string    `json:"icon"`
	Path        string    `json:"path"` // the history file
	Dir         string    `json:"dir"`  // where it ran
	Project     string    `json:"project,omitempty"`
	Title       string    `json:"title"` // its first message
	Model       string    `json:"model,omitempty"`
	Messages    int       `json:"messages"`
	Size        int64     `json:"size"`
	Updated     time.Time `json:"updated"`
}

// RowsFromWorkspace lists a workspace's conversations as rows, matching
// f and query against what the workspace holds (names, titles, activity):
// the service's fallback for sources without Conversations.
func RowsFromWorkspace(w *Workspace, f ConvFilter, query string) []ConversationRow {
	if f.Archived == "only" {
		return []ConversationRow{}
	}
	rows := []ConversationRow{}
	for _, a := range w.Agents {
		r := rowOf(w, a)
		if !f.match(r) {
			continue
		}
		if query != "" && !containsFold(r.Name+"\n"+r.Title+"\n"+r.Activity+"\n"+r.ProgramName+"\n"+r.Model, query) {
			continue
		}
		rows = append(rows, r)
	}
	rows = FoldHistory(rows)
	sortRows(rows)
	return rows
}

// FoldHistory takes hand-off history out of rows: a conversation handed
// off is the earlier part of the one that took its work over, which the
// list shows (and which opens it), not a conversation of its own beside
// it. History whose successor is not among rows (a search that found
// only it) stays. A successor's count of conversations under it leaves
// its history out.
func FoldHistory(rows []ConversationRow) []ConversationRow {
	hist := func(r ConversationRow) bool { return r.Role == RoleHistory || r.HandedTo != "" }
	byID := make(map[string]int, len(rows))
	for i, r := range rows {
		byID[r.ID] = i
	}
	next := func(r ConversationRow) string {
		if r.HandedTo != "" {
			return r.HandedTo
		}
		return r.ParentID // the Hub's history sits under its successor
	}
	drop := map[string]bool{}
	under := map[string]int{}
	for _, r := range rows {
		if !hist(r) {
			continue
		}
		if i, ok := byID[r.ParentID]; ok && r.Role == RoleHistory {
			under[rows[i].ID]++
		}
		cur := r
		for range 32 {
			i, ok := byID[next(cur)]
			if !ok || rows[i].ID == r.ID {
				break
			}
			cur = rows[i]
			if !hist(cur) {
				drop[r.ID] = true
				break
			}
		}
	}
	if len(drop) == 0 && len(under) == 0 {
		return rows
	}
	out := make([]ConversationRow, 0, len(rows)-len(drop))
	for _, r := range rows {
		if drop[r.ID] {
			continue
		}
		r.Children = max(r.Children-under[r.ID], 0)
		out = append(out, r)
	}
	return out
}

// rowOf makes an agent's row from the workspace (Messages is the agent's
// turns; a source with the conversation counts its items).
func rowOf(w *Workspace, a Agent) ConversationRow {
	r := ConversationRow{ID: a.ID, Name: a.Name, TaskID: a.TaskID, Role: a.Role, Program: a.Program, ProgramName: a.ProgramName, Icon: a.Icon,
		Model: a.Model, ModelIcon: a.ModelIcon, Device: a.Device, Status: a.Status, Activity: a.Activity, Started: a.Started, Updated: a.Updated,
		Messages: a.Turns, CostUSD: a.CostUSD, Resumable: (a.Status == StatusStopped || a.Outage != nil && !a.Outage.Running) && a.HandedTo == "", ParentID: a.ParentID, Origin: a.Origin, SplitFrom: a.SplitFrom,
		HandedTo: a.HandedTo, HandedToName: a.HandedToName}
	for _, t := range w.Tasks {
		if t.ID == a.TaskID {
			r.Title, r.Project = t.Title, t.ProjectID
		}
	}
	for _, p := range w.Projects {
		if p.ID == r.Project {
			r.ProjectName = p.Name
		}
	}
	up := func(x Agent) string { return nonEmpty(x.ParentID, x.Origin) }
	byID := map[string]Agent{}
	for _, x := range w.Agents {
		byID[x.ID] = x
	}
	root := a
	for i := 0; i < 64 && up(root) != ""; i++ {
		p, ok := byID[up(root)]
		if !ok {
			break
		}
		root = p
	}
	r.RootID = root.ID
	r.Children = len(subtreeIDs(w.Agents, a.ID)) - 1
	for _, x := range w.Agents {
		if x.SplitFrom == a.ID {
			r.SplitTo = append(r.SplitTo, x.ID)
		}
	}
	return r
}

func (f ConvFilter) match(r ConversationRow) bool {
	switch {
	case !anyOf(f.Project, r.Project), !anyOf(f.Program, r.Program), !anyOf(f.Device, r.Device),
		f.Status != "" && string(r.Status) != f.Status,
		!f.Since.IsZero() && r.Updated.Before(f.Since),
		f.Archived == "" && r.Archived,
		f.Archived == "only" && !r.Archived:
		return false
	}
	return true
}

// anyOf reports whether v is one of list's comma-separated values, or
// list is empty.
func anyOf(list, v string) bool {
	return list == "" || slices.Contains(strings.Split(list, ","), v)
}

func sortRows(rows []ConversationRow) {
	slices.SortStableFunc(rows, func(a, b ConversationRow) int { return b.Updated.Compare(a.Updated) })
}

// subtreeIDs is id and every node under it (by parent or fork origin).
func subtreeIDs(agents []Agent, id string) []string {
	out := []string{id}
	for i := 0; i < len(out); i++ {
		for _, a := range agents {
			if a.ID != out[i] && nonEmpty(a.ParentID, a.Origin) == out[i] && !slices.Contains(out, a.ID) {
				out = append(out, a.ID)
			}
		}
	}
	return out
}

func containsFold(s, sub string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(sub))
}
