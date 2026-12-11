// Package planner schedules deliver-by-deadline Events against live
// subscription pool windows and surfaces early risks into team.Attention
// (docs/PLAN-总览与日程.md §5.2).
//
// Invariant: planner NEVER replaces teams, tasks, or the workflow engine;
// it computes conservative estimates, planned start windows, opportunistic
// early-start decisions on expiring quota, and actionable risks.
package planner

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"paddock/internal/pool"
	"paddock/internal/store"
	"paddock/internal/team"
)

// RiskCode classifies why an Event may miss its deadline.
type RiskCode string

const (
	RiskInsufficientQuota RiskCode = "insufficient_quota"
	RiskMissingMaterials  RiskCode = "missing_materials"
	RiskRepeatedFailures  RiskCode = "repeated_failures"
	RiskMachineOffline    RiskCode = "machine_offline"
	RiskPastBuffer        RiskCode = "past_buffer"
)

// CompletedSample is a past finished task used to calibrate duration and
// quota estimates.
type CompletedSample struct {
	Minutes  int
	QuotaPct float64
}

// Estimate is the conservative work & buffer estimate for one Event.
type Estimate struct {
	WorkDuration   time.Duration `json:"work_duration"`
	BufferDuration time.Duration `json:"buffer_duration"`
	QuotaPct       float64       `json:"quota_pct"`
	WideMargin     bool          `json:"wide_margin"` // true when history is sparse (<3 samples)
}

// EstimateEvent computes a conservative work duration and review buffer.
// When fewer than 3 historical samples exist, a wider 1.5x margin is applied
// so early estimates err on the safe side (docs/PLAN-总览与日程.md §5.2).
func EstimateEvent(ev store.Event, history []CompletedSample) Estimate {
	workMin := ev.EstimatedMinutes
	if workMin <= 0 {
		workMin = 60
	}
	quota := ev.EstimatedQuotaPct
	if quota <= 0 {
		quota = 15
	}
	wide := len(history) < 3
	if len(history) >= 3 {
		mins := make([]int, 0, len(history))
		qs := make([]float64, 0, len(history))
		for _, h := range history {
			if h.Minutes > 0 {
				mins = append(mins, h.Minutes)
			}
			if h.QuotaPct > 0 {
				qs = append(qs, h.QuotaPct)
			}
		}
		if len(mins) >= 3 {
			slices.Sort(mins)
			workMin = max(workMin, mins[len(mins)/2])
		}
		if len(qs) >= 3 {
			slices.Sort(qs)
			quota = max(quota, qs[len(qs)/2])
		}
	}
	if wide {
		workMin = int(float64(workMin) * 1.5)
	}
	bufMin := ev.BufferMinutes
	if bufMin <= 0 {
		bufMin = 60
	}
	return Estimate{
		WorkDuration:   time.Duration(workMin) * time.Minute,
		BufferDuration: time.Duration(bufMin) * time.Minute,
		QuotaPct:       quota,
		WideMargin:     wide,
	}
}

// PoolSnapshot is the live quota & machine readiness passed into Plan.
type PoolSnapshot struct {
	HealthyAccounts int
	MaxRemainingPct float64 // highest remaining% across healthy accounts; -1 if unknown
	SoonestResetAt  time.Time
	IdleExpiring    []pool.ExpiringQuota
	OnlineDevices   map[string]bool // device name -> online; nil means skip offline check
	ExistingFiles   func(path string) bool
}

// Risk describes an actionable risk for one scheduled Event.
type Risk struct {
	EventID   string    `json:"event_id"`
	ProjectID string    `json:"project_id,omitempty"`
	TeamID    string    `json:"team_id,omitempty"`
	TaskID    string    `json:"task_id,omitempty"`
	Title     string    `json:"title"`
	Code      RiskCode  `json:"code"`
	Detail    string    `json:"detail"`
	Deadline  time.Time `json:"deadline_at,omitzero"`
}

// ScheduledItem is the planner's decision for one active Event.
type ScheduledItem struct {
	EventID      string    `json:"event_id"`
	Estimate     Estimate  `json:"estimate"`
	PlannedStart time.Time `json:"planned_start,omitzero"`
	StartNow     bool      `json:"start_now,omitempty"`
	StartReason  string    `json:"start_reason,omitempty"`
	Risks        []Risk    `json:"risks,omitempty"`
}

// PlanResult aggregates scheduling decisions and all early risks.
type PlanResult struct {
	At    time.Time       `json:"at"`
	Items []ScheduledItem `json:"items"`
	Risks []Risk          `json:"risks,omitempty"`
}

