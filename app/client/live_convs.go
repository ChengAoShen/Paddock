package client

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Conversation records on agentd (internal/team/records.go, CONCEPTS-愿景-2026-11 (git history)
// §5.4): the list with full-text search, detach/move/attach, archive,
// delete, export and import of the agents' own histories.

// adConvRow is agentd's row (internal/store ConvRow).
type adConvRow struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Title       string    `json:"title"`
	Team        string    `json:"team"`
	TaskID      string    `json:"task_id"`
	TaskTitle   string    `json:"task_title"`
	Project     string    `json:"project"`
	ProjectName string    `json:"project_name"`
	Role        string    `json:"role"`
	Agent       string    `json:"agent"`
	Model       string    `json:"model"`
	Device      string    `json:"device"`
	Dir         string    `json:"dir"`
	Status      string    `json:"status"`
	Parent      string    `json:"parent"`
	Origin      string    `json:"origin"`
	Messages    int       `json:"messages"`
	Children    int       `json:"children"`
	Archived    bool      `json:"archived"`
	DetachedTo  []string  `json:"detached_to"`
	Detached    string    `json:"detached_from"`
	Imported    string    `json:"imported"`
	Snippet     string    `json:"snippet"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
}

func convPath(id, rest string) string {
	p := "/v1/conversations/" + url.PathEscape(id)
	if rest != "" {
		p += "/" + rest
	}
	return p
}

func (l *Live) List(ctx context.Context, f ConvFilter, query string) ([]ConversationRow, error) {
	limit := 500
	if f.Limit > 0 {
		limit = min(f.Limit, 500)
	}
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	set := func(k, v string) {
		if v != "" {
			q.Set(k, v)
		}
	}
	set("q", query)
	set("agent", f.Program)
	if f.Status == string(StatusStopped) {
		// "Stopped" is every way a conversation is not running: stopped by
		// the person, its agent ended. Not handed off: that work goes on
		// in another conversation (FoldHistory).
		set("state", "stopped,exited")
	} else {
		set("state", f.Status)
	}
	if !f.Since.IsZero() {
		q.Set("since", f.Since.Format(time.DateOnly))
	}
	switch f.Archived {
	case "only":
		q.Set("status", "archived")
	case "all":
		q.Set("status", "all")
	}
	// The project and the machine are matched here: the workspace names a
	// project by its folder and the Hub's machine by its name, the Hub's
	// records by ids of their own ("p_…", "local"), and a folder that is no
	// repository has no project there at all. Asked by either, the Hub
	// found nothing.
	here := f.Project != "" || f.Device != ""
	if here {
		q.Set("limit", "500")
	}
	var pg struct {
		Conversations []adConvRow `json:"conversations"`
	}
	for page := 0; ; page++ {
		var one struct {
			Conversations []adConvRow `json:"conversations"`
			Next          string      `json:"next"`
		}
		if err := l.agentd.do(ctx, http.MethodGet, "/v1/conversations?"+q.Encode(), nil, &one); err != nil {
			return nil, err
		}
		pg.Conversations = append(pg.Conversations, one.Conversations...)
		if !here || one.Next == "" || page >= 9 {
			break
		}
		q.Set("cursor", one.Next)
	}
	projects := l.convProjects()
	parent := map[string]string{}
	for _, x := range pg.Conversations {
		parent[x.ID] = nonEmpty(x.Parent, x.Origin)
	}
	// A handed-off conversation was taken over by the row that has it as
	// its parent and began as a handoff.
	took := map[string]adConvRow{}
	for _, x := range pg.Conversations {
		if x.Origin == "handoff" && x.Parent != "" {
			took[x.Parent] = x
		}
	}
	rows := make([]ConversationRow, 0, len(pg.Conversations))
	for _, x := range pg.Conversations {
		root := x.ID
		for i := 0; i < 32 && parent[root] != ""; i++ {
			root = parent[root]
		}
		status := Status(x.Status)
		if x.Status == "exited" || x.Status == "handed_off" {
			status = StatusStopped
		}
		pid, pname := projects.of(x)
		device := l.machineName(x.Device)
		if !anyOf(f.Project, pid) || !anyOf(f.Device, device) {
			continue
		}
		// A row's TaskID is its team's id, as the workspace's tasks and
		// agents have it: the Hub's task id (k_…) named no team, and
		// "Clean up finished members' copies" answered "no team k_…".
		program, icon := projects.program(x)
		rows = append(rows, ConversationRow{ID: x.ID, Name: nonEmpty(x.Name, x.Agent), Title: nonEmpty(x.TaskTitle, convTitle(x.Title)), TaskID: nonEmpty(x.Team, x.TaskID),
			Project: pid, ProjectName: pname, Role: Role(x.Role), Program: x.Agent, ProgramName: program, Icon: icon,
			Model: x.Model, ModelIcon: IconFor(x.Model), Device: device, Status: status, Resumable: x.Status == "stopped" || x.Status == "exited", Snippet: SnippetText(x.Snippet), Started: x.Created, Updated: x.Updated,
			Messages: x.Messages, Archived: x.Archived, ParentID: x.Parent, Origin: x.Origin, RootID: root, Children: x.Children,
			SplitFrom: x.Detached, SplitTo: x.DetachedTo, Imported: x.Imported})
		if x.Status == "handed_off" {
			r := &rows[len(rows)-1]
			r.Resumable = false
			if t, ok := took[x.ID]; ok {
				r.HandedTo, r.HandedToName = t.ID, t.Agent
			} else if x.Role == string(RoleHistory) && x.Parent != "" {
				// Hand-off history (the Hub since 0.0.7) sits below the one
				// that took its work over, which may be at work, off this page.
				r.HandedTo = x.Parent
			}
		}
	}
	rows = FoldHistory(rows)
	return rows[:min(len(rows), limit)], nil
}

// convProjects tells a record's project as the workspace has it.
type convProjects struct {
	agent map[string]string  // a conversation's project, by its id
	name  map[string]string  // a project's name, by its id
	progs map[string]Program // the agent programs, by id
}

// program is the name and logo of the program of record x, as the sidebar
// has them.
func (c convProjects) program(x adConvRow) (name, icon string) {
	p := c.progs[x.Agent]
	return nonEmpty(p.Name, x.Agent), nonEmpty(p.Icon, IconFor(x.Agent, x.Model))
}

func (l *Live) convProjects() convProjects {
	l.mu.Lock()
	w := l.seen
	l.mu.Unlock()
	c := convProjects{map[string]string{}, map[string]string{}, map[string]Program{}}
	if w == nil {
		return c
	}
	task := map[string]string{}
	for _, t := range w.Tasks {
		task[t.ID] = t.ProjectID
	}
	for _, a := range w.Agents {
		if p := task[a.TaskID]; p != "" {
			c.agent[a.ID] = p
		}
	}
	for _, p := range w.Projects {
		c.name[p.ID] = p.Name
	}
	for _, p := range w.Programs {
		c.progs[p.ID] = p
	}
	return c
}

// of is record x's project id and name: its conversation's in the
// workspace, else (an archived one) its folder's.
func (c convProjects) of(x adConvRow) (id, name string) {
	id = c.agent[x.ID]
	if id == "" && x.Dir != "" {
		id = "p:" + checkoutOf(x.Dir)
	}
	if id == "" {
		return x.Project, x.ProjectName
	}
	name = nonEmpty(c.name[id], x.ProjectName)
	if name == "" && strings.HasPrefix(id, "p:") {
		name = filepath.Base(strings.TrimPrefix(id, "p:"))
	}
	return id, name
}

// convOp posts one of the record operations and refreshes the board.
func (l *Live) convOp(ctx context.Context, id, op string, body map[string]any) error {
	err := l.agentd.do(ctx, http.MethodPost, convPath(id, op), body, nil)
	l.notify(Change{Kind: "workspace"})
	return err
}

func (l *Live) Split(ctx context.Context, id, projectID string) error {
	return l.convOp(ctx, id, "detach", map[string]any{"project": projectID})
}

func (l *Live) Move(ctx context.Context, id, projectID string) error {
	return l.convOp(ctx, id, "move", map[string]any{"project": projectID})
}

func (l *Live) Attach(ctx context.Context, id, parentID string) error {
	return l.convOp(ctx, id, "attach", map[string]any{"parent": parentID})
}

func (l *Live) Archive(ctx context.Context, id string, archived bool) error {
	return l.convOp(ctx, id, "archive", map[string]any{"archived": archived})
}

func (l *Live) Delete(ctx context.Context, id string) error {
	err := l.agentd.do(ctx, http.MethodDelete, convPath(id, ""), nil, nil)
	l.dropConv(id)
	l.notify(Change{Kind: "workspace"})
	return err
}

// Export renders markdown or json; a share link needs the relay, which
// agentd does not make yet: "link" gives the self-contained HTML page.
func (l *Live) Export(ctx context.Context, id, format string, tree bool) (*ExportResult, error) {
	f := map[string]string{"link": "html"}[format]
	if f == "" {
		f = format
	}
	q := url.Values{"format": {f}, "envelope": {"1"}}
	if tree {
		q.Set("tree", "1")
	}
	var out ExportResult
	err := l.agentd.do(ctx, http.MethodGet, convPath(id, "export")+"?"+q.Encode(), nil, &out)
	return &out, err
}

func (l *Live) Importable(ctx context.Context) ([]ImportCandidate, error) {
	var list []struct {
		ID       string    `json:"id"`
		Source   string    `json:"source"`
		Path     string    `json:"path"`
		Dir      string    `json:"dir"`
		Title    string    `json:"title"`
		Size     int64     `json:"size"`
		Updated  time.Time `json:"updated"`
		Imported string    `json:"imported"`
	}
	if err := l.agentd.do(ctx, http.MethodGet, "/v1/conversations/importable", nil, &list); err != nil {
		return nil, err
	}
	out := make([]ImportCandidate, 0, len(list))
	for _, c := range list {
		if c.Imported != "" {
			continue // already a conversation here
		}
		out = append(out, ImportCandidate{ID: c.ID, Program: c.Source, ProgramName: c.Source, Icon: IconFor(c.Source), Path: c.Path, Dir: c.Dir,
			Title: c.Title, Size: c.Size, Updated: c.Updated})
	}
	return out, nil
}

func (l *Live) Import(ctx context.Context, ids []string) ([]string, error) {
	return l.ImportBatched(ctx, ids, nil)
}

// ImportBatched imports ids ImportBatchSize at a time (see HistoryOps).
func (l *Live) ImportBatched(ctx context.Context, ids []string, progress ImportProgress) ([]string, error) {
	defer l.notify(Change{Kind: "workspace"})
	return ImportInBatches(ctx, ids, ImportBatchSize, progress, func(ctx context.Context, batch []string) ([]string, []string, error) {
		var plan struct {
			Items []struct {
				Session string `json:"session"`
				Action  string `json:"action"`
			} `json:"items"`
			Problems []string `json:"problems"`
		}
		// A batch may read big files: more than the Hub client's short wait.
		if err := l.agentd.doWithin(ctx, importBatchWait, http.MethodPost, "/v1/conversations/import", map[string]any{"ids": batch}, &plan); err != nil {
			return nil, nil, err
		}
		var out []string
		for _, it := range plan.Items {
			if it.Session != "" && it.Action != "skip" {
				out = append(out, it.Session)
			}
		}
		return out, plan.Problems, nil
	})
}

type importError struct{ s string }

func (e *importError) Error() string { return "import: " + e.s }

// archivedSet keeps which sessions are archived or deleted, as the Hub
// last said (GET /v1/conversations/hidden).
type archivedSet struct {
	mu  sync.Mutex
	ids map[string]bool
}

// withoutHidden takes the archived and deleted sessions out of the teams'
// members, and the teams left with none: a team whose launch failed or
// whose conversations were purged has nothing to show.
func withoutHidden(teams []TeamStatus, hidden map[string]bool) []TeamStatus {
	out := make([]TeamStatus, 0, len(teams))
	for _, t := range teams {
		if len(hidden) > 0 {
			t.Members = slices.DeleteFunc(slices.Clone(t.Members), func(m TeamMember) bool { return hidden[m.ID] })
		}
		if len(t.Members) > 0 {
			out = append(out, t)
		}
	}
	return out
}

// archivedIDs is the sessions off the board: archived or deleted. The
// Hub says which on every read, so every device leaves them out at once;
// while it does not answer, the last it said.
func (l *Live) archivedIDs(ctx context.Context) map[string]bool {
	a := &l.archived
	a.mu.Lock()
	defer a.mu.Unlock()
	var r struct {
		IDs []string `json:"ids"`
	}
	if err := l.agentd.do(ctx, http.MethodGet, "/v1/conversations/hidden", nil, &r); err != nil {
		return a.ids
	}
	ids := make(map[string]bool, len(r.IDs))
	for _, id := range r.IDs {
		ids[id] = true
	}
	a.ids = ids
	return ids
}

// convTitle is a conversation's title, none when an older Hub named it
// after a note of Paddock's ("[Paddock team] You have a new message.").
func convTitle(t string) string {
	if IsPaddockNote(t) {
		return ""
	}
	return t
}
