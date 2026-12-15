package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// Delegation is one task given to an agent (internal/team delegate):
// its id goes with the task and comes back with the report on it, so a
// late report on an old task never closes a newer one. The last report
// on it (status, summary, changed files, deliverables) is kept here for
// the report page.
type Delegation struct {
	ID      int64  `json:"id"`
	Session string `json:"session"` // the agent doing it
	By      string `json:"by"`      // who gave it: a session id or "you"
	Team    string `json:"team,omitempty"`
	Task    string `json:"task"`
	// Status is the last report's: "" while none came, else working,
	// done, failed or blocked.
	Status       string       `json:"status"`
	Summary      string       `json:"summary"`
	Files        []ReportFile `json:"files"`
	Deliverables []ReportItem `json:"deliverables"`
	Branch       string       `json:"branch,omitempty"`
	Message      int64        `json:"message,omitempty"` // the last report's bus message
	Created      time.Time    `json:"created"`
	Updated      time.Time    `json:"updated"`
	Reported     time.Time    `json:"reported"` // zero while none came
}

// Open says the task is not over: no report yet, or one that is not
// done or failed.
func (d Delegation) Open() bool { return d.Status != "done" && d.Status != "failed" }

// ReportFile is a file a task changed; Added and Removed are lines (0
// when only the agent named it).
type ReportFile struct {
	Path    string `json:"path"`
	Added   int    `json:"added,omitempty"`
	Removed int    `json:"removed,omitempty"`
}

// ReportItem is something a task delivered: a deliverable it presented
// (Deliverable is its id), a file or a URL.
type ReportItem struct {
	Title       string `json:"title,omitempty"`
	Path        string `json:"path,omitempty"`
	URL         string `json:"url,omitempty"`
	Deliverable string `json:"deliverable,omitempty"`
}

const delegationCols = `id, session_id, by_id, team_id, task, status, summary, files, deliverables, branch, message_id, created, updated, reported`

func scanDelegation(r scanner) (Delegation, error) {
	var d Delegation
	var files, items, c, u, rep string
	err := r.Scan(&d.ID, &d.Session, &d.By, &d.Team, &d.Task, &d.Status, &d.Summary, &files, &items, &d.Branch, &d.Message, &c, &u, &rep)
	if err != nil {
		return d, err
	}
	_ = json.Unmarshal([]byte(files), &d.Files)
	_ = json.Unmarshal([]byte(items), &d.Deliverables)
	if d.Files == nil {
		d.Files = []ReportFile{}
	}
	if d.Deliverables == nil {
		d.Deliverables = []ReportItem{}
	}
	d.Created, d.Updated = parseTime(c), parseTime(u)
	if rep != "" {
		d.Reported = parseTime(rep)
	}
	return d, nil
}

// CreateDelegation records a task given to d.Session.
func (s *Store) CreateDelegation(d Delegation) (Delegation, error) {
	if d.Session == "" {
		return d, errors.New("delegation: no session")
	}
	d.Created = time.Now().UTC()
	d.Updated = d.Created
	if d.Files == nil {
		d.Files = []ReportFile{}
	}
	if d.Deliverables == nil {
		d.Deliverables = []ReportItem{}
	}
	res, err := s.db.Exec(`INSERT INTO delegations(session_id, by_id, team_id, task, status, summary, files, deliverables, branch, message_id, created, updated, reported) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		d.Session, d.By, d.Team, d.Task, d.Status, d.Summary, mustJSON(d.Files), mustJSON(d.Deliverables), d.Branch, d.Message,
		ts(d.Created), ts(d.Updated), repTS(d.Reported))
	if err != nil {
		return d, err
	}
	d.ID, _ = res.LastInsertId()
	return d, nil
}

func repTS(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return ts(t)
}

// Delegation is one task by id.
func (s *Store) Delegation(id int64) (Delegation, error) {
	d, err := scanDelegation(s.db.QueryRow(`SELECT `+delegationCols+` FROM delegations WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, ErrNotFound
	}
	return d, err
}

// DelegationQuery selects tasks; empty fields select all.
type DelegationQuery struct {
	Session string
	Team    string
	// By: only tasks this session gave.
	By string
	// Open: only tasks not over; Reported: only ones with a report.
	Open, Reported bool
	// Before: only ids below it (paging back); Limit: at most this many
	// (default 100), newest first.
	Before int64
	Limit  int
}

// Delegations lists tasks, newest first.
func (s *Store) Delegations(q DelegationQuery) ([]Delegation, error) {
	var where []string
	var args []any
	if q.Session != "" {
		where, args = append(where, `session_id=?`), append(args, q.Session)
	}
	if q.Team != "" {
		where, args = append(where, `team_id=?`), append(args, q.Team)
	}
	if q.By != "" {
		where, args = append(where, `by_id=?`), append(args, q.By)
	}
	if q.Open {
		where = append(where, `status NOT IN ('done','failed')`)
	}
	if q.Reported {
		where = append(where, `reported != ''`)
	}
	if q.Before > 0 {
		where, args = append(where, `id < ?`), append(args, q.Before)
	}
	sqlq := `SELECT ` + delegationCols + ` FROM delegations`
	if len(where) > 0 {
		sqlq += ` WHERE ` + strings.Join(where, ` AND `)
	}
	if q.Limit <= 0 {
		q.Limit = 100
	}
	sqlq += ` ORDER BY id DESC LIMIT ?`
	args = append(args, q.Limit)
	rows, err := s.db.Query(sqlq, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Delegation{}
	for rows.Next() {
		d, err := scanDelegation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// UpdateDelegation changes a task with fn and saves it.
func (s *Store) UpdateDelegation(id int64, fn func(*Delegation)) (Delegation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d, err := s.Delegation(id)
	if err != nil {
		return d, err
	}
	fn(&d)
	d.ID = id
	d.Updated = time.Now().UTC()
	_, err = s.db.Exec(`UPDATE delegations SET session_id=?, by_id=?, team_id=?, task=?, status=?, summary=?, files=?, deliverables=?, branch=?, message_id=?, updated=?, reported=? WHERE id=?`,
		d.Session, d.By, d.Team, d.Task, d.Status, d.Summary, mustJSON(nonNilFiles(d.Files)), mustJSON(nonNilItems(d.Deliverables)), d.Branch, d.Message,
		ts(d.Updated), repTS(d.Reported), id)
	return d, err
}

func nonNilFiles(f []ReportFile) []ReportFile {
	if f == nil {
		return []ReportFile{}
	}
	return f
}

func nonNilItems(f []ReportItem) []ReportItem {
	if f == nil {
		return []ReportItem{}
	}
	return f
}
