package team

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/store"
)

// AttentionKind classifies the ONLY four classes of boss-decision items
// allowed into the unified "Needs You" (Attention) triage queue:
//
//   - approval:      pending approvals, questions, mode/limit asks awaiting the human
//   - blocked:       agent blocked/failed, errored session, or unresolved merge conflict
//   - deadline_risk: upcoming deadline at risk (plugged in by planner / schedule)
//   - review:        completed work ready for acceptance/review, or unread message to human
//
// Invariant: routine running/idle agents, internal agent-to-agent chatter,
// hidden/archived/handed-off sessions, ended sub-agents, and already-accepted
// tasks NEVER enter Attention.
const (
	AttentionApproval     = agents.AttentionApproval
	AttentionBlocked      = agents.AttentionBlocked
	AttentionDeadlineRisk = agents.AttentionDeadlineRisk
	AttentionReview       = agents.AttentionReview
	AttentionMessage      = agents.AttentionMessage
)

// AttentionItem is one unified item in the Hub's "Needs You" queue.
type AttentionItem struct {
	ID            string    `json:"id"`
	Kind          string    `json:"kind"` // approval | blocked | deadline_risk | review
	SubKind       string    `json:"sub_kind,omitempty"`
	HighRisk      bool      `json:"high_risk,omitempty"`
	SessionID     string    `json:"session_id,omitempty"`
	TeamID        string    `json:"team_id,omitempty"`
	TaskID        string    `json:"task_id,omitempty"`
	ProjectID     string    `json:"project_id,omitempty"`
	ProjectName   string    `json:"project_name,omitempty"`
	Agent         string    `json:"agent,omitempty"`
	Title         string    `json:"title"`
	Detail        string    `json:"detail,omitempty"`
	ApprovalID    string    `json:"approval_id,omitempty"`
	DeliverableID string    `json:"deliverable_id,omitempty"`
	Created       time.Time `json:"created,omitzero"`
	// NeedsYou: it waits on the person's decision (agents.NeedsYouKind);
	// the one needs-you number counts these. Set by Attention (0.0.22).
	NeedsYou bool `json:"needs_you,omitempty"`
}

// SetDeadlineRisks registers an optional provider of deadline_risk items
// (used by Domain 5 planner/schedule) so all four boss-decision classes flow
// through one Hub endpoint.
func (h *Hub) SetDeadlineRisks(fn func() []AttentionItem) {
	if fn == nil {
		h.deadlineRisks.Store(nil)
		return
	}
	h.deadlineRisks.Store(&fn)
}

func (h *Hub) attentionRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/attention", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, h.Attention(), nil)
	})
}

