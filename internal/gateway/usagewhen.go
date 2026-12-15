package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/pool"
	"paddock/internal/providers"
)

// When the accounts' usage is read (each read is one call to the vendor
// per account). Every 5 minutes for everyone, all day, was 12 calls an
// hour per account with nobody looking. Now it is read:
//   - every UsageEvery while someone looks at it: the Quotas page or a
//     conversation's account chip is on screen on some device, which says
//     so with POST /paddock/usage/refresh about once a minute (a lease of
//     watchLease); when the looking starts, at once if what the Hub has is
//     older than watchFresh;
//   - when a turn on an account ends (POST /paddock/direct/turned), that
//     account alone, at most once per turnReadGap;
//   - when a direct session ran out and the next account is picked
//     (directSpent), the vendor's other accounts whose numbers are older
//     than UsageEvery, waited for a moment so the pick sees them;
//   - when an account's rest ends or a used-up window renews (Run);
//   - otherwise every IdleUsageEvery.

// IdleUsageEvery is how often every account's usage is read when nobody
// looks at it. 30 minutes, not 60: an account no turn ran on lately is
// known only by this read, and the automatic pick orders accounts by it.
// 30 minutes is a tenth of a 5-hour window, so the pick is never more than
// that behind; a turn's end and the page's opening read sooner anyway.
var IdleUsageEvery = 30 * time.Minute

// watchLease is how long one "looking at usage" from a client lasts; the
// client says it again every minute while the view is on screen.
const watchLease = 150 * time.Second

// watchFresh: when someone starts looking, usage older than this is read
// at once.
const watchFresh = time.Minute

// turnReadGap is the least time between two reads of one account after
// its turns end; turnReadLag is how long after the turn's end it is read
// (the vendor's count needs a moment to show the turn).
const (
	turnReadGap = 3 * time.Minute
	turnReadLag = 5 * time.Second
)

// switchReadWait is how long directSpent waits for the other accounts'
// reads before it answers (agentd gives up on it after 3 seconds).
var switchReadWait = 2 * time.Second

// AccountUsage is implemented by providers that can read one account's
// usage alone.
type AccountUsage interface {
	PollAccountUsage(ctx context.Context, id string) error
}

// usageWatch is who looks at the usage, and the reads of single accounts.
type usageWatch struct {
	until atomic.Int64 // lease end, pool.Now unix nanoseconds
	once  sync.Once
	wake  chan struct{} // Run sets its timer again: the cadence changed

	mu    sync.Mutex
	tried map[string]time.Time // account key -> when its own read last began
	busy  map[string]bool      // account key -> its own read runs
}

func (w *usageWatch) wakeC() chan struct{} {
	w.once.Do(func() { w.wake = make(chan struct{}, 1) })
	return w.wake
}

// watched: someone looks at the usage now.
func (g *Gateway) watched(now time.Time) bool {
	return now.UnixNano() < g.uw.until.Load()
}

// watch notes that someone looks at the usage, for watchLease from now,
// and reports whether someone already was.
func (g *Gateway) watch(now time.Time) (already bool) {
	old := g.uw.until.Swap(now.Add(watchLease).UnixNano())
	already = now.UnixNano() < old
	if !already {
		select {
		case g.uw.wakeC() <- struct{}{}:
		default:
		}
	}
	return already
}

// usageCadence is how often every account is read now.
func (g *Gateway) usageCadence(now time.Time) time.Duration {
	if g.watched(now) {
		return UsageEvery
	}
	return IdleUsageEvery
}

// untilUsage is how long until every account is read again (0 when due).
func (g *Gateway) untilUsage(now time.Time) time.Duration {
	last := time.Unix(0, g.pollAt.Load())
	return max(0, last.Add(g.usageCadence(now)).Sub(now))
}

// readOne reads account a of p alone, in the background after lag, unless
// it was read or tried within gap, or a read of it runs. The channel is
// closed when the read ends; nil when none began.
func (g *Gateway) readOne(p providers.Provider, a *providers.Account, lag, gap time.Duration) <-chan struct{} {
	u, ok := p.(AccountUsage)
	if !ok {
		return nil
	}
	key := acctKey(p.ID(), a.ID)
	now := pool.Now()
	s := a.State.Snapshot()
	w := &g.uw
	w.mu.Lock()
	if w.busy[key] || now.Sub(w.tried[key]) < gap || (s.QuotaError == "" && !s.Updated.IsZero() && now.Sub(s.Updated) < gap) {
		w.mu.Unlock()
		return nil
	}
	if w.busy == nil {
		w.busy, w.tried = map[string]bool{}, map[string]time.Time{}
	}
	w.busy[key], w.tried[key] = true, now
	w.mu.Unlock()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			w.mu.Lock()
			delete(w.busy, key)
			w.mu.Unlock()
		}()
		if lag > 0 {
			time.Sleep(lag)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := u.PollAccountUsage(ctx, a.ID); err != nil {
			g.log.Debug("usage read failed", "provider", p.ID(), "account", a.Label, "err", err)
		}
	}()
	return done
}

// readKind reads kind's accounts whose numbers are older than gap, but
// not skip, each alone, and waits for them at most wait.
func (g *Gateway) readKind(kind string, skip *providers.Account, gap, wait time.Duration) {
	var dones []<-chan struct{}
	for _, p := range g.provs() {
		if p.Kind() != kind {
			continue
		}
		for _, a := range p.Accounts() {
			if a == skip {
				continue
			}
			if d := g.readOne(p, a, 0, gap); d != nil {
				dones = append(dones, d)
			}
		}
	}
	if len(dones) == 0 || wait <= 0 {
		return
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	for _, d := range dones {
		select {
		case <-d:
		case <-t.C:
			return
		}
	}
}

// directTurned reads an account's usage a moment after a turn on it
// ended (POST /paddock/direct/turned {"kind", "account" or "home"}), at
// most once per turnReadGap.
func (g *Gateway) directTurned(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind    string `json:"kind"`
		Account string `json:"account,omitempty"`
		Home    string `json:"home,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Kind == "" {
		http.Error(w, `{"kind": "...", "account" or "home"} is needed`, http.StatusBadRequest)
		return
	}
	p, a := g.directFind(req.Kind, req.Account, req.Home)
	if a == nil {
		http.Error(w, "no such account", http.StatusNotFound)
		return
	}
	replyJSON(w, map[string]bool{"reading": g.readOne(p, a, turnReadLag, turnReadGap) != nil})
}
