package planner

import (
	"testing"
	"time"

	"paddock/internal/pool"
	"paddock/internal/store"
	"paddock/internal/team"
)

func TestPlannerEarlyStartAndRisks(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)

	// 1. Opportunistic early start when verified expiring quota is available.
	evEarly := store.Deadline{
		ID:               "ev_early",
		Title:            "Prepare Wednesday slides",
		StartPolicy:      store.StartBeforeDeadline,
		DeadlineAt:       now.Add(24 * time.Hour),
		EstimatedMinutes: 60,
		BufferMinutes:    60,
		Status:           store.DeadlinePending,
	}
	res := Plan(now, []store.Deadline{evEarly}, nil, PoolSnapshot{
		HealthyAccounts: 2,
		MaxRemainingPct: 80,
		IdleExpiring: []pool.ExpiringQuota{{
			Provider:     "codex",
			AccountID:    "a1",
			RemainingPct: 75,
			ResetAt:      now.Add(2 * time.Hour),
			HoursLeft:    2,
		}},
	})
	if len(res.Items) != 1 || !res.Items[0].StartNow || !res.Items[0].Estimate.WideMargin {
		t.Fatalf("expected wide-margin opportunistic early start: %+v", res.Items)
	}
	if len(res.Risks) != 0 {
		t.Fatalf("unexpected risks on healthy event: %+v", res.Risks)
	}

	// 2. Early risk detection: missing materials, offline machine, repeated
	//    failures, insufficient quota, and past buffer.
	evRisky := store.Deadline{
		ID:                "ev_risky",
		Title:             "Urgent release notes",
		Materials:         []string{"/missing/spec.md"},
		TargetDevice:      "linux-box",
		Failures:          2,
		StartPolicy:       store.StartBeforeDeadline,
		DeadlineAt:        now.Add(30 * time.Minute),
		EstimatedMinutes:  60,
		EstimatedQuotaPct: 40,
		BufferMinutes:     60,
		Status:            store.DeadlinePending,
	}
	res2 := Plan(now, []store.Deadline{evRisky}, nil, PoolSnapshot{
		HealthyAccounts: 1,
		MaxRemainingPct: 10,
		SoonestResetAt:  now.Add(4 * time.Hour),
		OnlineDevices:   map[string]bool{"linux-box": false},
		ExistingFiles:   func(string) bool { return false },
	})
	if len(res2.Items) != 1 || res2.Items[0].StartNow {
		t.Fatalf("blocked risky event must not start now: %+v", res2.Items)
	}
	gotCodes := map[RiskCode]bool{}
	for _, r := range res2.Risks {
		gotCodes[r.Code] = true
	}
	for _, want := range []RiskCode{RiskRepeatedFailures, RiskMissingMaterials, RiskMachineOffline, RiskInsufficientQuota, RiskPastBuffer} {
		if !gotCodes[want] {
			t.Errorf("missing expected risk %q in %+v", want, res2.Risks)
		}
	}

	// 3. Converts cleanly into Domain 2 AttentionItem (deadline_risk).
	attn := AttentionItems(res2.Risks)
	if len(attn) != len(res2.Risks) {
		t.Fatalf("attention count mismatch: %d vs %d", len(attn), len(res2.Risks))
	}
	for _, it := range attn {
		if it.Kind != team.AttentionDeadlineRisk {
			t.Errorf("unexpected attention kind %q", it.Kind)
		}
	}
}
