package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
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

// ShareOptions configures POST /v1/deliverables/{id}/share.
type ShareOptions struct {
	TTLSeconds *int   `json:"ttl_seconds,omitempty"`
	Passcode   string `json:"passcode,omitempty"`
}

// ShareLink is one revocable external share link (team.Share).
type ShareLink struct {
	ID            string    `json:"id"`
	URL           string    `json:"url"`
	ExpiresAt     time.Time `json:"expires_at"`
	DeliverableID string    `json:"deliverable_id"`
}

// Event mirrors store.Event (GET/POST/PATCH/DELETE /v1/events).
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

func (l *Live) CreateShare(ctx context.Context, deliverableID string, opts ShareOptions) (*ShareLink, error) {
	var out ShareLink
	err := l.agentd.jsonReq(ctx, http.MethodPost,
		"/v1/deliverables/"+url.PathEscape(deliverableID)+"/share", opts, &out)
	if err != nil {
		return nil, oldHub(err)
	}
	return &out, nil
}

func (l *Live) Shares(ctx context.Context) ([]ShareLink, error) {
	var out []ShareLink
	err := l.agentd.jsonReq(ctx, http.MethodGet, "/v1/deliverables/shares", nil, &out)
	if err != nil {
		return nil, oldHub(err)
	}
	if out == nil {
		out = []ShareLink{}
	}
	return out, nil
}

func (l *Live) RevokeShare(ctx context.Context, shareID string) error {
	return oldHub(l.agentd.jsonReq(ctx, http.MethodDelete, "/v1/deliverables/shares/"+url.PathEscape(shareID), nil, nil))
}

func (l *Live) Events(ctx context.Context, projectID string) ([]Event, error) {
	path := "/v1/events"
	if projectID != "" {
		path += "?project=" + url.QueryEscape(projectID)
	}
	var out []Event
	if err := l.agentd.jsonReq(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, oldHub(err)
	}
	if out == nil {
		out = []Event{}
	}
	return out, nil
}

