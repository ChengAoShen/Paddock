package sample

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"paddock/app/client"
)

func attentionOrder(k client.AttentionKind) int {
	switch k {
	case client.AttentionApproval:
		return 1
	case client.AttentionBlocked:
		return 2
	case client.AttentionDeadlineRisk:
		return 3
	case client.AttentionReview:
		return 4
	default:
		return 5
	}
}

// mockAttention is the sample workspace's Needs-You queue. The sample has
// no Hub, so it plays the Hub's part (internal/team/attention.go) on its
// own data; a live workspace always reads the Hub's (GET /v1/attention).
func mockAttention(w *client.Workspace) []client.AttentionItem {
	if w == nil {
		return nil
	}
	projByID := map[string]string{}
	for _, p := range w.Projects {
		projByID[p.ID] = p.Name
	}
	taskByID := map[string]client.Task{}
	for _, t := range w.Tasks {
		taskByID[t.ID] = t
	}
	agentByID := map[string]client.Agent{}
	for _, a := range w.Agents {
		agentByID[a.ID] = a
	}

	items := []client.AttentionItem{}
	seen := map[string]bool{}
	add := func(it client.AttentionItem) {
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
		add(client.AttentionItem{
			ID:          "approval:" + ap.ID,
			Kind:        client.AttentionApproval,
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
		if a.Role == client.RoleHistory || a.Role == client.RoleSubagent || a.Role == client.RoleAdvisor || a.Planned || a.Draft || a.BgTask != "" {
			continue
		}
		t := taskByID[a.TaskID]
		pName := projByID[t.ProjectID]
		isWorking := a.Status == client.StatusRunning || a.Status == client.StatusStarting
		if !isWorking {
			switch {
			case a.ReportStatus == "blocked" || a.ReportStatus == "failed":
				add(client.AttentionItem{
					ID:          "blocked:" + a.ID,
					Kind:        client.AttentionBlocked,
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
			case a.Status == client.StatusError:
				add(client.AttentionItem{
					ID:          "blocked:" + a.ID,
					Kind:        client.AttentionBlocked,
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
			add(client.AttentionItem{
				ID:          "conflict:" + a.ID,
				Kind:        client.AttentionBlocked,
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
		sum := client.Summarize(w, t, now)
		if sum.Phase != client.PhaseAccept {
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
		add(client.AttentionItem{
			ID:            "review:team:" + t.ID,
			Kind:          client.AttentionReview,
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

	slices.SortStableFunc(items, func(a, b client.AttentionItem) int {
		pa, pb := attentionOrder(a.Kind), attentionOrder(b.Kind)
		if pa != pb {
			return pa - pb
		}
		if a.Kind == client.AttentionApproval && a.HighRisk != b.HighRisk {
			if a.HighRisk {
				return -1
			}
			return 1
		}
		if a.Kind == client.AttentionReview {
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
	client.MarkNeedsYou(items) // as the Hub says of each (oldhub.go)
	return items
}
