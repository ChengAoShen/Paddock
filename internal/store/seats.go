package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// A seat (位置) is a place on a team (or a conversation of its own): it
// keeps its id while the conversation in it changes. A hand-off puts a new
// conversation in the seat (Succeed); everything that points at an agent
// for good (who delegated a task, who reviews whom, what the person set on
// an agent launched from the Graph) resolves through the seat to the
// conversation there now (Current), so it never goes stale.
//
// A seat's name and role are its current conversation's (they move with a
// hand-off); its team and parent seat are kept here.

// Sleep policies of a seat: when Paddock puts its agent to sleep.
const (
	SleepIdle = "idle" // after the idle time (the default, "")
	SleepDone = "done" // once it reports done (a one-shot delegate)
	SleepKeep = "keep" // never
)

// SeatReview is a review rule on a seat: when its agent reports done, By
// reviews it ("advisor", a seat's id, or "" while a reviewer of Agent on
// Model is still to be started).
type SeatReview struct {
	By     string `json:"by,omitempty"`
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Rounds int    `json:"rounds,omitempty"`
}

// Seat is a place an agent works in.
type Seat struct {
	ID      string `json:"id"`
	Team    string `json:"team,omitempty"`
	Parent  string `json:"parent,omitempty"` // the seat it works under
	Current string `json:"current"`          // the conversation in it now
	// Name and Role are its current conversation's (read, never stored).
	Name string `json:"name,omitempty"`
	Role string `json:"role,omitempty"`
	// Sleep is its sleep policy (Sleep*; "" is idle unless its agent was
	// delegated once: internal/team reclaim.go).
	Sleep string `json:"sleep,omitempty"`
	// NoDelegate: its agent may not delegate (set from the Graph).
	NoDelegate bool        `json:"no_delegate,omitempty"`
	Review     *SeatReview `json:"review,omitempty"`
	Created    time.Time   `json:"created"`
	Updated    time.Time   `json:"updated"`
}

const seatCols = `st.id, st.team_id, st.parent, st.current, COALESCE(c.name, ''), COALESCE(c.role, ''), st.sleep, st.no_delegate, st.review, st.created, st.updated`
const seatFrom = ` FROM seats st LEFT JOIN sessions c ON c.id = st.current`

func scanSeat(r scanner) (Seat, error) {
	var st Seat
	var review, c, u string
	var nd int
	err := r.Scan(&st.ID, &st.Team, &st.Parent, &st.Current, &st.Name, &st.Role, &st.Sleep, &nd, &review, &c, &u)
	st.NoDelegate, st.Created, st.Updated = nd != 0, parseTime(c), parseTime(u)
	if review != "" && review != "null" {
		var rv SeatReview
		if json.Unmarshal([]byte(review), &rv) == nil {
			st.Review = &rv
		}
	}
	return st, err
}

