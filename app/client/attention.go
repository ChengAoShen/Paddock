package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// AttentionKind classifies the ONLY four classes of boss-decision items
// allowed into Workspace.Attention (mirroring internal/team/attention.go).
type AttentionKind string

const (
	AttentionApproval     AttentionKind = "approval"
	AttentionBlocked      AttentionKind = "blocked"
	AttentionDeadlineRisk AttentionKind = "deadline_risk"
	AttentionReview       AttentionKind = "review"
	AttentionMessage      AttentionKind = "message"
)

// AttentionItem is one item in the unified "Needs You" triage queue.
type AttentionItem struct {
	ID            string        `json:"id"`
	Kind          AttentionKind `json:"kind"`
	SubKind       string        `json:"sub_kind,omitempty"`
	HighRisk      bool          `json:"high_risk,omitempty"`
	SessionID     string        `json:"session_id,omitempty"`
	TeamID        string        `json:"team_id,omitempty"`
	TaskID        string        `json:"task_id,omitempty"`
	ProjectID     string        `json:"project_id,omitempty"`
	ProjectName   string        `json:"project_name,omitempty"`
	Agent         string        `json:"agent,omitempty"`
	Title         string        `json:"title"`
	Detail        string        `json:"detail,omitempty"`
	ApprovalID    string        `json:"approval_id,omitempty"`
	DeliverableID string        `json:"deliverable_id,omitempty"`
	Created       time.Time     `json:"created,omitzero"`
}

// Attention fetches GET /v1/attention from the Hub. Returns (nil, err) on
// older Hubs that do not serve the endpoint yet so Live.Workspace falls back
// to DeriveAttention(w).
func (a *Agentd) Attention(ctx context.Context) ([]AttentionItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(a.Base, "/")+"/v1/attention", nil)
	if err != nil {
		return nil, err
	}
	res, err := httpClient(a.HTTP).Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("attention: %s", res.Status)
	}
	var out []AttentionItem
	if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []AttentionItem{}
	}
	return out, nil
}

// AttentionCounts breaks down the unified queue by the four classes.
func AttentionCounts(items []AttentionItem) (total, approvals, blocked, deadline, review int) {
	total = len(items)
	for _, it := range items {
		switch it.Kind {
		case AttentionApproval:
			approvals++
		case AttentionBlocked:
			blocked++
		case AttentionDeadlineRisk:
			deadline++
		case AttentionReview:
			review++
		}
	}
	return
}

// AttentionForSession returns the Attention items pointing at sessionID.
func AttentionForSession(w *Workspace, sessionID string) []AttentionItem {
	if w == nil || sessionID == "" {
		return nil
	}
	var out []AttentionItem
	for _, it := range w.Attention {
		if it.SessionID == sessionID {
			out = append(out, it)
		}
	}
	return out
}

// AttentionForTask returns the Attention items belonging to taskID (matching
// either TaskID or TeamID).
func AttentionForTask(w *Workspace, taskID string) []AttentionItem {
	if w == nil || taskID == "" {
		return nil
	}
	var out []AttentionItem
	for _, it := range w.Attention {
		if it.TaskID == taskID || it.TeamID == taskID {
			out = append(out, it)
		}
	}
	return out
}

func attentionOrder(k AttentionKind) int {
	switch k {
	case AttentionApproval:
		return 1
	case AttentionBlocked:
		return 2
	case AttentionDeadlineRisk:
		return 3
	case AttentionReview:
		return 4
	default:
		return 5
	}
}