func (l *Live) CreateEvent(ctx context.Context, ev Event) (*Event, error) {
	var out Event
	if err := l.agentd.jsonReq(ctx, http.MethodPost, "/v1/events", ev, &out); err != nil {
		return nil, oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return &out, nil
}

func (l *Live) UpdateEvent(ctx context.Context, id string, patch map[string]any) (*Event, error) {
	var out Event
	if err := l.agentd.jsonReq(ctx, http.MethodPatch, "/v1/events/"+url.PathEscape(id), patch, &out); err != nil {
		return nil, oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return &out, nil
}

func (l *Live) DeleteEvent(ctx context.Context, id string) error {
	if err := l.agentd.jsonReq(ctx, http.MethodDelete, "/v1/events/"+url.PathEscape(id), nil, nil); err != nil {
		return oldHub(err)
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}

func (l *Live) SetDeliverableEvent(ctx context.Context, deliverableID, eventID string) error {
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

func (m *Mock) PreviewRestore(ctx context.Context, sessionID string, checkpoint int) (*RewindPreview, error) {
	return &RewindPreview{
		Checkpoint:   checkpoint,
		Summary:      fmt.Sprintf("Restore checkpoint #%d", checkpoint),
		Files:        []RewindFile{{Path: "main.go", Status: "modified", Added: 2, Deleted: 5}},
		TotalAdded:   2,
		TotalDeleted: 5,
		Patch:        "--- a/main.go\n+++ b/main.go\n@@ -1,5 +1,2 @@\n-old\n+restored\n",
	}, nil
}

func (m *Mock) CreateShare(ctx context.Context, deliverableID string, opts ShareOptions) (*ShareLink, error) {
	ttl := 7 * 86400
	if opts.TTLSeconds != nil && *opts.TTLSeconds > 0 {
		ttl = *opts.TTLSeconds
	}
	s := ShareLink{
		ID:            fmt.Sprintf("share_%d", time.Now().UnixNano()),
		URL:           "https://relay.paddock.ing/s/0123456789abcdef0123456789abcdef",
		ExpiresAt:     time.Now().UTC().Add(time.Duration(ttl) * time.Second),
		DeliverableID: deliverableID,
	}
	m.mu.Lock()
	m.shares = append(m.shares, s)
	m.mu.Unlock()
	return &s, nil
}

func (m *Mock) Shares(ctx context.Context) ([]ShareLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.shares == nil {
		return []ShareLink{}, nil
	}
	return slices.Clone(m.shares), nil
}

func (m *Mock) RevokeShare(ctx context.Context, shareID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, s := range m.shares {
		if s.ID == shareID {
			m.shares = append(m.shares[:i], m.shares[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("share %s not found", shareID)
}

func (m *Mock) Events(ctx context.Context, projectID string) ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Event{}
	for _, ev := range m.events {
		if projectID != "" && ev.ProjectID != projectID {
			continue
		}
		out = append(out, ev)
	}
	return out, nil
}

func (m *Mock) CreateEvent(ctx context.Context, ev Event) (*Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if ev.ID == "" {
		ev.ID = fmt.Sprintf("ev_%d", time.Now().UnixNano())
	}
	if ev.Status == "" {
		ev.Status = "pending"
	}
	if ev.StartPolicy == "" {
		ev.StartPolicy = "before_deadline"
	}
	if ev.BufferMinutes <= 0 {
		ev.BufferMinutes = 60
	}
	ev.Created = time.Now().UTC()
	ev.Updated = ev.Created
	m.events = append(m.events, ev)
	m.notify(Change{Kind: "workspace"})
	return &ev, nil
}

func (m *Mock) UpdateEvent(ctx context.Context, id string, patch map[string]any) (*Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.events {
		if m.events[i].ID != id {
			continue
		}
		if v, ok := patch["title"].(string); ok {
			m.events[i].Title = v
		}
		if v, ok := patch["description"].(string); ok {
			m.events[i].Description = v
		}
		if v, ok := patch["deliverable_spec"].(string); ok {
			m.events[i].DeliverableSpec = v
		}
		if v, ok := patch["project_id"].(string); ok {
			m.events[i].ProjectID = v
		}
		if v, ok := patch["session_id"].(string); ok {
			m.events[i].SessionID = v
		}
		if v, ok := patch["start_policy"].(string); ok {
			m.events[i].StartPolicy = v
		}
		if v, ok := patch["status"].(string); ok {
			m.events[i].Status = v
		}
		if v, ok := patch["auto_approve"].(bool); ok {
			m.events[i].AutoApprove = v
		}
		switch v := patch["deadline_at"].(type) {
		case time.Time:
			m.events[i].DeadlineAt = v
		case string:
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				m.events[i].DeadlineAt = t
			}
		}
		if v, ok := patch["buffer_minutes"].(int); ok {
			m.events[i].BufferMinutes = v
		}
		m.events[i].Updated = time.Now().UTC()
		out := m.events[i]
		m.notify(Change{Kind: "workspace"})
		return &out, nil
	}
	return nil, fmt.Errorf("event %s not found", id)
}

func (m *Mock) DeleteEvent(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.events {
		if m.events[i].ID == id {
			m.events = append(m.events[:i], m.events[i+1:]...)
			m.notify(Change{Kind: "workspace"})
			return nil
		}
	}
	return fmt.Errorf("event %s not found", id)
}

func (m *Mock) SetDeliverableEvent(ctx context.Context, deliverableID, eventID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.dlvEvents == nil {
		m.dlvEvents = map[string]string{}
	}
	m.dlvEvents[deliverableID] = eventID
	m.notify(Change{Kind: "workspace"})
	return nil
}

func (m *Mock) ProjectMemory(ctx context.Context, projectID string) (*ProjectMemory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return &ProjectMemory{
		ProjectID: projectID,
		Path:      ".paddock/MEMORY.md",
		Content:   m.memories[projectID],
	}, nil
}

func (m *Mock) SaveProjectMemory(ctx context.Context, projectID, content string) (*ProjectMemory, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.memories == nil {
		m.memories = map[string]string{}
	}
	m.memories[projectID] = content
	return &ProjectMemory{
		ProjectID: projectID,
		Path:      ".paddock/MEMORY.md",
		Content:   content,
		Updated:   time.Now().UTC(),
	}, nil
}