// Seat finds a seat.
func (s *Store) Seat(id string) (Seat, error) {
	st, err := scanSeat(s.db.QueryRow(`SELECT `+seatCols+seatFrom+` WHERE st.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return st, err
}

// TeamSeats lists a team's seats, oldest first.
func (s *Store) TeamSeats(team string) ([]Seat, error) {
	rows, err := s.db.Query(`SELECT `+seatCols+seatFrom+` WHERE st.team_id=? ORDER BY st.created`, team)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Seat{}
	for rows.Next() {
		st, err := scanSeat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// Seated reports whether a session of kind sits in a seat: agents and
// advisors, the ones that can be handed off and pointed at for good.
func Seated(kind string) bool { return kind == KindAgent || kind == KindAdvisor || kind == "" }

// SeatOf is the seat of a session, made for it when it has none yet (a row
// written before seats, or by a path that does not set one). ErrNotFound
// for a session the store does not know or one that sits in no seat
// (Seated).
func (s *Store) SeatOf(session string) (Seat, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, err := s.seatOfLocked(session)
	if err != nil {
		return Seat{}, err
	}
	return s.Seat(id)
}

func (s *Store) seatOfLocked(session string) (string, error) {
	x, err := s.Session(session)
	if err != nil {
		return "", err
	}
	if !Seated(x.Kind) {
		return "", ErrNotFound
	}
	if x.Seat != "" {
		if _, err := s.Seat(x.Seat); err == nil {
			return x.Seat, nil
		}
	}
	parent := ""
	if x.Parent != "" && x.Parent != x.ID && x.Role != RoleHistory {
		if p, err := s.Session(x.Parent); err == nil && Seated(p.Kind) && p.Team == x.Team {
			parent, _ = s.seatOfLocked(p.ID)
		}
	}
	id := NewID("st_")
	t := now()
	return id, s.txLocked(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO seats(id, team_id, parent, current, created, updated) VALUES(?,?,?,?,?,?)`,
			id, x.Team, parent, x.ID, t, t); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE sessions SET seat_id=? WHERE id=?`, id, x.ID)
		return err
	})
}

// placeSeatLocked keeps the seat of x (its current) under the seat of x's
// parent and in x's team, after either changed on the row.
func (s *Store) placeSeatLocked(x Session) {
	var cur string
	if s.db.QueryRow(`SELECT current FROM seats WHERE id=?`, x.Seat).Scan(&cur) != nil || cur != x.ID {
		return
	}
	parent := ""
	if x.Parent != "" && x.Parent != x.ID {
		if p, err := s.Session(x.Parent); err == nil && Seated(p.Kind) && p.Team == x.Team {
			if id, err := s.seatOfLocked(p.ID); err == nil && id != x.Seat {
				parent = id
			}
		}
	}
	_, _ = s.db.Exec(`UPDATE seats SET parent=?, team_id=?, updated=? WHERE id=?`, parent, x.Team, now(), x.Seat)
}

// Current is the conversation in the seat of session now: session itself
// unless it was handed off (then the one that took its work over, after
// any number of hand-offs). "" for a session the store does not know; a
// session in no seat is its own current.
func (s *Store) Current(session string) string {
	if session == "" {
		return ""
	}
	var cur string
	err := s.db.QueryRow(`SELECT COALESCE(st.current, '') FROM sessions x LEFT JOIN seats st ON st.id = x.seat_id WHERE x.id=?`, session).Scan(&cur)
	if err != nil {
		return ""
	}
	if cur != "" {
		return cur
	}
	st, err := s.SeatOf(session)
	if err != nil {
		return session
	}
	return st.Current
}

// RoleHistory is a session's role once it was handed off (internal/team).
const RoleHistory = "history"

// Succeed records that session to took old's work over: to sits in old's
// seat (now its current), old becomes hand-off history under to.
func (s *Store) Succeed(old, to string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	seat, err := s.seatOfLocked(old)
	if err != nil {
		return err
	}
	return s.txLocked(func(tx *sql.Tx) error {
		t := now()
		// the seat to was given when it was written goes, if it has one of its own
		if _, err := tx.Exec(`DELETE FROM seats WHERE current=? AND id != ? AND id = (SELECT seat_id FROM sessions WHERE id=?)`, to, seat, to); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE sessions SET seat_id=?, updated=? WHERE id=?`, seat, t, to); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE sessions SET status=?, role=?, parent_id=?, updated=? WHERE id=?`, StatusHandedOff, RoleHistory, to, t, old); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE seats SET current=?, updated=? WHERE id=?`, to, t, seat)
		return err
	})
}

// JoinSeat puts sessions (a hand-off family) in the seat of current, with
// current in it now; seats left empty go.
func (s *Store) JoinSeat(current string, sessions []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	seat, err := s.seatOfLocked(current)
	if err != nil {
		return err
	}
	return s.txLocked(func(tx *sql.Tx) error {
		t := now()
		if err := execEach(tx, `UPDATE sessions SET seat_id=?, updated=? WHERE id=?`, sessions, seat, t); err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE seats SET current=?, updated=? WHERE id=?`, current, t, seat); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM seats WHERE NOT EXISTS (SELECT 1 FROM sessions x WHERE x.seat_id = seats.id)`)
		return err
	})
}

