package store

import (
	"database/sql"
	"errors"
	"time"
)

// Rule is an approval rule: requests matching every field set are
// answered with Decision ("allow" or "reject") without asking. Scope
// fields (Agent, Project, Device, Session, Team, Task) say where it
// applies; match fields (Tool, Kind, Command, Dir, URL) what. Command is a
// glob over each simple command ("npm install *"), Dir a directory every
// path must be inside, URL a glob over URLs or a bare host. Empty fields
// match anything. See agentd's rules.go for the matching.
type Rule struct {
	ID       string    `json:"id"`
	Decision string    `json:"decision"`
	Agent    string    `json:"agent,omitempty"`
	Project  string    `json:"project,omitempty"`
	Device   string    `json:"device,omitempty"`
	Session  string    `json:"session,omitempty"`
	Team     string    `json:"team,omitempty"`
	Task     string    `json:"task,omitempty"`
	Tool     string    `json:"tool,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Command  string    `json:"command,omitempty"`
	Dir      string    `json:"dir,omitempty"`
	URL      string    `json:"url,omitempty"`
	Note     string    `json:"note,omitempty"`
	Source   string    `json:"source,omitempty"`   // always (an "always allow" answer), manual, api
	Approval string    `json:"approval,omitempty"` // the approval an "always" answer came from
	Hits     int       `json:"hits"`
	LastUsed time.Time `json:"last_used,omitempty"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
}

const ruleCols = `id, decision, agent, project, device, session, team, task, tool, kind, command, dir, url, note, source, approval, hits, last_used, created, updated`

func scanRule(r scanner) (Rule, error) {
	var x Rule
	var lu, c, u string
	err := r.Scan(&x.ID, &x.Decision, &x.Agent, &x.Project, &x.Device, &x.Session, &x.Team, &x.Task, &x.Tool, &x.Kind,
		&x.Command, &x.Dir, &x.URL, &x.Note, &x.Source, &x.Approval, &x.Hits, &lu, &c, &u)
	if errors.Is(err, sql.ErrNoRows) {
		return x, ErrNotFound
	}
	if lu != "" {
		x.LastUsed = parseTime(lu)
	}
	x.Created, x.Updated = parseTime(c), parseTime(u)
	return x, err
}

// Rules lists the approval rules, oldest first.
func (s *Store) Rules() ([]Rule, error) {
	rows, err := s.db.Query(`SELECT ` + ruleCols + ` FROM approval_rules ORDER BY created, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		x, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// Rule is one rule (ErrNotFound if none).
func (s *Store) Rule(id string) (Rule, error) {
	return scanRule(s.db.QueryRow(`SELECT `+ruleCols+` FROM approval_rules WHERE id=?`, id))
}

// PutRule inserts or replaces a rule (a new id when empty); hits and
// last use are kept on replace.
func (s *Store) PutRule(x Rule) (Rule, error) {
	if x.ID == "" {
		x.ID = NewID("r_")
	}
	if x.Decision == "" {
		x.Decision = "allow"
	}
	n := now()
	if x.Created.IsZero() {
		x.Created = parseTime(n)
	}
	_, err := s.db.Exec(`INSERT INTO approval_rules(`+ruleCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0,'',?,?)
		ON CONFLICT(id) DO UPDATE SET decision=excluded.decision, agent=excluded.agent, project=excluded.project,
			device=excluded.device, session=excluded.session, team=excluded.team, task=excluded.task, tool=excluded.tool,
			kind=excluded.kind, command=excluded.command, dir=excluded.dir, url=excluded.url, note=excluded.note,
			source=CASE WHEN excluded.source<>'' THEN excluded.source ELSE approval_rules.source END, updated=excluded.updated`,
		x.ID, x.Decision, x.Agent, x.Project, x.Device, x.Session, x.Team, x.Task, x.Tool, x.Kind, x.Command, x.Dir, x.URL,
		x.Note, x.Source, x.Approval, ts(x.Created), n)
	if err != nil {
		return x, err
	}
	return s.Rule(x.ID)
}

// DeleteRule removes a rule.
func (s *Store) DeleteRule(id string) error {
	res, err := s.db.Exec(`DELETE FROM approval_rules WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// TouchRule counts a use of a rule.
func (s *Store) TouchRule(id string) error {
	_, err := s.db.Exec(`UPDATE approval_rules SET hits=hits+1, last_used=? WHERE id=?`, now(), id)
	return err
}
