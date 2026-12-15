package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/providers"
)

// Daily warm-up: at each configured time, every subscription account
// whose 5-hour window isn't running is sent one tiny request, so its
// window starts then (magpie's warmup_daily.go: the latest time passed, at
// most an hour late; one send per time a day, kept on disk so a restart
// doesn't send again; an account already in a window is left alone).

// Warmer is a provider that can start an account's window.
type Warmer interface {
	Warm(ctx context.Context, a *providers.Account) error
}

const (
	warmSlack = time.Hour        // how late a time may still be kept
	warmRetry = 10 * time.Minute // between tries of a failed send
)

type warmState struct {
	mu   sync.Mutex
	path string
	Done map[string]string    `json:"done"` // provider/account -> the due time sent ("2006-01-02 15:04")
	Try  map[string]time.Time `json:"-"`
}

func (g *Gateway) warmState() *warmState {
	g.warmOnce.Do(func() {
		st := &warmState{path: filepath.Join(config.Home(), "warmup.json"), Done: map[string]string{}, Try: map[string]time.Time{}}
		if b, err := os.ReadFile(st.path); err == nil {
			_ = json.Unmarshal(b, st)
			if st.Done == nil {
				st.Done = map[string]string{}
			}
		}
		g.warm = st
	})
	return g.warm
}

func (s *warmState) save() {
	b, _ := json.MarshalIndent(s, "", "  ")
	_ = os.MkdirAll(filepath.Dir(s.path), 0o700)
	tmp := s.path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, s.path)
	}
}

// dueTime is the latest configured time at or before now, within the
// slack, as its key; "" when none is due.
func dueTime(w *config.Warmup, now time.Time) string {
	loc := time.Local
	if w.Zone != "" {
		if l, err := time.LoadLocation(w.Zone); err == nil {
			loc = l
		}
	}
	now = now.In(loc)
	best := time.Time{}
	for _, t := range w.Times {
		hm, err := time.Parse("15:04", strings.TrimSpace(t))
		if err != nil {
			continue
		}
		for _, day := range []time.Time{now, now.AddDate(0, 0, -1)} {
			at := time.Date(day.Year(), day.Month(), day.Day(), hm.Hour(), hm.Minute(), 0, 0, loc)
			if !at.After(now) && now.Sub(at) <= warmSlack && at.After(best) {
				best = at
			}
		}
	}
	if best.IsZero() {
		return ""
	}
	return best.Format("2006-01-02 15:04")
}

// warmCap bounds the warm-up timer: a timer runs late after the machine
// slept, so a long wait is cut and the time looked at again.
const warmCap = time.Hour

// untilWarm is how long Run waits before it looks for warm-ups again:
// soon (retry) while a configured time is due (WarmUp sends what is left
// and retries what failed), else until the next configured time, at most
// warmCap. With no times configured it is a year: nothing to look at.
func (g *Gateway) untilWarm(now time.Time, retry time.Duration) time.Duration {
	w := g.cfg.Warmup
	if w == nil || len(w.Times) == 0 {
		return 365 * 24 * time.Hour
	}
	if dueTime(w, now) != "" {
		return retry
	}
	if at := nextWarm(w, now); !at.IsZero() {
		return min(at.Sub(now), warmCap)
	}
	return warmCap
}

// nextWarm is the first configured time after now (zero when none
// parses).
func nextWarm(w *config.Warmup, now time.Time) time.Time {
	loc := time.Local
	if w.Zone != "" {
		if l, err := time.LoadLocation(w.Zone); err == nil {
			loc = l
		}
	}
	now = now.In(loc)
	best := time.Time{}
	for _, t := range w.Times {
		hm, err := time.Parse("15:04", strings.TrimSpace(t))
		if err != nil {
			continue
		}
		for _, day := range []time.Time{now, now.AddDate(0, 0, 1)} {
			at := time.Date(day.Year(), day.Month(), day.Day(), hm.Hour(), hm.Minute(), 0, 0, loc)
			if at.After(now) && (best.IsZero() || at.Before(best)) {
				best = at
			}
		}
	}
	return best
}

// windowIdle says whether the account's 5-hour window has not started: no
// such window known, one renewed since read, or one at 0 % that renews a
// whole window from now.
func windowIdle(s pool.Snapshot, now time.Time) bool {
	for _, w := range s.Windows {
		if w.Kind != pool.Kind5h {
			continue
		}
		if !w.ResetAt.IsZero() && !w.ResetAt.After(now) {
			continue
		}
		if w.UsedPercent > 0 {
			return false
		}
		span := time.Duration(w.Minutes) * time.Minute
		if span == 0 {
			span = 5 * time.Hour
		}
		if !w.ResetAt.IsZero() && w.ResetAt.Sub(now) < span-10*time.Minute {
			return false
		}
	}
	return true
}

// WarmUp sends the warm-ups due at now; it returns how many were sent.
func (g *Gateway) WarmUp(ctx context.Context, now time.Time) int {
	w := g.cfg.Warmup
	if w == nil || len(w.Times) == 0 {
		return 0
	}
	due := dueTime(w, now)
	if due == "" {
		return 0
	}
	st := g.warmState()
	sent := 0
	for _, p := range g.provs() {
		wm, ok := p.(Warmer)
		if !ok || (len(w.Providers) > 0 && !slices.Contains(w.Providers, p.ID())) {
			continue
		}
		for _, a := range p.Accounts() {
			key := p.ID() + "/" + a.ID
			st.mu.Lock()
			done, tried := st.Done[key] == due, st.Try[key]
			st.mu.Unlock()
			if done || now.Sub(tried) < warmRetry {
				continue
			}
			if !windowIdle(a.State.Snapshot(), now) {
				st.mu.Lock()
				st.Done[key] = due // already in a window: nothing to start
				st.save()
				st.mu.Unlock()
				continue
			}
			wctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			err := wm.Warm(wctx, a)
			cancel()
			st.mu.Lock()
			st.Try[key] = now
			if err == nil {
				st.Done[key] = due
				st.save()
			}
			st.mu.Unlock()
			if err != nil {
				g.log.Warn("warm-up failed", "provider", p.ID(), "account", a.Label, "err", err)
				continue
			}
			sent++
			g.log.Info("warmed up", "provider", p.ID(), "account", a.Label, "due", due)
		}
	}
	if sent > 0 {
		g.PollUsage(ctx)
	}
	return sent
}

// WarmNow sends every warm-capable account its warm-up at once, whatever
// the schedule, and reports per account.
func (g *Gateway) WarmNow(ctx context.Context) map[string]error {
	out := map[string]error{}
	for _, p := range g.provs() {
		wm, ok := p.(Warmer)
		if !ok {
			continue
		}
		for _, a := range p.Accounts() {
			wctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			out[fmt.Sprintf("%s/%s", p.ID(), a.Label)] = wm.Warm(wctx, a)
			cancel()
		}
	}
	return out
}
