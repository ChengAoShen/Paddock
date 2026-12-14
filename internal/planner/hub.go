package planner

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/pool"
	"paddock/internal/store"
	"paddock/internal/team"
)

// HubPlanner wires the planner into a running Hub: it serves GET
// /v1/planner/plan and feeds early deadline risks into Hub.SetDeadlineRisks
// so Domain 2's unified Attention queue surfaces them automatically.
type HubPlanner struct {
	hub     *team.Hub
	gwBase  string
	http    *http.Client
	devices func() map[string]bool

	mu      sync.Mutex
	cached  PlanResult
	cacheAt time.Time
}

// Install attaches a HubPlanner to m and h, querying gatewayBase's
// /paddock/pool/summary for live quota headroom.
func Install(m *agentd.Manager, h *team.Hub, gatewayBase string, devices func() map[string]bool) *HubPlanner {
	p := &HubPlanner{
		hub:     h,
		gwBase:  strings.TrimRight(gatewayBase, "/"),
		http:    &http.Client{Timeout: 3 * time.Second},
		devices: devices,
	}
	if m != nil {
		m.AddRoutes(func(mux *http.ServeMux) {
			mux.HandleFunc("GET /v1/planner/plan", func(w http.ResponseWriter, r *http.Request) {
				res := p.Evaluate(r.Context(), time.Now().UTC())
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(res)
			})
		})
	}
	if h != nil {
		h.SetDeadlineRisks(func() []team.AttentionItem {
			return AttentionItems(p.cachedOrEval(time.Now().UTC()).Risks)
		})
	}
	return p
}

func (p *HubPlanner) cachedOrEval(now time.Time) PlanResult {
	p.mu.Lock()
	if !p.cacheAt.IsZero() && now.Sub(p.cacheAt) < 10*time.Second {
		res := p.cached
		p.mu.Unlock()
		return res
	}
	p.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return p.Evaluate(ctx, now)
}

// Evaluate computes a live PlanResult from store Events and gateway PoolSummary.
func (p *HubPlanner) Evaluate(ctx context.Context, now time.Time) PlanResult {
	var events []store.Event
	if p.hub != nil && p.hub.Store() != nil {
		events, _ = p.hub.Store().ListEvents(store.EventFilter{})
	}
	res := Plan(now, events, nil, p.snapshot(ctx))
	p.mu.Lock()
	p.cached, p.cacheAt = res, now
	p.mu.Unlock()
	return res
}

// snapshot is the live pool, machines and files Plan looks at.
func (p *HubPlanner) snapshot(ctx context.Context) PoolSnapshot {
	snap := p.fetchPoolSnapshot(ctx)
	if p.devices != nil {
		snap.OnlineDevices = p.devices()
	}
	snap.ExistingFiles = func(path string) bool {
		if path == "" {
			return true
		}
		_, err := os.Stat(path)
		return err == nil
	}
	return snap
}

// StartRunner starts the due-event runner (runner.go) with dispatch, the
// workflow engine's; the returned func stops it.
func (p *HubPlanner) StartRunner(dispatch Dispatch, state RunState) func() {
	if p == nil || p.hub == nil || p.hub.Store() == nil || dispatch == nil {
		return func() {}
	}
	r := NewRunner(RunnerOptions{Store: p.hub.Store(), Dispatch: dispatch, RunState: state, Snapshot: p.snapshot})
	r.Start()
	return r.Close
}

func (p *HubPlanner) fetchPoolSnapshot(ctx context.Context) PoolSnapshot {
	snap := PoolSnapshot{MaxRemainingPct: -1}
	if p.gwBase == "" {
		return snap
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.gwBase+"/paddock/pool/summary", nil)
	if err != nil {
		return snap
	}
	res, err := p.http.Do(req)
	if err != nil {
		return snap
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return snap
	}
	var sum struct {
		Providers []struct {
			HealthyAccounts  int       `json:"healthy_accounts"`
			BestRemainingPct float64   `json:"best_remaining_percent"`
			SoonestResetAt   time.Time `json:"soonest_reset_at"`
		} `json:"providers"`
		IdleExpiring []pool.ExpiringQuota `json:"idle_expiring"`
	}
	if err := json.NewDecoder(res.Body).Decode(&sum); err != nil {
		return snap
	}
	snap.IdleExpiring = sum.IdleExpiring
	for _, pr := range sum.Providers {
		snap.HealthyAccounts += pr.HealthyAccounts
		if pr.BestRemainingPct >= 0 && (snap.MaxRemainingPct < 0 || pr.BestRemainingPct > snap.MaxRemainingPct) {
			snap.MaxRemainingPct = pr.BestRemainingPct
		}
		if !pr.SoonestResetAt.IsZero() && (snap.SoonestResetAt.IsZero() || pr.SoonestResetAt.Before(snap.SoonestResetAt)) {
			snap.SoonestResetAt = pr.SoonestResetAt
		}
	}
	return snap
}
