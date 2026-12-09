package workflow

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // database/sql driver "sqlite"
)

// The engine keeps its own small database, Home/workflows.db (WAL, one
// connection, written only when something changes), so its schema evolves
// without touching internal/store's migrations. Runs point at the store's
// teams and sessions by id.

// ErrNotFound is returned for a missing row.
var ErrNotFound = errors.New("not found")

var migrations = []string{
	// 1
	`
CREATE TABLE workflows (id TEXT PRIMARY KEY, def TEXT NOT NULL, created TEXT NOT NULL, updated TEXT NOT NULL);
CREATE TABLE runs (
	id TEXT PRIMARY KEY, workflow TEXT NOT NULL DEFAULT '', kind TEXT NOT NULL, name TEXT NOT NULL DEFAULT '',
	project TEXT NOT NULL DEFAULT '', team TEXT NOT NULL DEFAULT '', schedule TEXT NOT NULL DEFAULT '', trigger_id TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL, data TEXT NOT NULL, started TEXT NOT NULL, updated TEXT NOT NULL);
CREATE INDEX runs_status ON runs(status);
CREATE INDEX runs_schedule ON runs(schedule, started);
CREATE INDEX runs_trigger ON runs(trigger_id, started);
CREATE INDEX runs_team ON runs(team);
CREATE TABLE schedules (id TEXT PRIMARY KEY, data TEXT NOT NULL, created TEXT NOT NULL, updated TEXT NOT NULL);
CREATE TABLE triggers (id TEXT PRIMARY KEY, data TEXT NOT NULL, created TEXT NOT NULL, updated TEXT NOT NULL);
CREATE TABLE approvals (id TEXT PRIMARY KEY, run TEXT NOT NULL, data TEXT NOT NULL, created TEXT NOT NULL);
`,
	// 2: rules (schedules and triggers become rules in Engine.migrate,
	// keeping their ids; their runs point at the rule).
	`
CREATE TABLE rules (id TEXT PRIMARY KEY, data TEXT NOT NULL, created TEXT NOT NULL, updated TEXT NOT NULL);
ALTER TABLE runs ADD COLUMN rule TEXT NOT NULL DEFAULT '';
UPDATE runs SET rule = CASE WHEN schedule != '' THEN schedule ELSE trigger_id END;
CREATE INDEX runs_rule ON runs(rule, started);
`,
}

type db struct{ *sql.DB }

func openDB(path string) (*db, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	d, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(1)
	var v int
	if err := d.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		d.Close()
		return nil, err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := d.Begin()
		if err != nil {
			d.Close()
			return nil, err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			d.Close()
			return nil, fmt.Errorf("workflows.db migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version=%d`, i+1)); err != nil {
			tx.Rollback()
			d.Close()
			return nil, err
		}
		if err := tx.Commit(); err != nil {
			d.Close()
			return nil, err
		}
	}
	return &db{d}, nil
}

func newID(prefix string) string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseTS(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

// ---- workflows (saved templates) ----

func (d *db) putWorkflow(def Definition) error {
	b, _ := json.Marshal(def)
	_, err := d.Exec(`INSERT INTO workflows(id, def, created, updated) VALUES(?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET def=excluded.def, updated=excluded.updated`, def.ID, string(b), ts(def.Created), ts(def.Updated))
	return err
}

func (d *db) workflow(id string) (Definition, error) {
	var s string
	err := d.QueryRow(`SELECT def FROM workflows WHERE id=?`, id).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return Definition{}, ErrNotFound
	}
	var def Definition
	if err == nil {
		err = json.Unmarshal([]byte(s), &def)
	}
	return def, err
}

func (d *db) workflows() ([]Definition, error) {
	rows, err := d.Query(`SELECT def FROM workflows ORDER BY created`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Definition
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		var def Definition
		if json.Unmarshal([]byte(s), &def) == nil {
			out = append(out, def)
		}
	}
	return out, rows.Err()
}

func (d *db) deleteRow(table, id string) error {
	res, err := d.Exec(`DELETE FROM `+table+` WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- runs ----

func (d *db) putRun(r *Run) error {
	b, _ := json.Marshal(r)
	_, err := d.Exec(`INSERT INTO runs(id, workflow, kind, name, project, team, schedule, trigger_id, rule, status, data, started, updated)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET team=excluded.team, rule=excluded.rule, status=excluded.status, data=excluded.data, updated=excluded.updated`,
		r.ID, r.Workflow, r.Kind, r.Name, r.Project, r.Team, r.Schedule, r.Trigger, r.ruleID(), r.Status, string(b), ts(r.Started), ts(r.Updated))
	return err
}

// ruleID is the rule that started the run: a run of a schedule or
// trigger saved before there were rules has the rule of the same id.
func (r *Run) ruleID() string { return firstNonEmpty(r.Rule, r.Schedule, r.Trigger) }

func (d *db) run(id string) (*Run, error) {
	var s string
	err := d.QueryRow(`SELECT data FROM runs WHERE id=?`, id).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var r Run
	err = json.Unmarshal([]byte(s), &r)
	r.Rule = r.ruleID()
	return &r, err
}

// RunFilter selects runs for the history.
type RunFilter struct {
	Workflow, Rule, Status, Team, Project string
	Limit                                 int
}

func (d *db) runs(f RunFilter) ([]*Run, error) {
	q := `SELECT data FROM runs WHERE 1=1`
	var args []any
	for _, c := range []struct{ col, v string }{{"workflow", f.Workflow}, {"rule", f.Rule},
		{"status", f.Status}, {"team", f.Team}, {"project", f.Project}} {
		if c.v != "" {
			q += " AND " + c.col + "=?"
			args = append(args, c.v)
		}
	}
	if f.Limit <= 0 {
		f.Limit = 100
	}
	q += fmt.Sprintf(" ORDER BY started DESC LIMIT %d", f.Limit)
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Run{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		var r Run
		if json.Unmarshal([]byte(s), &r) == nil {
			r.Rule = r.ruleID()
			out = append(out, &r)
		}
	}
	return out, rows.Err()
}

// ---- rules, approvals: JSON rows ----

func (d *db) putJSON(table, id string, v any, created time.Time) error {
	b, _ := json.Marshal(v)
	_, err := d.Exec(`INSERT INTO `+table+`(id, data, created, updated) VALUES(?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET data=excluded.data, updated=excluded.updated`, id, string(b), ts(created), ts(time.Now()))
	return err
}

func (d *db) getJSON(table, id string, v any) error {
	var s string
	err := d.QueryRow(`SELECT data FROM `+table+` WHERE id=?`, id).Scan(&s)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(s), v)
}

func listJSON[T any](d *db, table string) ([]T, error) {
	rows, err := d.Query(`SELECT data FROM ` + table + ` ORDER BY created`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		var v T
		if json.Unmarshal([]byte(s), &v) == nil {
			out = append(out, v)
		}
	}
	return out, rows.Err()
}

func (d *db) putApproval(p Pending) error {
	b, _ := json.Marshal(p)
	_, err := d.Exec(`INSERT OR REPLACE INTO approvals(id, run, data, created) VALUES(?,?,?,?)`, p.ID, p.Run, string(b), ts(p.Created))
	return err
}