// DeriveAttention computes the unified four-class Attention queue from a
// Workspace snapshot (used by Mock and as backward-compatible fallback when
// talking to an older Hub that lacks GET /v1/attention).
func DeriveAttention(w *Workspace) []AttentionItem {
	if w == nil {
		return nil
	}
	projByID := map[string]string{}
	for _, p := range w.Projects {
		projByID[p.ID] = p.Name
	}
	taskByID := map[string]Task{}
	for _, t := range w.Tasks {
		taskByID[t.ID] = t
	}
	agentByID := map[string]Agent{}
	for _, a := range w.Agents {
		agentByID[a.ID] = a
	}

	items := []AttentionItem{}
	seen := map[string]bool{}
	add := func(it AttentionItem) {
		if it.ID == "" || seen[it.ID] {
			return
		}
		seen[it.ID] = true
		items = append(items, it)
	}

	// 1. Approvals
	for _, ap := range w.Approvals {
		sub := nonEmpty(ap.Kind, "permission")
		title := nonEmpty(ap.Title, ap.Command, sub)
		if ap.Kind == "question" && len(ap.Questions) > 0 {
			title = nonEmpty(ap.Questions[0].Text, title)
		}
		t := taskByID[ap.TaskID]
		a := agentByID[ap.SessionID]
		pid := nonEmpty(t.ProjectID)
		add(AttentionItem{
			ID:          "approval:" + ap.ID,
			Kind:        AttentionApproval,
			SubKind:     sub,
			HighRisk:    ap.Danger || ap.Kind == "workflow_limit",
			SessionID:   ap.SessionID,
			TeamID:      ap.TaskID,
			TaskID:      ap.TaskID,
			ProjectID:   pid,
			ProjectName: projByID[pid],
			Agent:       nonEmpty(a.Name, ap.Agent),
			Title:       oneLine(title, 120),
			Detail:      oneLine(ap.Command, 160),
			ApprovalID:  ap.ID,
			Created:     ap.Created,
		})
	}

	// 2. Blocked / failed / error / merge conflicts
	for _, a := range w.Agents {
		if a.Role == RoleHistory || a.Role == RoleSubagent || a.Role == RoleAdvisor || a.Planned || a.Draft || a.BgTask != "" {
			continue
		}
		t := taskByID[a.TaskID]
		pName := projByID[t.ProjectID]
		isWorking := a.Status == StatusRunning || a.Status == StatusStarting
		if !isWorking {
			switch {
			case a.ReportStatus == "blocked" || a.ReportStatus == "failed":
				add(AttentionItem{
					ID:          "blocked:" + a.ID,
					Kind:        AttentionBlocked,
					SubKind:     a.ReportStatus,
					SessionID:   a.ID,
					TeamID:      a.TaskID,
					TaskID:      a.TaskID,
					ProjectID:   t.ProjectID,
					ProjectName: pName,
					Agent:       a.Name,
					Title:       oneLine(nonEmpty(t.Title, a.Name), 120),
					Detail:      oneLine(nonEmpty(a.ReportSummary, a.Activity), 160),
					Created:     a.Updated,
				})
			case a.Status == StatusError:
				add(AttentionItem{
					ID:          "blocked:" + a.ID,
					Kind:        AttentionBlocked,
					SubKind:     "error",
					SessionID:   a.ID,
					TeamID:      a.TaskID,
					TaskID:      a.TaskID,
					ProjectID:   t.ProjectID,
					ProjectName: pName,
					Agent:       a.Name,
					Title:       oneLine(nonEmpty(t.Title, a.Name), 120),
					Detail:      oneLine(nonEmpty(a.Error, a.Activity, "session stopped with an error"), 160),
					Created:     a.Updated,
				})
			}
		}
		if a.Merge != nil && len(a.Merge.Conflicts) > 0 {
			add(AttentionItem{
				ID:          "conflict:" + a.ID,
				Kind:        AttentionBlocked,
				SubKind:     "conflict",
				SessionID:   a.ID,
				TeamID:      a.TaskID,
				TaskID:      a.TaskID,
				ProjectID:   t.ProjectID,
				ProjectName: pName,
				Agent:       a.Name,
				Title:       oneLine(nonEmpty(t.Title, a.Name), 120),
				Detail:      fmt.Sprintf("merge conflict in %d file(s)", len(a.Merge.Conflicts)),
				Created:     a.Updated,
			})
		}
	}

	// 4. Review (finished & unaccepted tasks)
	now := w.Updated
	if now.IsZero() {
		now = time.Now().UTC()
	}
	for _, t := range w.Tasks {
		if !t.Accepted.IsZero() {
			continue
		}
		sum := Summarize(w, t, now)
		if sum.Phase != PhaseAccept {
			continue
		}
		var dlvID string
		detail := "ready for review"
		for _, d := range w.Deliverables {
			if d.TaskID == t.ID && d.Presented {
				dlvID = d.ID
				detail = nonEmpty(d.Title, d.Path)
				break
			}
		}
		add(AttentionItem{
			ID:            "review:team:" + t.ID,
			Kind:          AttentionReview,
			SubKind:       "accept",
			SessionID:     sum.Lead,
			TeamID:        t.ID,
			TaskID:        t.ID,
			ProjectID:     t.ProjectID,
			ProjectName:   projByID[t.ProjectID],
			Agent:         nonEmpty(t.Title, sum.Lead),
			Title:         oneLine(t.Title, 120),
			Detail:        oneLine(detail, 160),
			DeliverableID: dlvID,
			Created:       sum.Ended,
		})
	}

	slices.SortStableFunc(items, func(a, b AttentionItem) int {
		pa, pb := attentionOrder(a.Kind), attentionOrder(b.Kind)
		if pa != pb {
			return pa - pb
		}
		if a.Kind == AttentionApproval && a.HighRisk != b.HighRisk {
			if a.HighRisk {
				return -1
			}
			return 1
		}
		if a.Kind == AttentionReview {
			if a.Created.After(b.Created) {
				return -1
			}
			if b.Created.After(a.Created) {
				return 1
			}
		} else {
			if !a.Created.IsZero() && !b.Created.IsZero() {
				if a.Created.Before(b.Created) {
					return -1
				}
				if b.Created.Before(a.Created) {
					return 1
				}
			}
		}
		return strings.Compare(a.ID, b.ID)
	})
	return items
}

// ActionableAttention preserves the task queue order for items requiring action.
func ActionableAttention(items []AttentionItem) []AttentionItem {
	var out []AttentionItem
	for _, item := range items {
		if item.Kind != AttentionMessage {
			out = append(out, item)
		}
	}
	return out
}

// HasTaskAttention reports whether a task has an item requiring action.
func HasTaskAttention(w *Workspace, taskID string) bool {
	for _, item := range AttentionForTask(w, taskID) {
		if item.NeedsYou() {
			return true
		}
	}
	return false
}

// NeedsYou: the item waits on the person's decision (an approval, a
// block, a deadline at risk). Finished work to review goes to 待验收 and
// an unread message is only a message: neither is "needs you".
func (it AttentionItem) NeedsYou() bool {
	return it.Kind != AttentionMessage && it.Kind != AttentionReview
}

// NeedsYouCount is how many of items need the person (NeedsYou).
func NeedsYouCount(items []AttentionItem) int {
	n := 0
	for _, it := range items {
		if it.NeedsYou() {
			n++
		}
	}
	return n
}