// Plan evaluates active Events against live pool headroom, machine online
// status, materials, failure counts, and deadlines.
func Plan(now time.Time, events []store.Event, history []CompletedSample, snap PoolSnapshot) PlanResult {
	out := PlanResult{At: now}
	for _, ev := range events {
		if ev.Status == store.EventDone || ev.Status == store.EventCanceled {
			continue
		}
		est := EstimateEvent(ev, history)
		item := ScheduledItem{
			EventID:  ev.ID,
			Estimate: est,
		}
		if !ev.DeadlineAt.IsZero() {
			item.PlannedStart = ev.DeadlineAt.Add(-(est.WorkDuration + est.BufferDuration))
		}

		addRisk := func(code RiskCode, detail string) {
			r := Risk{
				EventID:   ev.ID,
				ProjectID: ev.ProjectID,
				TeamID:    ev.TeamID,
				TaskID:    ev.TaskID,
				Title:     ev.Title,
				Code:      code,
				Detail:    detail,
				Deadline:  ev.DeadlineAt,
			}
			item.Risks = append(item.Risks, r)
			out.Risks = append(out.Risks, r)
		}

		// 1. Repeated failures (>= 2)
		if ev.Failures >= 2 {
			addRisk(RiskRepeatedFailures, fmt.Sprintf("failed %d times before deadline", ev.Failures))
		}

		// 2. Missing required materials
		if snap.ExistingFiles != nil {
			var missing []string
			for _, m := range ev.Materials {
				if m = strings.TrimSpace(m); m != "" && !snap.ExistingFiles(m) {
					missing = append(missing, m)
				}
			}
			if len(missing) > 0 {
				addRisk(RiskMissingMaterials, "missing material(s): "+strings.Join(missing, ", "))
			}
		}

		// 3. Target machine offline
		if ev.TargetDevice != "" && snap.OnlineDevices != nil {
			if online, known := snap.OnlineDevices[ev.TargetDevice]; known && !online {
				addRisk(RiskMachineOffline, fmt.Sprintf("target machine %q is offline", ev.TargetDevice))
			}
		}

		// 4. Quota availability before deadline
		if ev.Status != store.EventReview {
			if snap.HealthyAccounts == 0 {
				if !ev.DeadlineAt.IsZero() && (snap.SoonestResetAt.IsZero() || !snap.SoonestResetAt.Add(est.WorkDuration).Before(ev.DeadlineAt)) {
					addRisk(RiskInsufficientQuota, "no healthy quota account available before deadline")
				}
			} else if snap.MaxRemainingPct >= 0 && snap.MaxRemainingPct < est.QuotaPct {
				// Only risky if quota won't renew with enough time left before deadline.
				if !ev.DeadlineAt.IsZero() && (snap.SoonestResetAt.IsZero() || snap.SoonestResetAt.Add(est.WorkDuration).After(ev.DeadlineAt)) {
					addRisk(RiskInsufficientQuota, fmt.Sprintf("remaining quota %.0f%% below estimated %.0f%%", snap.MaxRemainingPct, est.QuotaPct))
				}
			}
		}

		// 5. Past latest safe start buffer (not yet running or in review)
		if (ev.Status == store.EventPending || ev.Status == store.EventScheduled) && !ev.DeadlineAt.IsZero() {
			latestWorkStart := ev.DeadlineAt.Add(-est.WorkDuration)
			if now.After(latestWorkStart) {
				addRisk(RiskPastBuffer, fmt.Sprintf("less than estimated %v left before deadline", est.WorkDuration))
			}
		}

		// Decide whether an unstarted event should start now (only if not blocked
		// by missing materials, offline machine, or repeated failures).
		canLaunch := (ev.Status == store.EventPending || ev.Status == store.EventScheduled) && snap.HealthyAccounts > 0
		for _, r := range item.Risks {
			if r.Code == RiskMissingMaterials || r.Code == RiskMachineOffline || r.Code == RiskRepeatedFailures {
				canLaunch = false
				break
			}
		}
		if canLaunch {
			switch {
			case ev.StartPolicy == store.EventStartNow:
				item.StartNow, item.StartReason = true, "start_policy=now"
			case len(snap.IdleExpiring) > 0 && (ev.StartPolicy == store.EventStartWhenQuota || ev.StartPolicy == store.EventStartBeforeDeadline):
				item.StartNow = true
				item.StartReason = fmt.Sprintf("opportunistic early start on expiring quota (%s)", snap.IdleExpiring[0].Provider)
			case !item.PlannedStart.IsZero() && !now.Before(item.PlannedStart):
				item.StartNow, item.StartReason = true, "planned start window reached"
			}
		}

		out.Items = append(out.Items, item)
	}
	return out
}

// AttentionItems converts planner risks into Domain 2's unified Attention
// items (Kind = team.AttentionDeadlineRisk) for Hub.SetDeadlineRisks.
func AttentionItems(risks []Risk) []team.AttentionItem {
	out := make([]team.AttentionItem, 0, len(risks))
	for _, r := range risks {
		out = append(out, team.AttentionItem{
			ID:        fmt.Sprintf("deadline:%s:%s", r.EventID, r.Code),
			Kind:      team.AttentionDeadlineRisk,
			SubKind:   string(r.Code),
			HighRisk:  r.Code == RiskPastBuffer || r.Code == RiskInsufficientQuota,
			TeamID:    r.TeamID,
			TaskID:    r.TaskID,
			ProjectID: r.ProjectID,
			Title:     r.Title,
			Detail:    r.Detail,
			Created:   r.Deadline,
		})
	}
	return out
}
