package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"time"
)

// DefaultWorkspace is the workspace of this Hub.
const DefaultWorkspace = "local"

// Project is a code repository.
type Project struct {
	ID        string    `json:"id"`
	Workspace string    `json:"workspace"`
	Name      string    `json:"name"`
	Repo      string    `json:"repo"`
	Created   time.Time `json:"created"`
}

// Task is one thing to get done in a project.
type Task struct {
	ID          string    `json:"id"`
	Project     string    `json:"project,omitempty"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	Status      string    `json:"status"`
	Branch      string    `json:"branch,omitempty"`
	Created     time.Time `json:"created"`
	Updated     time.Time `json:"updated"`
}

// Team is the agents working on a task.
type Team struct {
	ID       string          `json:"id"`
	Task     string          `json:"task,omitempty"`
	Name     string          `json:"name,omitempty"`
	Template string          `json:"template"`
	Lead     string          `json:"lead,omitempty"`
	Status   string          `json:"status"`
	Settings json.RawMessage `json:"settings,omitempty"`
	Created  time.Time       `json:"created"`
	Updated  time.Time       `json:"updated"`
}

// Session kinds.
const (
	KindAgent    = "agent"    // an agentd session
	KindSubagent = "subagent" // opened by an agent itself (e.g. Claude Code's Task)
	// KindSide is a side thread: an agentd session answering side questions
	// about another's work (agentd.Meta.SideOf). It is in no list.
	KindSide = "side"
	// KindSecretary is the Hub's secretary: an agentd session overseeing
	// the Hub for the person (agentd.Meta.Role). It is in no list either.
	KindSecretary = "secretary"
	// KindAdvisor is a team's advisor: an agentd session of the team
	// (agentd.Meta.Role "advisor") that reads and advises, never a
	// teammate that takes tasks. It is in no list of conversations.
	KindAdvisor = "advisor"
)

// Where a session's name came from, in order of precedence: a name the
// person set is never replaced; the others only by the person (or a
// fallback by the generated name, once).
const (
	NameUser     = "user"     // set by the person
	NameDelegate = "delegate" // given by the delegating agent
	NameAuto     = "auto"     // generated from the task description
	NameSubagent = "subagent" // from an internal sub-agent's type / description
	NameFallback = "fallback" // "工作 Agent N"
	NameSystem   = "system"   // Paddock's own (lead, merger, fork)
)

// Session is an agent session (or a sub-agent) in the tree.
type Session struct {
	ID     string `json:"id"`
	Team   string `json:"team,omitempty"`
	Parent string `json:"parent,omitempty"` // delegating, forked-from or owning session
	Kind   string `json:"kind"`
	Role   string `json:"role,omitempty"` // lead, worker, subagent, ...
	Name   string `json:"name,omitempty"` // name inside the team
	// NameSource says where Name came from (NameUser, NameDelegate,
	// NameAuto, NameSubagent, NameFallback, NameSystem); see
	// internal/team's naming.
	NameSource string `json:"name_source,omitempty"`
	// DelegatedBy is the session that delegated this one's task ("you"
	// for the person); TaskText is that task as it was given.
	DelegatedBy string `json:"delegated_by,omitempty"`
	TaskText    string `json:"task,omitempty"`
	Agent       string `json:"agent,omitempty"`
	Model       string `json:"model,omitempty"`
	Device      string `json:"device,omitempty"`
	Dir         string `json:"dir,omitempty"`
	Repo        string `json:"repo,omitempty"`
	// Worktree and Branch are set when the session has its own worktree.
	Worktree string `json:"worktree,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Title    string `json:"title,omitempty"`
	Status   string `json:"status,omitempty"`
	// Head is the current leaf of the conversation tree.
	Head string `json:"head,omitempty"`
	// ForkedFrom is the message this session was forked from; Origin says
	// how it came to be: delegate, fork, split, handoff, merge, ...
	ForkedFrom    string    `json:"forked_from,omitempty"`
	Origin        string    `json:"origin,omitempty"`
	ToolCall      string    `json:"tool_call,omitempty"` // sub-agents: the tool call that opened it
	ReportStatus  string    `json:"report_status,omitempty"`
	ReportSummary string    `json:"report_summary,omitempty"`
	ImportedSeq   int64     `json:"-"`
	Created       time.Time `json:"created"`
	Updated       time.Time `json:"updated"`
}

