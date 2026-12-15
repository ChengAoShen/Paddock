package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Domain 4 (rewind preview, deliverable share links) and Domain 5
// (scheduled events, project .paddock/MEMORY.md) client contracts.

// RewindPreview mirrors worktree.RewindPreview (GET /v1/sessions/{id}/rewind/preview).
type RewindPreview struct {
	Checkpoint   int          `json:"checkpoint"`
	Summary      string       `json:"summary"`
	Files        []RewindFile `json:"files"`
	TotalAdded   int          `json:"total_added"`
	TotalDeleted int          `json:"total_deleted"`
	Patch        string       `json:"patch"`
	Truncated    bool         `json:"truncated"`
}

// RewindFile is one file affected by restoring a checkpoint.
type RewindFile struct {
	Path    string `json:"path"`
	Status  string `json:"status"` // modified | added | deleted
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
	Binary  bool   `json:"binary"`
}

// PublishOptions configures POST /v1/deliverables/{id}/share.
type PublishOptions struct {
	TTLSeconds *int   `json:"ttl_seconds,omitempty"`
	Passcode   string `json:"passcode,omitempty"`
}

// Publication is one revocable external share link (team.Publication).
type Publication struct {
	ID            string    `json:"id"`
	URL           string    `json:"url"`
	ExpiresAt     time.Time `json:"expires_at"`
	DeliverableID string    `json:"deliverable_id"`
}

// Deadline mirrors store.Deadline (GET/POST/PATCH/DELETE /v1/events).
type Deadline struct {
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
	// SessionID is the agent that is there it goes to ("" a new agent);
	// RunID the run firing it started, FiredAt when, Error why firing or
	// the run failed (「目标 Agent 已不存在」: its agent is gone).
	SessionID string    `json:"session_id,omitempty"`
	RunID     string    `json:"run_id,omitempty"`
	FiredAt   time.Time `json:"fired_at,omitzero"`
	Error     string    `json:"error,omitempty"`
	Created   time.Time `json:"created,omitzero"`
	Updated   time.Time `json:"updated,omitzero"`
}

// ProjectMemory mirrors team.ProjectMemoryResult (GET/PUT /v1/projects/{id}/memory).
type ProjectMemory struct {
	ProjectID string    `json:"project_id"`
	Path      string    `json:"path"`
	Content   string    `json:"content"`
	Updated   time.Time `json:"updated,omitzero"`
}

func (a *Agentd) jsonReq(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(a.Base, "/")+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode >= 300 {
		return fmt.Errorf("%s %s: %s: %s", method, path, res.Status, strings.TrimSpace(string(b)))
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

// ---- Live implementations ----

func (l *Live) PreviewRestore(ctx context.Context, sessionID string, checkpoint int) (*RewindPreview, error) {
	var out RewindPreview
	err := l.agentd.jsonReq(ctx, http.MethodGet,
		"/v1/sessions/"+url.PathEscape(sessionID)+"/rewind/preview?n="+strconv.Itoa(checkpoint), nil, &out)
	if err != nil {
		return nil, oldHub(err)
	}
	return &out, nil
}

func (l *Live) Publish(ctx context.Context, deliverableID string, opts PublishOptions) (*Publication, error) {
	var out Publication
	err := l.agentd.jsonReq(ctx, http.MethodPost,
		"/v1/deliverables/"+url.PathEscape(deliverableID)+"/share", opts, &out)
	if err != nil {
		return nil, oldHub(err)
	}
	return &out, nil
}

func (l *Live) Publications(ctx context.Context) ([]Publication, error) {
	var out []Publication
	err := l.agentd.jsonReq(ctx, http.MethodGet, "/v1/deliverables/shares", nil, &out)
	if err != nil {
		return nil, oldHub(err)
	}
	if out == nil {
		out = []Publication{}
	}
	return out, nil
}

func (l *Live) Unpublish(ctx context.Context, shareID string) error {
	return oldHub(l.agentd.jsonReq(ctx, http.MethodDelete, "/v1/deliverables/shares/"+url.PathEscape(shareID), nil, nil))
}

func (l *Live) Deadlines(ctx context.Context, projectID string) ([]Deadline, error) {
	path := "/v1/events"
	if projectID != "" {
		path += "?project=" + url.QueryEscape(projectID)
	}
	var out []Deadline
	if err := l.agentd.jsonReq(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, oldHub(err)
	}
	if out == nil {
		out = []Deadline{}
	}
	return out, nil
}

func (l *Live) CreateDeadline(ctx context.Context, ev Deadline) (*Deadline, error) {
	var out Deadline
	if err := l.agentd.jsonReq(ctx, http.MethodPost, "/v1/events", ev, &out); err != nil {
		return nil, oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return &out, nil
}

func (l *Live) UpdateDeadline(ctx context.Context, id string, patch map[string]any) (*Deadline, error) {
	var out Deadline
	if err := l.agentd.jsonReq(ctx, http.MethodPatch, "/v1/events/"+url.PathEscape(id), patch, &out); err != nil {
		return nil, oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return &out, nil
}

func (l *Live) DeleteDeadline(ctx context.Context, id string) error {
	if err := l.agentd.jsonReq(ctx, http.MethodDelete, "/v1/events/"+url.PathEscape(id), nil, nil); err != nil {
		return oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

func (l *Live) SetDeliverableDeadline(ctx context.Context, deliverableID, eventID string) error {
	err := l.agentd.jsonReq(ctx, http.MethodPatch,
		"/v1/deliverables/"+url.PathEscape(deliverableID)+"/event",
		map[string]string{"event_id": eventID}, nil)
	if err != nil {
		return oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

func (l *Live) ProjectMemory(ctx context.Context, projectID string) (*ProjectMemory, error) {
	var out ProjectMemory
	if err := l.agentd.jsonReq(ctx, http.MethodGet, "/v1/projects/"+url.PathEscape(projectID)+"/memory", nil, &out); err != nil {
		return nil, oldHub(err)
	}
	return &out, nil
}

func (l *Live) SaveProjectMemory(ctx context.Context, projectID, content string) (*ProjectMemory, error) {
	var out ProjectMemory
	err := l.agentd.jsonReq(ctx, http.MethodPut, "/v1/projects/"+url.PathEscape(projectID)+"/memory",
		map[string]string{"content": content}, &out)
	if err != nil {
		return nil, oldHub(err)
	}
	return &out, nil
}

// ---- Mock implementations ----

// DeadlineOf is the deadline of a task: the earliest open plan event
// bound to it (its team or its task) with a deadline; false with none.
// The new-task menu's 截止时间 makes one; the plan and the timeline show it.
func DeadlineOf(w *Workspace, taskID string) (Deadline, bool) {
	var out Deadline
	found := false
	if w == nil || taskID == "" {
		return out, false
	}
	for _, e := range w.Events {
		if e.DeadlineAt.IsZero() || e.Status == "done" || e.Status == "canceled" || e.TeamID != taskID && e.TaskID != taskID {
			continue
		}
		if !found || e.DeadlineAt.Before(out.DeadlineAt) {
			out, found = e, true
		}
	}
	return out, found
}
