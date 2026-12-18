package gateway

import (
	"sync"
	"sync/atomic"
	"time"
)

// When the accounts' usage is read (each read is one call to the vendor
// per account). Every 5 minutes for everyone, all day, was 12 calls an
// hour per account with nobody looking. Now it is read:
//   - every UsageEvery while someone looks at it: the Quotas page is on
//     screen on some device, which says
//     so with POST /paddock/usage/refresh about once a minute (a lease of
//     watchLease); when the looking starts, at once if what the Hub has is
//     older than watchFresh;
//   - when an account's rest ends or a used-up window renews (Run);
//   - otherwise every IdleUsageEvery.

// IdleUsageEvery is how often every account's usage is read when nobody
// looks at it. 30 minutes, not 60: an account no turn ran on lately is
// known only by this read, and the automatic pick orders accounts by it.
// 30 minutes is a tenth of a 5-hour window, so the pick is never more than
// that behind; the page's opening reads sooner anyway.
var IdleUsageEvery = 30 * time.Minute

// watchLease is how long one "looking at usage" from a client lasts; the
// client says it again every minute while the view is on screen.
const watchLease = 150 * time.Second

// watchFresh: when someone starts looking, usage older than this is read
// at once.
const watchFresh = time.Minute

// usageWatch is who looks at the usage.
type usageWatch struct {
	until atomic.Int64 // lease end, pool.Now unix nanoseconds
	once  sync.Once
	wake  chan struct{} // Run sets its timer again: the cadence changed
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