// Workspace makes sure the default workspace exists and returns its id.
func (s *Store) Workspace() (string, error) {
	_, err := s.db.Exec(`INSERT OR IGNORE INTO workspaces(id, name, created) VALUES(?, 'This computer', ?)`, DefaultWorkspace, now())
	return DefaultWorkspace, err
}

// ProjectFor finds the project of a repository, creating it.
func (s *Store) ProjectFor(repo string) (Project, error) {
	ws, err := s.Workspace()
	if err != nil {
		return Project{}, err
	}
	if _, err := s.db.Exec(`INSERT OR IGNORE INTO projects(id, workspace_id, name, repo, created) VALUES(?,?,?,?,?)`,
		NewID("p_"), ws, filepath.Base(repo), repo, now()); err != nil {
		return Project{}, err
	}
	return scanProject(s.db.QueryRow(`SELECT `+projectCols+` FROM projects WHERE repo=?`, repo))
}

const projectCols = `id, workspace_id, name, repo, created`

func scanProject(r scanner) (Project, error) {
	var p Project
	var c string
	err := r.Scan(&p.ID, &p.Workspace, &p.Name, &p.Repo, &c)
	p.Created = parseTime(c)
	return p, err
}

// Projects lists the projects.
func (s *Store) Projects() ([]Project, error) {
	rows, err := s.db.Query(`SELECT ` + projectCols + ` FROM projects ORDER BY created`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CreateTask records a task; ID and times are filled in when empty.
func (s *Store) CreateTask(t Task) (Task, error) {
	if t.ID == "" {
		t.ID = NewID("k_")
	}
	if t.Status == "" {
		t.Status = "open"
	}
	t.Created, t.Updated = time.Now().UTC(), time.Now().UTC()
	var project any
	if t.Project != "" {
		project = t.Project
	}
	_, err := s.db.Exec(`INSERT INTO tasks(id, project_id, title, description, status, branch, created, updated) VALUES(?,?,?,?,?,?,?,?)`,
		t.ID, project, t.Title, t.Description, t.Status, t.Branch, ts(t.Created), ts(t.Updated))
	return t, err
}

// UpdateTask sets a task's status and branch.
func (s *Store) UpdateTask(id, status, branch string) error {
	_, err := s.db.Exec(`UPDATE tasks SET status=COALESCE(NULLIF(?, ''), status), branch=COALESCE(NULLIF(?, ''), branch), updated=? WHERE id=?`,
		status, branch, now(), id)
	return err
}

// Tasks lists tasks, newest first; project "" means all.
func (s *Store) Tasks(project string) ([]Task, error) {
	q := `SELECT id, COALESCE(project_id, ''), title, description, status, branch, created, updated FROM tasks`
	var args []any
	if project != "" {
		q += ` WHERE project_id=?`
		args = append(args, project)
	}
	rows, err := s.db.Query(q+` ORDER BY created DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Task finds a task.
func (s *Store) Task(id string) (Task, error) {
	t, err := scanTask(s.db.QueryRow(`SELECT id, COALESCE(project_id, ''), title, description, status, branch, created, updated FROM tasks WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return t, err
}

type scanner interface{ Scan(...any) error }

func scanTask(r scanner) (Task, error) {
	var t Task
	var c, u string
	err := r.Scan(&t.ID, &t.Project, &t.Title, &t.Description, &t.Status, &t.Branch, &c, &u)
	t.Created, t.Updated = parseTime(c), parseTime(u)
	return t, err
}

// CreateTeam records a team.
func (s *Store) CreateTeam(t Team) (Team, error) {
	if t.ID == "" {
		t.ID = NewID("t_")
	}
	if t.Status == "" {
		t.Status = "active"
	}
	if t.Template == "" {
		t.Template = "single"
	}
	if len(t.Settings) == 0 {
		t.Settings = json.RawMessage("{}")
	}
	t.Created, t.Updated = time.Now().UTC(), time.Now().UTC()
	var task any
	if t.Task != "" {
		task = t.Task
	}
	_, err := s.db.Exec(`INSERT INTO teams(id, task_id, name, template, lead_session, status, settings, created, updated) VALUES(?,?,?,?,?,?,?,?,?)`,
		t.ID, task, t.Name, t.Template, t.Lead, t.Status, string(t.Settings), ts(t.Created), ts(t.Updated))
	return t, err
}

const teamCols = `id, COALESCE(task_id, ''), name, template, lead_session, status, settings, created, updated`

func scanTeam(r scanner) (Team, error) {
	var t Team
	var settings, c, u string
	err := r.Scan(&t.ID, &t.Task, &t.Name, &t.Template, &t.Lead, &t.Status, &settings, &c, &u)
	t.Settings, t.Created, t.Updated = json.RawMessage(settings), parseTime(c), parseTime(u)
	return t, err
}

// Team finds a team.
func (s *Store) Team(id string) (Team, error) {
	t, err := scanTeam(s.db.QueryRow(`SELECT `+teamCols+` FROM teams WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return t, err
}

// Teams lists teams, newest first.
func (s *Store) Teams() ([]Team, error) {
	rows, err := s.db.Query(`SELECT ` + teamCols + ` FROM teams ORDER BY created DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Team{}
	for rows.Next() {
		t, err := scanTeam(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ErrTeamInUse: a team with conversations is not deleted.
var ErrTeamInUse = errors.New("the team has conversations")

// DeleteTeam removes a team that has no conversations (one whose start
// failed): its record, events, messages and deliverables, and its task
// when no other team works on it.
func (s *Store) DeleteTeam(id string) error {
	return s.inTx(func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM sessions WHERE team_id=?`, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrTeamInUse
		}
		var task string
		if err := tx.QueryRow(`SELECT COALESCE(task_id, '') FROM teams WHERE id=?`, id).Scan(&task); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		for _, q := range []string{
			`DELETE FROM inbox WHERE message_id IN (SELECT id FROM bus_messages WHERE team_id=?)`,
			`DELETE FROM bus_messages WHERE team_id=?`,
			`DELETE FROM team_events WHERE team_id=?`,
			`DELETE FROM deliverable_versions WHERE deliverable_id IN (SELECT id FROM deliverables WHERE team_id=?)`,
			`DELETE FROM deliverables WHERE team_id=?`,
			`DELETE FROM teams WHERE id=?`,
		} {
			if _, err := tx.Exec(q, id); err != nil {
				return err
			}
		}
		if task != "" {
			if _, err := tx.Exec(`DELETE FROM tasks WHERE id=? AND NOT EXISTS (SELECT 1 FROM teams WHERE task_id=?)`, task, task); err != nil {
				return err
			}
		}
		return nil
	})
}

// UpdateTeam changes a team under the store lock.
func (s *Store) UpdateTeam(id string, fn func(*Team)) (Team, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.Team(id)
	if err != nil {
		return t, err
	}
	fn(&t)
	t.Updated = time.Now().UTC()
	_, err = s.db.Exec(`UPDATE teams SET name=?, template=?, lead_session=?, status=?, settings=?, updated=? WHERE id=?`,
		t.Name, t.Template, t.Lead, t.Status, string(t.Settings), ts(t.Updated), id)
	return t, err
}

const sessionCols = `id, team_id, parent_id, kind, role, name, agent, model, device, dir, repo, worktree, branch, title, status,
	head_message, forked_from, origin, tool_call, report_status, report_summary, imported_seq, created, updated,
	name_source, delegated_by, task`

func scanSession(r scanner) (Session, error) {
	var x Session
	var c, u string
	err := r.Scan(&x.ID, &x.Team, &x.Parent, &x.Kind, &x.Role, &x.Name, &x.Agent, &x.Model, &x.Device, &x.Dir, &x.Repo,
		&x.Worktree, &x.Branch, &x.Title, &x.Status, &x.Head, &x.ForkedFrom, &x.Origin, &x.ToolCall, &x.ReportStatus,
		&x.ReportSummary, &x.ImportedSeq, &c, &u, &x.NameSource, &x.DelegatedBy, &x.TaskText)
	x.Created, x.Updated = parseTime(c), parseTime(u)
	return x, err
}

// PutSession inserts or replaces a session row.
func (s *Store) PutSession(x Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.putSession(x)
}

func (s *Store) putSession(x Session) error {
	if x.Kind == "" {
		x.Kind = KindAgent
	}
	if x.Device == "" {
		x.Device = "local"
	}
	if x.Created.IsZero() {
		x.Created = time.Now().UTC()
	}
	x.Updated = time.Now().UTC()
	_, err := s.db.Exec(`INSERT INTO sessions(`+sessionCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET team_id=excluded.team_id, parent_id=excluded.parent_id, kind=excluded.kind,
		role=excluded.role, name=excluded.name, agent=excluded.agent, model=excluded.model, device=excluded.device,
		dir=excluded.dir, repo=excluded.repo, worktree=excluded.worktree, branch=excluded.branch, title=excluded.title,
		status=excluded.status, head_message=excluded.head_message, forked_from=excluded.forked_from, origin=excluded.origin,
		tool_call=excluded.tool_call, report_status=excluded.report_status, report_summary=excluded.report_summary,
		imported_seq=excluded.imported_seq, updated=excluded.updated, name_source=excluded.name_source,
		delegated_by=excluded.delegated_by, task=excluded.task`,
		x.ID, x.Team, x.Parent, x.Kind, x.Role, x.Name, x.Agent, x.Model, x.Device, x.Dir, x.Repo, x.Worktree, x.Branch,
		x.Title, x.Status, x.Head, x.ForkedFrom, x.Origin, x.ToolCall, x.ReportStatus, x.ReportSummary, x.ImportedSeq,
		ts(x.Created), ts(x.Updated), x.NameSource, x.DelegatedBy, x.TaskText)
	return err
}

// Session finds a session.
func (s *Store) Session(id string) (Session, error) {
	x, err := scanSession(s.db.QueryRow(`SELECT `+sessionCols+` FROM sessions WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return x, err
}

// UpdateSession changes a session under the store lock; a missing session
// starts from {ID: id}.
func (s *Store) UpdateSession(id string, fn func(*Session)) (Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x, err := s.Session(id)
	if errors.Is(err, ErrNotFound) {
		x, err = Session{ID: id}, nil
	}
	if err != nil {
		return x, err
	}
	fn(&x)
	return x, s.putSession(x)
}

func (s *Store) sessionsWhere(where string, args ...any) ([]Session, error) {
	rows, err := s.db.Query(`SELECT `+sessionCols+` FROM sessions WHERE `+where+` ORDER BY created`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		x, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// TeamSessions lists a team's sessions (sub-agents included), oldest first.
func (s *Store) TeamSessions(team string) ([]Session, error) {
	return s.sessionsWhere(`team_id=?`, team)
}

// Children lists the sessions whose parent is id.
func (s *Store) Children(id string) ([]Session, error) { return s.sessionsWhere(`parent_id=?`, id) }

// Sessions lists the sessions on the lists: archived and deleted (not yet
// purged) rows are left out (Hidden lists those).
func (s *Store) Sessions() ([]Session, error) {
	return s.sessionsWhere(`archived = '' AND deleted = ''`)
}

// AllSessions lists every session row, archived and deleted ones too: for
// housekeeping that must see them (worktrees, hand-off families, background
// sub-agents).
func (s *Store) AllSessions() ([]Session, error) { return s.sessionsWhere(`1=1`) }
