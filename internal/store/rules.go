package store

import (
	"database/sql"
	"errors"

	"paddock/internal/approvalrule"
)

// ApprovalRule is an approval rule (approvalrule.Rule; agentd matches them).
type ApprovalRule = approvalrule.Rule

const ruleCols = `id, decision, agent, project, device, session, team, task, tool, kind, command, dir, url, note, source, approval, hits, last_used, created, updated`

func scanRule(r scanner) (ApprovalRule, error) {
	var x ApprovalRule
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
func (s *Store) ApprovalRules() ([]ApprovalRule, error) {
	rows, err := s.db.Query(`SELECT ` + ruleCols + ` FROM approval_rules ORDER BY created, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ApprovalRule{}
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
func (s *Store) ApprovalRule(id string) (ApprovalRule, error) {
	return scanRule(s.db.QueryRow(`SELECT `+ruleCols+` FROM approval_rules WHERE id=?`, id))
}

// PutRule inserts or replaces a rule (a new id when empty); hits and
// last use are kept on replace.
func (s *Store) PutApprovalRule(x ApprovalRule) (ApprovalRule, error) {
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
	return s.ApprovalRule(x.ID)
}

// DeleteRule removes a rule.
func (s *Store) DeleteApprovalRule(id string) error {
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
func (s *Store) TouchApprovalRule(id string) error {
	_, err := s.db.Exec(`UPDATE approval_rules SET hits=hits+1, last_used=? WHERE id=?`, now(), id)
	return err
}
