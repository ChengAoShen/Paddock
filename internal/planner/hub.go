package planner

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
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
	// pool is the gateway's pool summary read in-process (SetPool); nil
	// asks gwBase over HTTP.
	pool atomic.Pointer[func(ctx context.Context) any]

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
	var events []store.Deadline
	if p.hub != nil && p.hub.Store() != nil {
		events, _ = p.hub.Store().Deadlines(store.DeadlineFilter{})
	}
	snap := PoolSnapshot{MaxRemainingPct: -1}
	if slices.ContainsFunc(events, active) {
		snap = p.snapshot(ctx) // with no event to plan, the pool is not asked
	}
	res := Plan(now, events, nil, snap)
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

// SetPool has the planner read the gateway's pool summary from fn (the
// gateway in this process: gateway.PoolSummary, any value that encodes as
// GET /paddock/pool/summary's answer) instead of over HTTP.
func (p *HubPlanner) SetPool(fn func(ctx context.Context) any) {
	if p != nil && fn != nil {
		p.pool.Store(&fn)
	}
}

// poolSummary is the pool summary's JSON: in-process (SetPool) or from
// the gateway's API.
func (p *HubPlanner) poolSummary(ctx context.Context) ([]byte, bool) {
	if fn := p.pool.Load(); fn != nil {
		b, err := json.Marshal((*fn)(ctx))
		return b, err == nil
	}
	if p.gwBase == "" {
		return nil, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.gwBase+"/paddock/pool/summary", nil)
	if err != nil {
		return nil, false
	}
	res, err := p.http.Do(req)
	if err != nil {
		return nil, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, false
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	return b, err == nil
}

func (p *HubPlanner) fetchPoolSnapshot(ctx context.Context) PoolSnapshot {
	snap := PoolSnapshot{MaxRemainingPct: -1}
	b, ok := p.poolSummary(ctx)
	if !ok {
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
	if err := json.Unmarshal(b, &sum); err != nil {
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
