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
// made: it tells the Hub (POST /paddock/usage/refresh) once a minute for as
// long as the view lasts. A page the router keeps hidden, a hidden window
// or a phone's tab out of sight stops saying it, and the Hub's lease runs
// out by itself.

// usageSayEvery is how often a view on screen tells the Hub it shows
// usage; the Hub's lease is a little over twice this.
const usageSayEvery = time.Minute

// usageSaid is when each App last told its source, by App.
var usageSaid sync.Map // *App -> time.Time

// WatchUsage says that a view showing the accounts' usage is on screen.
// When the Hub begins a read because what it had was old, the workspace
// is read again as the answers come.
func WatchUsage(s Source) {
	a, showing := s.loader()
	c, shown := ui.Current(), ViewShown()
	hidden := c.WindowHidden()
	ui.Watch(func() bool { return !hidden.Get() && (showing == nil || showing()) }, func(on, _ bool) {
		if !on {
			return
		}
		var cancel func()
		var say func()
		say = func() {
			if shown() {
				sayUsage(a)
			}
			cancel = c.After(usageSayEvery, say)
		}
		say()
		ui.OnCleanup(func() { cancel() })
	})
}

func sayUsage(a *App) {
	r, ok := a.Backend().Source().(client.UsageRefresher)
	if !ok {
		return
	}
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
