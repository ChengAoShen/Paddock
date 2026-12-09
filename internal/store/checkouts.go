package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"time"

	"paddock/internal/worktree"
)

// Checkout is where a project is checked out on a device ("local" is the
// Hub, else a node's name). Rows are filled in when sessions run there
// (source "session"), when Paddock clones the repository for a task
// placed there (source "clone"), or by hand ("manual").
type Checkout struct {
	Project string    `json:"project"`
	Device  string    `json:"device"`
	Path    string    `json:"path"`
	Remote  string    `json:"remote,omitempty"` // the repository's origin URL there
	Source  string    `json:"source,omitempty"`
	Updated time.Time `json:"updated"`
}

// SetCheckout records (or replaces) a project's checkout on a device.
func (s *Store) SetCheckout(c Checkout) error {
	if c.Device == "" {
		c.Device = "local"
	}
	// The same folder by another spelling (macOS: /var/… and /private/var/…,
	// one of them with its links followed) is the checkout already known:
	// its path is kept, and with it where the checkout came from.
	if c.Device == "local" {
		var have string
		if s.db.QueryRow(`SELECT path FROM checkouts WHERE project_id=? AND device=?`, c.Project, c.Device).Scan(&have) == nil && have != c.Path {
			a, errA := filepath.EvalSymlinks(have)
			b, errB := filepath.EvalSymlinks(c.Path)
			if errA == nil && errB == nil && a == b {
				c.Path = have
			}
		}
	}
	_, err := s.db.Exec(`INSERT INTO checkouts(project_id, device, path, remote, remote_key, source, updated) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(project_id, device) DO UPDATE SET path=excluded.path,
			remote=CASE WHEN excluded.remote<>'' THEN excluded.remote ELSE checkouts.remote END,
			remote_key=CASE WHEN excluded.remote_key<>'' THEN excluded.remote_key ELSE checkouts.remote_key END,
			-- a session running in a checkout Paddock cloned (or one set by
			-- hand) keeps that provenance: "session" only tells it was used
			source=CASE WHEN excluded.source='session' AND checkouts.path=excluded.path
				AND checkouts.source IN ('clone','manual') THEN checkouts.source ELSE excluded.source END,
			updated=excluded.updated`,
		c.Project, c.Device, c.Path, c.Remote, worktree.NormalizeRemote(c.Remote), c.Source, now())
	return err
}

// DeleteCheckout forgets a project's checkout on a device.
func (s *Store) DeleteCheckout(project, device string) error {
	_, err := s.db.Exec(`DELETE FROM checkouts WHERE project_id=? AND device=?`, project, device)
	return err
}

const checkoutCols = `project_id, device, path, remote, source, updated`

func scanCheckout(r interface{ Scan(...any) error }) (Checkout, error) {
	var c Checkout
	var u string
	err := r.Scan(&c.Project, &c.Device, &c.Path, &c.Remote, &c.Source, &u)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	c.Updated = parseTime(u)
	return c, err
}

// Checkout is a project's checkout on a device (ErrNotFound if none).
func (s *Store) Checkout(project, device string) (Checkout, error) {
	return scanCheckout(s.db.QueryRow(`SELECT `+checkoutCols+` FROM checkouts WHERE project_id=? AND device=?`, project, device))
}

// CheckoutAt finds the checkout recorded at path on a device.
func (s *Store) CheckoutAt(device, path string) (Checkout, error) {
	return scanCheckout(s.db.QueryRow(`SELECT `+checkoutCols+` FROM checkouts WHERE device=? AND path=? ORDER BY updated DESC LIMIT 1`, device, path))
}

// Checkouts lists the checkouts of a project, or of all projects when
// project is "".
func (s *Store) Checkouts(project string) ([]Checkout, error) {
	q := `SELECT ` + checkoutCols + ` FROM checkouts`
	var args []any
	if project != "" {
		q += ` WHERE project_id=?`
		args = append(args, project)
	}
	rows, err := s.db.Query(q+` ORDER BY project_id, device`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Checkout{}
	for rows.Next() {
		c, err := scanCheckout(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Project reads a project.
func (s *Store) Project(id string) (Project, error) {
	var p Project
	var c string
	err := s.db.QueryRow(`SELECT id, workspace_id, name, repo, created FROM projects WHERE id=?`, id).Scan(&p.ID, &p.Workspace, &p.Name, &p.Repo, &c)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ErrNotFound
	}
	p.Created = parseTime(c)
	return p, err
}

// ProjectByRemote finds the project whose checkouts have this origin URL
// (any spelling of it).
func (s *Store) ProjectByRemote(remote string) (Project, error) {
	key := worktree.NormalizeRemote(remote)
	if key == "" {
		return Project{}, ErrNotFound
	}
	var id string
	err := s.db.QueryRow(`SELECT project_id FROM checkouts WHERE remote_key=? ORDER BY updated LIMIT 1`, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, err
	}
	return s.Project(id)
}

// ProjectForCheckout finds or creates the project a checkout on a device
// belongs to: the one with the same origin URL, else the one of that
// path (Hub paths name projects; another device's path is kept as
// "<device>:<path>"), and records the checkout.
func (s *Store) ProjectForCheckout(device, path, remote, source string) (Project, error) {
	if device == "" {
		device = "local"
	}
	p, err := s.ProjectByRemote(remote)
	if errors.Is(err, ErrNotFound) {
		if c, err2 := s.CheckoutAt(device, path); err2 == nil {
			p, err = s.Project(c.Project)
		}
	}
	if errors.Is(err, ErrNotFound) {
		key := path
		if device != "local" {
			key = device + ":" + path
		}
		p, err = s.ProjectFor(key)
		if err == nil && device != "local" {
			_, _ = s.db.Exec(`UPDATE projects SET name=? WHERE id=?`, filepath.Base(path), p.ID)
			p.Name = filepath.Base(path)
		}
	}
	if err != nil {
		return p, err
	}
	return p, s.SetCheckout(Checkout{Project: p.ID, Device: device, Path: path, Remote: remote, Source: source})
}
