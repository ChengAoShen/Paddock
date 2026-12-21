package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"time"
)

// Recipients a bus message can be addressed to besides a session id.
const (
	ToHuman = "you" // the person at the board
	ToAll   = "*"   // everyone in the team but the sender
)

// AttachmentRef is a file sent with a bus message.
type AttachmentRef struct {
	Hash string `json:"hash"`
	Mime string `json:"mime,omitempty"`
	Name string `json:"name,omitempty"`
	Size int64  `json:"size,omitempty"`
}

// BusMessage is a message on the team bus.
type BusMessage struct {
	ID   int64  `json:"id"`
	Team string `json:"team,omitempty"`
	// FromTeam is the sender's team when it is not Team (a message to an
	// agent of another team, or to an agent on its own): the message is in
	// both teams' feeds (TeamMessages).
	FromTeam    string          `json:"from_team,omitempty"`
	From        string          `json:"from"` // session id or "you"
	FromName    string          `json:"from_name,omitempty"`
	To          string          `json:"to"`   // session id, "you" or "*"
	Kind        string          `json:"kind"` // message | task | report | share | system
	Text        string          `json:"text"`
	Attachments []AttachmentRef `json:"attachments"`
	Created     time.Time       `json:"created"`
	// Recipients and Read are filled in when listing for one recipient.
	Read bool `json:"read,omitempty"`
}

