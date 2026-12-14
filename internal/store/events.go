package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Event start policies (when the planner/workflow should kick off work).
const (
	EventStartNow            = "now"
	EventStartWhenQuota      = "when_quota"
	EventStartBeforeDeadline = "before_deadline"
)

// Event statuses.
const (
	EventPending   = "pending"
	EventScheduled = "scheduled"
	EventRunning   = "running"
	EventReview    = "review"
	EventDone      = "done"
	EventAtRisk    = "at_risk"
	EventCanceled  = "canceled"
	// EventFailed: firing it started nothing (its target agent is gone,
	// the run could not start) or its run failed; Error says why.
	EventFailed = "failed"
)

// ErrTargetGone is the error of an event or rule whose target agent is
// gone (deleted, purged): firing it never starts a new agent instead.
var ErrTargetGone = errors.New("目标 Agent 已不存在")

// Event is a scheduled deliver-by-deadline commitment (docs/PLAN-总览与日程.md §5).
// It does not replace teams or tasks; it binds a deadline and optional
// materials to a team/task/rule and propagates event_id onto deliverables.
type Event struct {
	ID                string    `json:"id"`
	ProjectID         string    `json:"project_id,omitempty"`
	Title             string    `json:"title"`
	Description       string    `json:"description,omitempty"`
	DeliverableSpec   string    `json:"deliverable_spec,omitempty"`
	Materials         []string  `json:"materials,omitempty"`
	StartPolicy       string    `json:"start_policy"` // now | when_quota | before_deadline
	DeadlineAt        time.Time `json:"deadline_at,omitzero"`
	PlannedStart      time.Time `json:"planned_start,omitzero"`
	BufferMinutes     int       `json:"buffer_minutes"`
	Status            string    `json:"status"`
	RiskReason        string    `json:"risk_reason,omitempty"`
	TeamID            string    `json:"team_id,omitempty"`
	TaskID            string    `json:"task_id,omitempty"`
	RuleID            string    `json:"rule_id,omitempty"`
	AutoApprove       bool      `json:"auto_approve,omitempty"`
	EstimatedMinutes  int       `json:"estimated_minutes"`
	EstimatedQuotaPct float64   `json:"estimated_quota_pct,omitempty"`
	Failures          int       `json:"failures,omitempty"`
	TargetDevice      string    `json:"target_device,omitempty"`
	// SessionID is the agent that is there the event goes to ("" a new
	// agent). Firing sends it the event; it never starts a new one in
	// its place.
	SessionID string `json:"session_id,omitempty"`
	// RunID is the run firing it started, FiredAt when; Error why firing
	// or its run failed.
	RunID   string    `json:"run_id,omitempty"`
	FiredAt time.Time `json:"fired_at,omitzero"`
	Error   string    `json:"error,omitempty"`
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

// EventFilter filters ListEvents.
type EventFilter struct {
	ProjectID string
	Status    string
	From      time.Time
	To        time.Time
}

const eventCols = `id, project_id, title, description, deliverable_spec, materials,
	start_policy, deadline_at, planned_start, buffer_minutes, status,
	risk_reason, team_id, task_id, rule_id, auto_approve,
	estimated_minutes, estimated_quota_pct, failures, target_device,
	session_id, run_id, fired_at, error,
	created, updated`

// CreateEvent inserts a new scheduled Event.
func (s *Store) CreateEvent(ev Event) (Event, error) {
	if strings.TrimSpace(ev.Title) == "" {
		return Event{}, errors.New("event requires a title")
	}
	now := time.Now().UTC()
	if ev.ID == "" {
		ev.ID = newID("ev")
	}
	if ev.StartPolicy == "" {
		ev.StartPolicy = EventStartBeforeDeadline
	}
	if ev.Status == "" {
		ev.Status = EventPending
	}
	if ev.BufferMinutes <= 0 {
		ev.BufferMinutes = 60
	}
	if ev.EstimatedMinutes <= 0 {
		ev.EstimatedMinutes = 60
	}
	if ev.Created.IsZero() {
		ev.Created = now
	}
	ev.Updated = now
	mats, _ := json.Marshal(ev.Materials)
	if ev.Materials == nil {
		mats = []byte("[]")
	}
	_, err := s.db.Exec(`INSERT INTO events (`+eventCols+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		ev.ID, ev.ProjectID, ev.Title, ev.Description, ev.DeliverableSpec, string(mats),
		ev.StartPolicy, fmtTime(ev.DeadlineAt), fmtTime(ev.PlannedStart), ev.BufferMinutes, ev.Status,
		ev.RiskReason, ev.TeamID, ev.TaskID, ev.RuleID, boolInt(ev.AutoApprove),
		ev.EstimatedMinutes, ev.EstimatedQuotaPct, ev.Failures, ev.TargetDevice,
		ev.SessionID, ev.RunID, fmtTime(ev.FiredAt), ev.Error,
		fmtTime(ev.Created), fmtTime(ev.Updated),
	)
	return ev, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Event fetches a single Event by id.
func (s *Store) Event(id string) (Event, error) {
	ev, err := scanEvent(s.db.QueryRow(`SELECT `+eventCols+` FROM events WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Event{}, ErrNotFound
	}
	return ev, err
}

// UpdateEvent atomically reads, mutates, and persists Event id.
func (s *Store) UpdateEvent(id string, fn func(*Event)) (Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ev, err := s.Event(id)
	if err != nil {
		return Event{}, err
	}
	fn(&ev)
	ev.Updated = time.Now().UTC()
	mats, _ := json.Marshal(ev.Materials)
	if ev.Materials == nil {
		mats = []byte("[]")
	}
	_, err = s.db.Exec(`
UPDATE events SET
	project_id=?, title=?, description=?, deliverable_spec=?, materials=?,
	start_policy=?, deadline_at=?, planned_start=?, buffer_minutes=?, status=?,
	risk_reason=?, team_id=?, task_id=?, rule_id=?, auto_approve=?,
	estimated_minutes=?, estimated_quota_pct=?, failures=?, target_device=?,
	session_id=?, run_id=?, fired_at=?, error=?,
	updated=?
WHERE id=?`,
		ev.ProjectID, ev.Title, ev.Description, ev.DeliverableSpec, string(mats),
		ev.StartPolicy, fmtTime(ev.DeadlineAt), fmtTime(ev.PlannedStart), ev.BufferMinutes, ev.Status,
		ev.RiskReason, ev.TeamID, ev.TaskID, ev.RuleID, boolInt(ev.AutoApprove),
		ev.EstimatedMinutes, ev.EstimatedQuotaPct, ev.Failures, ev.TargetDevice,
		ev.SessionID, ev.RunID, fmtTime(ev.FiredAt), ev.Error,
		fmtTime(ev.Updated), ev.ID,
	)
	return ev, err
}

// firable are the statuses a due event fires from.
var firable = []any{EventPending, EventScheduled, EventAtRisk}

// ClaimEvent marks event id running (fired at now) if it still waits to
// fire, in one statement. Only the caller that gets ok fires it: two
// runners, or a tick and a retry, never both start its work.
func (s *Store) ClaimEvent(id string, now time.Time) (Event, bool, error) {
	s.mu.Lock()
	args := append([]any{EventRunning, fmtTime(now), fmtTime(time.Now().UTC()), id}, firable...)
	res, err := s.db.Exec(`UPDATE events SET status=?, fired_at=?, error='', updated=? WHERE id=? AND status IN (?,?,?)`, args...)
	s.mu.Unlock()
	if err != nil {
		return Event{}, false, err
	}
	n, _ := res.RowsAffected()
	ev, err := s.Event(id)
	return ev, n == 1 && err == nil, err
}

// FinishEvent records what firing event id did: its status, the run it
// started (kept when ""), the error ("" clears it). A failure counts.
func (s *Store) FinishEvent(id, status, runID, errText string) (Event, error) {
	return s.UpdateEvent(id, func(e *Event) {
		if status == EventFailed && e.Status != EventFailed {
			e.Failures++
		}
		e.Status, e.Error = status, errText
		if runID != "" {
			e.RunID = runID
		}
	})
}

// DeleteEvent removes Event id.
func (s *Store) DeleteEvent(id string) error {
	res, err := s.db.Exec(`DELETE FROM events WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// ListEvents lists scheduled events matching f, ordered by deadline_at ascending
// (undated events last), then created ascending.
func (s *Store) ListEvents(f EventFilter) ([]Event, error) {
	var conds []string
	var args []any
	if f.ProjectID != "" {
		conds = append(conds, "project_id = ?")
		args = append(args, f.ProjectID)
	}
	if f.Status != "" {
		conds = append(conds, "status = ?")
		args = append(args, f.Status)
	}
	if !f.From.IsZero() {
		conds = append(conds, "deadline_at != '' AND deadline_at >= ?")
		args = append(args, fmtTime(f.From))
	}
	if !f.To.IsZero() {
		conds = append(conds, "deadline_at != '' AND deadline_at <= ?")
		args = append(args, fmtTime(f.To))
	}
	q := `SELECT ` + eventCols + ` FROM events`
	if len(conds) > 0 {
		q += " WHERE " + strings.Join(conds, " AND ")
	}
	q += " ORDER BY CASE WHEN deadline_at = '' THEN 1 ELSE 0 END, deadline_at ASC, created ASC"
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		ev, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// BindEvent propagates eventID onto a task, team, and any deliverables already
// recorded under that team.
func (s *Store) BindEvent(eventID, taskID, teamID string) error {
	if eventID == "" {
		return nil
	}
	if taskID != "" {
		if _, err := s.db.Exec(`UPDATE tasks SET event_id = ? WHERE id = ?`, eventID, taskID); err != nil {
			return err
		}
	}
	if teamID != "" {
		if _, err := s.db.Exec(`UPDATE teams SET event_id = ? WHERE id = ?`, eventID, teamID); err != nil {
			return err
		}
		if _, err := s.db.Exec(`UPDATE deliverables SET event_id = ? WHERE team_id = ? AND event_id = ''`, eventID, teamID); err != nil {
			return err
		}
	}
	return nil
}

// SetDeliverableEvent assigns (or clears) a deliverable's event_id so a user
// can attach an existing deliverable to a scheduled event without drag-and-drop.
func (s *Store) SetDeliverableEvent(deliverableID, eventID string) error {
	res, err := s.db.Exec(`UPDATE deliverables SET event_id = ? WHERE id = ?`, eventID, deliverableID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// EventIDOfDeliverable reads the event_id linked to deliverableID.
func (s *Store) EventIDOfDeliverable(deliverableID string) (string, error) {
	var eid string
	err := s.db.QueryRow(`SELECT event_id FROM deliverables WHERE id = ?`, deliverableID).Scan(&eid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return eid, err
}

// EventIDOfTeam reads the event_id linked to teamID.
func (s *Store) EventIDOfTeam(teamID string) string {
	var eid string
	_ = s.db.QueryRow(`SELECT event_id FROM teams WHERE id = ?`, teamID).Scan(&eid)
	return eid
}

type eventScanner interface {
	Scan(dest ...any) error
}

func scanEvent(row eventScanner) (Event, error) {
	var ev Event
	var mats, deadline, planned, fired, created, updated string
	var auto int
	err := row.Scan(
		&ev.ID, &ev.ProjectID, &ev.Title, &ev.Description, &ev.DeliverableSpec, &mats,
		&ev.StartPolicy, &deadline, &planned, &ev.BufferMinutes, &ev.Status,
		&ev.RiskReason, &ev.TeamID, &ev.TaskID, &ev.RuleID, &auto,
		&ev.EstimatedMinutes, &ev.EstimatedQuotaPct, &ev.Failures, &ev.TargetDevice,
		&ev.SessionID, &ev.RunID, &fired, &ev.Error,
		&created, &updated,
	)
	if err != nil {
		return Event{}, err
	}
	_ = json.Unmarshal([]byte(mats), &ev.Materials)
	ev.DeadlineAt = parseOptTime(deadline)
	ev.PlannedStart = parseOptTime(planned)
	ev.FiredAt = parseOptTime(fired)
	ev.Created = parseOptTime(created)
	ev.Updated = parseOptTime(updated)
	ev.AutoApprove = auto != 0
	return ev, nil
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseOptTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t
	}
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func newID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%s", prefix, hex.EncodeToString(b[:]))
}
