package nui

import (
	"context"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The Hub reads the accounts' usage from their vendors every 5 minutes
// only while someone looks at it, every 30 otherwise (gateway
// usagewhen.go). A view that shows usage (the Quotas page, the Overview's
// quota widget, a conversation's account chip) calls WatchUsage as it is
// built: it tells the Hub (POST /paddock/usage/refresh) at most once a
// minute, and asks to be built again in a minute to say it again. A
// hidden window or a phone in the background builds nothing, so it stops
// saying it, and the Hub's lease runs out by itself.

// usageSayEvery is how often a view on screen tells the Hub it shows
// usage; the Hub's lease is a little over twice this.
const usageSayEvery = time.Minute

// usageSaid is when each App last told its source, by App.
var usageSaid sync.Map // *App -> time.Time

// WatchUsage says that a view showing the accounts' usage is on screen.
// When the Hub begins a read because what it had was old, the workspace
// is read again as the answers come.
func WatchUsage(c *ui.Context, a *App) {
	r, ok := a.Backend().Source().(client.UsageRefresher)
	if !ok {
		return
	}
	c.After(usageSayEvery) // built again while on screen, to say it again
	now := time.Now()
	if v, ok := usageSaid.Load(a); ok && now.Sub(v.(time.Time)) < usageSayEvery-time.Second {
		return
	}
	usageSaid.Store(a, now)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		reading, err := r.RefreshUsage(ctx)
		cancel()
		if err != nil || !reading {
			return
		}
		for _, d := range []time.Duration{4 * time.Second, 20 * time.Second} {
			time.AfterFunc(d, func() { a.Update(a.Refresh) })
		}
	}()
}