// Send stores a message and puts it in each recipient's inbox.
func (s *Store) Send(m BusMessage, recipients []string) (BusMessage, error) {
	if m.Kind == "" {
		m.Kind = "message"
	}
	if m.Attachments == nil {
		m.Attachments = []AttachmentRef{}
	}
	if m.FromTeam == m.Team {
		m.FromTeam = ""
	}
	m.Created = time.Now().UTC()
	tx, err := s.db.Begin()
	if err != nil {
		return m, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT INTO bus_messages(team_id, from_team, from_id, from_name, to_id, kind, text, attachments, created) VALUES(?,?,?,?,?,?,?,?,?)`,
		m.Team, m.FromTeam, m.From, m.FromName, m.To, m.Kind, m.Text, mustJSON(m.Attachments), ts(m.Created))
	if err != nil {
		return m, err
	}
	m.ID, _ = res.LastInsertId()
	for _, r := range recipients {
		if _, err := tx.Exec(`INSERT OR IGNORE INTO inbox(message_id, recipient) VALUES(?,?)`, m.ID, r); err != nil {
			return m, err
		}
	}
	if err := tx.Commit(); err != nil {
		return m, err
	}
	s.changed()
	return m, nil
}

const busCols = `b.id, b.team_id, b.from_team, b.from_id, b.from_name, b.to_id, b.kind, b.text, b.attachments, b.created`

func scanBus(r scanner, extra ...any) (BusMessage, error) {
	var m BusMessage
	var att, c string
	err := r.Scan(append([]any{&m.ID, &m.Team, &m.FromTeam, &m.From, &m.FromName, &m.To, &m.Kind, &m.Text, &att, &c}, extra...)...)
	if err == nil {
		_ = json.Unmarshal([]byte(att), &m.Attachments)
		m.Created = parseTime(c)
	}
	return m, err
}

// Inbox lists messages for recipient, oldest first; only unread ones
// when unread is set.
func (s *Store) Inbox(recipient string, unread bool) ([]BusMessage, error) {
	q := `SELECT ` + busCols + `, i.read_at FROM inbox i JOIN bus_messages b ON b.id=i.message_id WHERE i.recipient=?`
	if unread {
		q += ` AND i.read_at=''`
	}
	rows, err := s.db.Query(q+` ORDER BY b.id`, recipient)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BusMessage{}
	for rows.Next() {
		var readAt string
		m, err := scanBus(rows, &readAt)
		if err != nil {
			return nil, err
		}
		m.Read = readAt != ""
		out = append(out, m)
	}
	return out, rows.Err()
}

// MarkRead marks messages read for recipient.
func (s *Store) MarkRead(recipient string, ids []int64) error {
	for _, id := range ids {
		if _, err := s.db.Exec(`UPDATE inbox SET read_at=? WHERE recipient=? AND message_id=? AND read_at=''`, now(), recipient, id); err != nil {
			return err
		}
	}
	return nil
}

// MarkUnread puts messages back as unread for recipient (a delivery that
// did not reach the agent).
func (s *Store) MarkUnread(recipient string, ids []int64) error {
	for _, id := range ids {
		if _, err := s.db.Exec(`UPDATE inbox SET read_at='' WHERE recipient=? AND message_id=?`, recipient, id); err != nil {
			return err
		}
	}
	return nil
}

// UnreadRecipients lists recipients with unread messages.
func (s *Store) UnreadRecipients() ([]string, error) {
	rows, err := s.db.Query(`SELECT DISTINCT recipient FROM inbox WHERE read_at=''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var r string
		if rows.Scan(&r) == nil {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}

// TeamMessages lists a team's bus messages after id since, oldest first:
// those under the team and those its agents sent to another team.
func (s *Store) TeamMessages(team string, since int64) ([]BusMessage, error) {
	rows, err := s.db.Query(`SELECT `+busCols+` FROM bus_messages b WHERE (b.team_id=? OR b.from_team=?) AND b.id>? ORDER BY b.id`, team, team, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BusMessage{}
	for rows.Next() {
		m, err := scanBus(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// MoveTeamRecords gives team from's bus messages and deliverables to team
// to (a team merged into another keeps its history there).
func (s *Store) MoveTeamRecords(from, to string) error {
	if from == "" || to == "" || from == to {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{`UPDATE bus_messages SET team_id=? WHERE team_id=?`, `UPDATE bus_messages SET from_team=? WHERE from_team=?`,
		`UPDATE deliverables SET team_id=? WHERE team_id=?`} {
		if _, err := tx.Exec(q, to, from); err != nil {
			return err
		}
	}
	// A message between the two teams is now inside one.
	if _, err := tx.Exec(`UPDATE bus_messages SET from_team='' WHERE from_team=? AND team_id=?`, to, to); err != nil {
		return err
	}
	return tx.Commit()
}

// TeamEvent is one event of a team's stream (bus messages, members
// joining, reports, deliverables, status).
type TeamEvent struct {
	Seq  int64           `json:"seq"`
	Team string          `json:"team"`
	Time time.Time       `json:"time"`
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data,omitempty"`
}

// AddTeamEvent appends an event to a team's stream.
func (s *Store) AddTeamEvent(team, kind string, data any) (TeamEvent, error) {
	e := TeamEvent{Team: team, Time: time.Now().UTC(), Kind: kind, Data: json.RawMessage(mustJSON(data))}
	res, err := s.db.Exec(`INSERT INTO team_events(team_id, time, kind, data) VALUES(?,?,?,?)`, team, ts(e.Time), kind, string(e.Data))
	if err != nil {
		return e, err
	}
	e.Seq, _ = res.LastInsertId()
	s.changed()
	return e, nil
}

// TeamEvents lists a team's events after since.
func (s *Store) TeamEvents(team string, since int64) ([]TeamEvent, error) {
	rows, err := s.db.Query(`SELECT seq, team_id, time, kind, data FROM team_events WHERE team_id=? AND seq>? ORDER BY seq`, team, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TeamEvent{}
	for rows.Next() {
		var e TeamEvent
		var t, d string
		if err := rows.Scan(&e.Seq, &e.Team, &t, &e.Kind, &d); err != nil {
			return nil, err
		}
		e.Time, e.Data = parseTime(t), json.RawMessage(d)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Deliverable is something an agent produced for a person to look at.
type Deliverable struct {
	ID        string `json:"id"`
	Team      string `json:"team,omitempty"`
	Session   string `json:"session,omitempty"`
	Path      string `json:"path,omitempty"` // absolute path when it is a file
	URL       string `json:"url,omitempty"`  // when it is a page somewhere
	Title     string `json:"title,omitempty"`
	Kind      string `json:"kind"`                // image | pdf | html | markdown | diff | text | url | file
	Published string `json:"published,omitempty"` // the gone publish tool's link (old rows)
	// Label is the name the person gave it in Paddock (the file keeps its
	// name); Hidden that they removed it from the list (the file stays).
	Label  string `json:"label,omitempty"`
	Hidden bool   `json:"hidden,omitempty"`
	// Presented: a version was presented by an agent (present, a
	// generated image, an image named in a reply), not only written by a
	// tool. Type is its group for the list's filter (TypeOf).
	Presented bool   `json:"presented"`
	Type      string `json:"type"`
	// Device is the machine of the session that made it ("" or "local":
	// the Hub's); Project the session's project. Missing is set by the
	// list when a file on the Hub's machine is no longer there.
	Device   string    `json:"device,omitempty"`
	Project  string    `json:"project,omitempty"`
	Missing  bool      `json:"missing,omitempty"`
	Latest   int       `json:"latest"`
	Versions []Version `json:"versions,omitempty"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
}

// Version is one version of a deliverable.
type Version struct {
	N       int       `json:"n"`
	Hash    string    `json:"hash,omitempty"`
	Mime    string    `json:"mime,omitempty"`
	Size    int64     `json:"size,omitempty"`
	Source  string    `json:"source,omitempty"` // present | auto | image | message | publish
	Created time.Time `json:"created"`
	// PresentedBy is the session that presented this version (present,
	// image, message), and Presented when.
	PresentedBy string    `json:"presented_by,omitempty"`
	Presented   time.Time `json:"presented,omitzero"`
}

// upgrades reports whether delivering unchanged content with source to
// replaces from: a file a tool wrote ("auto") that the agent then
// presents, generates or names in a reply becomes that, and presenting
// anything not yet presented makes it presented.
func upgrades(from, to string) bool {
	switch {
	case to == "" || to == "auto" || to == from:
		return false
	case to == "present":
		return true
	}
	return from == "auto" || from == ""
}

// AddDeliverable records d with version v. Deliverables are keyed by
// team, session and path (or URL); delivering the same key again adds a
// version unless the content hash is unchanged. It returns the
// deliverable and whether it changed: a version was added, or the
// unchanged latest version was presented (its source upgraded, presenter
// and time recorded).
func (s *Store) AddDeliverable(d Deliverable, v Version) (Deliverable, bool, error) {
	defer s.changed()
	key := d.Path
	if key == "" {
		key = d.URL
	}
	if key == "" {
		return d, false, errors.New("deliverable needs a path or URL")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var id string
	err := s.db.QueryRow(`SELECT id FROM deliverables WHERE team_id=? AND session_id=? AND key=?`, d.Team, d.Session, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		id = NewID("d_")
		if d.Title == "" {
			d.Title = filepath.Base(key)
		}
		if _, err := s.db.Exec(`INSERT INTO deliverables(id, team_id, session_id, key, path, url, title, kind, created, updated) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			id, d.Team, d.Session, key, d.Path, d.URL, d.Title, d.Kind, now(), now()); err != nil {
			return d, false, err
		}
	} else if err != nil {
		return d, false, err
	} else if d.Title != "" {
		_, _ = s.db.Exec(`UPDATE deliverables SET title=? WHERE id=?`, d.Title, id)
	}
	cur, err := s.deliverable(id)
	if err != nil {
		return d, false, err
	}
	presented := ""
	if v.PresentedBy != "" {
		presented = now()
	}
	if len(cur.Versions) > 0 && v.Hash != "" && cur.Versions[0].Hash == v.Hash {
		if !upgrades(cur.Versions[0].Source, v.Source) {
			return cur, false, nil
		}
		if _, err := s.db.Exec(`UPDATE deliverable_versions SET source=?, presented_by=?, presented=? WHERE deliverable_id=? AND n=?`,
			v.Source, v.PresentedBy, presented, id, cur.Versions[0].N); err != nil {
			return cur, false, err
		}
		_, _ = s.db.Exec(`UPDATE deliverables SET updated=? WHERE id=?`, now(), id)
		cur, err = s.deliverable(id)
		return cur, true, err
	}
	v.N = cur.Latest + 1
	if v.Source != "" && v.Source != "auto" {
		// Presented anew with new content: back in the list.
		_, _ = s.db.Exec(`UPDATE deliverables SET hidden='' WHERE id=?`, id)
	}
	if _, err := s.db.Exec(`INSERT INTO deliverable_versions(deliverable_id, n, hash, mime, size, source, created, presented_by, presented) VALUES(?,?,?,?,?,?,?,?,?)`,
		id, v.N, v.Hash, v.Mime, v.Size, v.Source, now(), v.PresentedBy, presented); err != nil {
		return cur, false, err
	}
	_, _ = s.db.Exec(`UPDATE deliverables SET updated=? WHERE id=?`, now(), id)
	cur, err = s.deliverable(id)
	return cur, true, err
}

const delivCols = `d.id, d.team_id, d.session_id, d.path, d.url, d.title, d.kind, d.published, d.created, d.updated, d.label, d.hidden,
	COALESCE(s.device, ''), ` + projectExpr

const delivFrom = ` FROM deliverables d
	LEFT JOIN sessions s ON s.id = d.session_id
	LEFT JOIN teams tm ON tm.id = s.team_id
	LEFT JOIN projects pr ON pr.repo = s.repo AND s.repo != ''`

func scanDeliverable(r scanner) (Deliverable, error) {
	var d Deliverable
	var c, u, hidden string
	err := r.Scan(&d.ID, &d.Team, &d.Session, &d.Path, &d.URL, &d.Title, &d.Kind, &d.Published, &c, &u, &d.Label, &hidden,
		&d.Device, &d.Project)
	d.Created, d.Updated, d.Hidden = parseTime(c), parseTime(u), hidden != ""
	return d, err
}

// Deliverable finds a deliverable with its versions, newest first.
func (s *Store) Deliverable(id string) (Deliverable, error) { return s.deliverable(id) }

func (s *Store) deliverable(id string) (Deliverable, error) {
	d, err := scanDeliverable(s.db.QueryRow(`SELECT `+delivCols+delivFrom+` WHERE d.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return d, fmt.Errorf("deliverable %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return d, err
	}
	rows, err := s.db.Query(`SELECT n, hash, mime, size, source, created, presented_by, presented FROM deliverable_versions WHERE deliverable_id=? ORDER BY n DESC`, id)
	if err != nil {
		return d, err
	}
	defer rows.Close()
	for rows.Next() {
		var v Version
		var c, p string
		if err := rows.Scan(&v.N, &v.Hash, &v.Mime, &v.Size, &v.Source, &c, &v.PresentedBy, &p); err != nil {
			return d, err
		}
		v.Created = parseTime(c)
		if p != "" {
			v.Presented = parseTime(p)
		}
		d.Presented = d.Presented || presentedSource(v.Source)
		d.Versions = append(d.Versions, v)
	}
	if len(d.Versions) > 0 {
		d.Latest = d.Versions[0].N
	}
	d.Type = TypeOf(d)
	return d, rows.Err()
}

// Deliverables lists deliverables, newest first, filtered by team and/or
// session when given. Without a session, the deliverables of
// conversations in the bin or archived are left out. Hidden ones are
// listed (ListDeliverables leaves them out).
func (s *Store) Deliverables(team, session string) ([]Deliverable, error) {
	return s.ListDeliverables(DeliverableFilter{Team: team, Session: session, Hidden: true})
}