// UpdateSeat changes a seat (its policies and parent) under the store lock.
func (s *Store) UpdateSeat(id string, fn func(*Seat)) (Seat, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, err := s.Seat(id)
	if err != nil {
		return st, err
	}
	fn(&st)
	st.Updated = time.Now().UTC()
	var review any = ""
	if st.Review != nil {
		b, _ := json.Marshal(st.Review)
		review = string(b)
	}
	nd := 0
	if st.NoDelegate {
		nd = 1
	}
	_, err = s.db.Exec(`UPDATE seats SET team_id=?, parent=?, sleep=?, no_delegate=?, review=?, updated=? WHERE id=?`,
		st.Team, st.Parent, st.Sleep, nd, review, ts(st.Updated), id)
	return st, err
}

// backfillSeats (migration 15) seats every agent and advisor session:
// a hand-off chain (history rows hang below the session that took their
// work over; before 0.0.7, a handed-off session's child that began as its
// hand-off took it) is one seat whose current is the chain's end. What
// was kept elsewhere moves onto the seat: the Graph's rules on an agent
// (kv node/<session>), a once-only delegate's origin (sleep done), and the
// review rules on one agent of a team (teams.settings reviews with an
// "of"). Each seat's parent is the seat of its current's parent.
func backfillSeats(tx *sql.Tx) error {
	type row struct {
		id, team, parent, kind, role, status, origin, settings string
	}
	rows, err := tx.Query(`SELECT id, team_id, parent_id, kind, role, status, origin FROM sessions ORDER BY created`)
	if err != nil {
		return err
	}
	var all []row
	byID := map[string]*row{}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.team, &r.parent, &r.kind, &r.role, &r.status, &r.origin); err != nil {
			rows.Close()
			return err
		}
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range all {
		byID[all[i].id] = &all[i]
	}
	handedOff := func(r *row) bool { return r.status == StatusHandedOff || r.role == RoleHistory }
	// next: who took r's work over (internal/team successor before seats)
	next := map[string]string{}
	for i := range all {
		r := &all[i]
		if !handedOff(r) {
			continue
		}
		if r.role == RoleHistory && r.parent != "" {
			next[r.id] = r.parent
		}
	}
	for i := range all {
		k := &all[i]
		if k.origin != "handoff" || k.parent == "" {
			continue
		}
		if p := byID[k.parent]; p != nil && handedOff(p) && next[p.id] == "" {
			next[p.id] = k.id
		}
	}
	current := func(id string) string {
		seen := map[string]bool{}
		for next[id] != "" && !seen[id] && len(seen) < 64 {
			seen[id] = true
			id = next[id]
		}
		return id
	}
	seatOf := map[string]string{} // session → seat
	seatByCur := map[string]string{}
	t := now()
	for i := range all {
		r := &all[i]
		if !Seated(r.kind) {
			continue
		}
		cur := current(r.id)
		if c := byID[cur]; c == nil || !Seated(c.kind) {
			cur = r.id
		}
		id := seatByCur[cur]
		if id == "" {
			id = NewID("st_")
			seatByCur[cur] = id
			team := ""
			if c := byID[cur]; c != nil {
				team = c.team
			}
			if _, err := tx.Exec(`INSERT INTO seats(id, team_id, parent, current, created, updated) VALUES(?,?,?,?,?,?)`, id, team, "", cur, t, t); err != nil {
				return err
			}
		}
		seatOf[r.id] = id
		if _, err := tx.Exec(`UPDATE sessions SET seat_id=? WHERE id=?`, id, r.id); err != nil {
			return err
		}
	}
	// parents, and a once-only delegate's policy (any conversation of the seat)
	for cur, id := range seatByCur {
		c := byID[cur]
		parent := ""
		if c != nil && c.parent != "" && c.role != RoleHistory {
			if p := byID[c.parent]; p != nil && p.team == c.team && seatOf[p.id] != id {
				parent = seatOf[p.id]
			}
		}
		if _, err := tx.Exec(`UPDATE seats SET parent=? WHERE id=?`, parent, id); err != nil {
			return err
		}
	}
	for i := range all {
		r := &all[i]
		if r.origin == "delegate_once" && seatOf[r.id] != "" {
			if _, err := tx.Exec(`UPDATE seats SET sleep=? WHERE id=? AND sleep=''`, SleepDone, seatOf[r.id]); err != nil {
				return err
			}
		}
	}
	// the Graph's rules (kv node/<session>): the current's win
	kv, err := tx.Query(`SELECT key, value FROM kv WHERE key LIKE 'node/%'`)
	if err != nil {
		return err
	}
	type rule struct {
		Reclaim    string `json:"reclaim"`
		NoDelegate bool   `json:"no_delegate"`
	}
	type nodeRule struct {
		session string
		r       rule
	}
	var nrs []nodeRule
	for kv.Next() {
		var k, v string
		if err := kv.Scan(&k, &v); err != nil {
			kv.Close()
			return err
		}
		var r rule
		if json.Unmarshal([]byte(v), &r) == nil {
			nrs = append(nrs, nodeRule{strings.TrimPrefix(k, "node/"), r})
		}
	}
	kv.Close()
	for _, pass := range []bool{false, true} { // others first, then the currents over them
		for _, nr := range nrs {
			id := seatOf[nr.session]
			if id == "" || (current(nr.session) == nr.session) != pass {
				continue
			}
			nd := 0
			if nr.r.NoDelegate {
				nd = 1
			}
			if _, err := tx.Exec(`UPDATE seats SET sleep=CASE WHEN ?='' THEN sleep ELSE ? END, no_delegate=? WHERE id=?`,
				nr.r.Reclaim, nr.r.Reclaim, nd, id); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(`DELETE FROM kv WHERE key LIKE 'node/%'`); err != nil {
		return err
	}
	// review rules on one agent: onto its seat, By as a seat
	teams, err := tx.Query(`SELECT id, settings FROM teams`)
	if err != nil {
		return err
	}
	type teamRow struct{ id, settings string }
	var trs []teamRow
	for teams.Next() {
		var tr teamRow
		if err := teams.Scan(&tr.id, &tr.settings); err != nil {
			teams.Close()
			return err
		}
		trs = append(trs, tr)
	}
	teams.Close()
	for _, tr := range trs {
		var m map[string]json.RawMessage
		if json.Unmarshal([]byte(tr.settings), &m) != nil || m == nil || len(m["reviews"]) == 0 {
			continue
		}
		var rs []struct {
			Of string `json:"of,omitempty"`
			SeatReview
		}
		if json.Unmarshal(m["reviews"], &rs) != nil {
			continue
		}
		var keep []json.RawMessage
		var orig []json.RawMessage
		_ = json.Unmarshal(m["reviews"], &orig)
		for i, r := range rs {
			id := seatOf[r.Of]
			if r.Of == "" || id == "" {
				if i < len(orig) {
					keep = append(keep, orig[i])
				}
				continue
			}
			rv := r.SeatReview
			if s := seatOf[rv.By]; s != "" {
				rv.By = s
			}
			b, _ := json.Marshal(rv)
			if _, err := tx.Exec(`UPDATE seats SET review=? WHERE id=?`, string(b), id); err != nil {
				return err
			}
		}
		if len(keep) == len(orig) {
			continue
		}
		if len(keep) == 0 {
			delete(m, "reviews")
		} else {
			m["reviews"], _ = json.Marshal(keep)
		}
		b, _ := json.Marshal(m)
		if _, err := tx.Exec(`UPDATE teams SET settings=? WHERE id=?`, string(b), tr.id); err != nil {
			return err
		}
	}
	return nil
}

// txLocked runs fn in one transaction; the caller holds s.mu.
func (s *Store) txLocked(fn func(tx *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}