func attentionPriority(kind string) int {
	switch kind {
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

// Attention builds the single unified "Needs You" queue across the Hub:
// approvals, blocked/conflict/error sessions, deadline risks, and finished
// review/inbox items — deduplicated and deterministically sorted.
func (h *Hub) Attention() []AttentionItem {
	hiddenList, _ := h.db.Hidden()
	hidden := make(map[string]bool, len(hiddenList))
	for _, id := range hiddenList {
		hidden[id] = true
	}
	projects := map[string]store.Project{}
	if ps, err := h.db.Projects(); err == nil {
		for _, p := range ps {
			projects[p.ID] = p
		}
	}
	projName := func(pid string) string {
		if p, ok := projects[pid]; ok {
			return p.Name
		}
		return ""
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

	teams, _ := h.db.Teams()
	teamLeads := make(map[string]string, len(teams))
	for _, team := range teams {
		teamLeads[team.ID] = team.Lead
	}

	// 1. Approvals (pending permission, question, mode, workflow_limit asks).
	for _, ap := range h.m.HumanApprovals() {
		if hidden[ap.Session] || hidden[teamLeads[ap.Team]] {
			continue
		}
		if ap.Type == agentd.ApprovalPermission || ap.Type == agentd.ApprovalQuestion || ap.Type == agentd.ApprovalMode {
			if meta := h.Meta(ap.Session); meta != nil && Exited(*meta) {
				continue
			}
		}
		sub := ap.Type
		if sub == "" {
			sub = agentd.ApprovalPermission
		}
		title := strings.TrimSpace(ap.Facts.Title)
		if title == "" {
			title = strings.TrimSpace(ap.ToolCall.Title)
		}
		if title == "" && ap.Question != nil {
			title = strings.TrimSpace(ap.Question.Message)
		}
		if title == "" {
			title = sub
		}
		detail := strings.TrimSpace(ap.Facts.Command)
		if detail == "" && ap.Mode != nil {
			detail = strings.TrimSpace(ap.Mode.Reason)
		}
		agentName := strings.TrimSpace(ap.Name)
		if agentName == "" && ap.Session != "" {
			if row, err := h.db.Session(ap.Session); err == nil {
				agentName = row.Name
			}
		}
		add(AttentionItem{
			ID:          "approval:" + ap.ID,
			Kind:        AttentionApproval,
			SubKind:     sub,
			HighRisk:    len(ap.Danger) > 0 || sub == agentd.ApprovalWorkflowLimit,
			SessionID:   ap.Session,
			TeamID:      ap.Team,
			TaskID:      ap.Task,
			ProjectID:   ap.Project,
			ProjectName: ap.ProjectName,
			Agent:       agentName,
			Title:       compactLine(title, 120),
			Detail:      compactLine(detail, 160),
			ApprovalID:  ap.ID,
			Created:     ap.Created,
		})
	}

	// Where each team's messages belong (its task, project), and the teams
	// whose messages are no longer news (merged, or hidden).
	type teamPlace struct{ task, project, projectName, title string }
	places := map[string]teamPlace{}
	quiet := map[string]bool{}

	// 2. Blocked / failed / error / conflict sessions & 4. Review (finished unaccepted teams / unread human messages).
	seenSessions := map[string]bool{}
	for _, t := range teams {
		if t.Status == statusMerged || hidden[t.Lead] {
			quiet[t.ID] = true
			continue
		}
		sessList, _ := h.db.TeamSessions(t.ID)
		taskTitle := t.Name
		var projectID string
		if task, err := h.db.Task(t.TaskID()); err == nil {
			if task.Title != "" {
				taskTitle = task.Title
			}
			projectID = task.Project
		}
		pName := projName(projectID)
		places[t.ID] = teamPlace{task: t.TaskID(), project: projectID, projectName: pName, title: taskTitle}

		activeMembers := 0
		workingMembers := 0
		doneMembers := 0
		blockedOrWaiting := false
		var leadSession string
		var latestUpdate time.Time
		accepted := !t.Accepted.IsZero()

		for _, x := range sessList {
			if x.Kind != store.KindAgent || hidden[x.ID] || x.Status == "handed_off" {
				continue
			}
			seenSessions[x.ID] = true
			activeMembers++
			if x.ID == t.Lead || leadSession == "" {
				leadSession = x.ID
			}
			if x.Updated.After(latestUpdate) {
				latestUpdate = x.Updated
			}
			// The program's own state (agents.StateOf without approvals,
			// report or outage: those are judged below, as before).
			in := signals(x, h.Meta(x.ID), 0)
			in.Report, in.Outage = "", false
			st := agents.StateOf(in)
			isWorking := agents.Working(st, agents.BackgroundOf(in))
			if isWorking {
				workingMembers++
			}
			if st == agents.NeedsYou { // its program waits on an approval
				blockedOrWaiting = true
			}
			if x.ReportStatus == "done" {
				doneMembers++
			}

			// Blocked / Failed / Error
			if !isWorking && t.Status != "done" && !accepted {
				switch {
				case x.ReportStatus == "blocked" || x.ReportStatus == "failed":
					blockedOrWaiting = true
					detail := strings.TrimSpace(x.ReportSummary)
					if detail == "" {
						detail = fmt.Sprintf("%s reported %s", x.Name, x.ReportStatus)
					}
					add(AttentionItem{
						ID:          "blocked:" + x.ID,
						Kind:        AttentionBlocked,
						SubKind:     x.ReportStatus,
						SessionID:   x.ID,
						TeamID:      t.ID,
						TaskID:      t.TaskID(),
						ProjectID:   projectID,
						ProjectName: pName,
						Agent:       x.Name,
						Title:       compactLine(pickText(taskTitle, x.Name), 120),
						Detail:      compactLine(detail, 160),
						Created:     x.Updated,
					})
				case st == agents.Error:
					blockedOrWaiting = true
					add(AttentionItem{
						ID:          "blocked:" + x.ID,
						Kind:        AttentionBlocked,
						SubKind:     "error",
						SessionID:   x.ID,
						TeamID:      t.ID,
						TaskID:      t.TaskID(),
						ProjectID:   projectID,
						ProjectName: pName,
						Agent:       x.Name,
						Title:       compactLine(pickText(taskTitle, x.Name), 120),
						Detail:      compactLine(pickText(metaError(h.Meta(x.ID)), "session stopped with an error"), 160),
						Created:     x.Updated,
					})
				}
			}
			// Merge conflict requires human resolution.
			if mr := h.MergeRecordOf(x.ID); mr != nil && len(mr.Conflicts) > 0 {
				blockedOrWaiting = true
				add(AttentionItem{
					ID:          "conflict:" + x.ID,
					Kind:        AttentionBlocked,
					SubKind:     "conflict",
					SessionID:   x.ID,
					TeamID:      t.ID,
					TaskID:      t.TaskID(),
					ProjectID:   projectID,
					ProjectName: pName,
					Agent:       x.Name,
					Title:       compactLine(pickText(taskTitle, x.Name), 120),
					Detail:      fmt.Sprintf("merge conflict in %d file(s): %s", len(mr.Conflicts), strings.Join(mr.Conflicts[:min(len(mr.Conflicts), 3)], ", ")),
					Created:     mr.Time,
				})
			}
		}

		// Finished & unaccepted team (all done or stopped with deliverables, no active work) -> Review.
		if activeMembers > 0 && workingMembers == 0 && !blockedOrWaiting && !accepted {
			dlvs, _ := h.db.ListDeliverables(store.DeliverableFilter{Team: t.ID, Show: "presented"})
			if doneMembers > 0 || len(dlvs) > 0 {
				detail := "ready for review"
				var dlvID string
				if len(dlvs) > 0 {
					dlvID = dlvs[0].ID
					detail = fmt.Sprintf("%d deliverable(s): %s", len(dlvs), pickText(dlvs[0].Label, dlvs[0].Title))
				}
				add(AttentionItem{
					ID:            "review:team:" + t.ID,
					Kind:          AttentionReview,
					SubKind:       "accept",
					SessionID:     leadSession,
					TeamID:        t.ID,
					TaskID:        t.TaskID(),
					ProjectID:     projectID,
					ProjectName:   pName,
					Agent:         pickText(taskTitle, t.Name),
					Title:         compactLine(pickText(taskTitle, t.Name), 120),
					Detail:        compactLine(detail, 160),
					DeliverableID: dlvID,
					Created:       latestUpdate,
				})
			}
		}
	}

	// Unread messages to the person, each its own item (the newest
	// maxAttentionMessages), of a team or of an agent on its own.
	if inbox, err := h.db.Inbox(store.ToHuman, true); err == nil {
		if len(inbox) > maxAttentionMessages {
			inbox = inbox[len(inbox)-maxAttentionMessages:]
		}
		for _, m := range inbox {
			if !ForPerson(m) || hidden[m.From] || quiet[m.Team] {
				continue
			}
			fromName := pickText(m.FromName, m.From)
			if row, err := h.db.Session(m.From); err == nil && row.Name != "" {
				fromName = row.Name
			}
			pl := places[m.Team]
			add(AttentionItem{
				ID:          fmt.Sprintf("message:%d", m.ID),
				Kind:        AttentionMessage,
				SessionID:   m.From,
				TeamID:      m.Team,
				TaskID:      pl.task,
				ProjectID:   pl.project,
				ProjectName: pl.projectName,
				Agent:       fromName,
				Title:       compactLine(pickText(pl.title, fromName), 120),
				Detail:      compactLine(m.Text, 160),
				Created:     m.Created,
			})
		}
	}

	// Standalone agentd error sessions not belonging to any team.
	for _, meta := range h.metas() {
		if seenSessions[meta.ID] || hidden[meta.ID] || agentd.GrantsOf(meta).NotInTeamStatus {
			continue
		}
		if row, err := h.db.Session(meta.ID); err == nil && (row.Status == agents.ProcHandedOff || row.Team != "") {
			continue
		}
		if agents.StateOf(agents.Signals{Process: meta.Status}) == agents.Error {
			add(AttentionItem{
				ID:        "blocked:" + meta.ID,
				Kind:      AttentionBlocked,
				SubKind:   "error",
				SessionID: meta.ID,
				Agent:     pickText(meta.Title, meta.Agent),
				Title:     compactLine(pickText(meta.Title, meta.Agent), 120),
				Detail:    compactLine(pickText(meta.Error, "session stopped with an error"), 160),
				Created:   meta.Updated,
			})
		}
	}

	// 3. Deadline risks (optional planner/schedule hook).
	if fn := h.deadlineRisks.Load(); fn != nil && *fn != nil {
		for _, it := range (*fn)() {
			it.Kind = AttentionDeadlineRisk
			if it.SubKind == "" {
				it.SubKind = "deadline"
			}
			add(it)
		}
	}

	slices.SortStableFunc(items, func(a, b AttentionItem) int {
		pa, pb := attentionPriority(a.Kind), attentionPriority(b.Kind)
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
			// Newest review items first.
			if a.Created.After(b.Created) {
				return -1
			}
			if b.Created.After(a.Created) {
				return 1
			}
		} else {
			// Oldest approvals / blocked / deadline items first so nothing starves.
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
	for i := range items {
		items[i].NeedsYou = agents.NeedsYouKind(items[i].Kind)
	}
	return items
}

// NeedsYouCount is the one needs-you number of a queue: its items that
// wait on the person (the sidebar, top bar, Overview, tray, a phone's
// badge).
func NeedsYouCount(items []AttentionItem) int {
	n := 0
	for _, it := range items {
		if it.NeedsYou {
			n++
		}
	}
	return n
}

// metaError is a session's last error ("" without one).
func metaError(meta *agentd.Meta) string {
	if meta == nil {
		return ""
	}
	return meta.Error
}

// maxAttentionMessages is how many unread messages to the person the
// queue lists at most (the newest).
const maxAttentionMessages = 100

func pickText(ss ...string) string {
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

func compactLine(s string, maxLen int) string {
	s = strings.Join(strings.Fields(s), " ")
	if maxLen <= 0 || len(s) <= maxLen {
		return s
	}
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen-1]) + "…"
}
