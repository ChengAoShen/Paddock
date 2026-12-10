package gateway

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
)

// What was saved under an id before 0.0.7 carries its windows over to the
// account now, as last read, unless they have renewed since; never a rest.
func TestUpgradeKeepsWindows(t *testing.T) {
	now := pool.Now().Round(0) // rest ends are wall-clock times (pool.onWall)
	read := now.Add(-time.Hour)
	s := usageOnly(pool.Snapshot{Requests: 4, Updated: read, RestUntil: now.Add(time.Hour), RestWhy: "quota", QuotaError: "x",
		Windows: map[string]pool.Window{
			"five_hour": {Kind: pool.Kind5h, UsedPercent: 100, ResetAt: now.Add(-time.Minute)},
			"seven_day": {Kind: pool.KindWeek, UsedPercent: 40, ResetAt: now.Add(48 * time.Hour)}}})
	if len(s.Windows) != 1 || s.Windows["seven_day"].UsedPercent != 40 || !s.Updated.Equal(read) {
		t.Fatalf("windows %+v updated %v", s.Windows, s.Updated)
	}
	if !s.RestUntil.IsZero() || s.QuotaError != "" || s.Requests != 4 {
		t.Fatalf("%+v", s)
	}
	gone := usageOnly(pool.Snapshot{Updated: read, Windows: map[string]pool.Window{"w": {UsedPercent: 9, ResetAt: now.Add(-time.Second)}}})
	if gone.Windows != nil || !gone.Updated.IsZero() {
		t.Fatalf("renewed windows kept: %+v", gone)
	}
}

// An account the start-up read did not read (failed, or before its
// sign-in was known) is "unread": read again in seconds, not minutes.
func TestUnreadIsRetried(t *testing.T) {
	f := false
	g, _ := New(&config.Config{Discover: &f, Providers: []config.Provider{{ID: "k", Kind: "openai-chat", BaseURL: "http://127.0.0.1:9", Keys: []string{"a"}, Models: []string{"m"}}}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	a := g.provs()[0].Accounts()[0]
	if !g.unread() {
		t.Fatal("never read, not unread")
	}
	a.State.SetWindow("5h", pool.Window{Kind: pool.Kind5h, UsedPercent: 10})
	if g.unread() {
		t.Fatal("read, yet unread")
	}
	a.State.QuotaFailed("dial tcp: no route to host")
	if !g.unread() {
		t.Fatal("the read failed, not unread")
	}
	if len(unreadRetries) == 0 || unreadRetries[0] > 30*time.Second {
		t.Fatalf("retries %v", unreadRetries)
	}
}

// The usage is read again when an account's rest ends or its used-up
// window renews, a moment after; with nothing waiting, hourly.
func TestRenewalReadsUsageAgain(t *testing.T) {
	f := false
	g, errs := New(&config.Config{Discover: &f, Providers: []config.Provider{{ID: "k", Kind: "anthropic", BaseURL: "http://127.0.0.1:9", Keys: []string{"a", "b"}, Models: []string{"m"}}}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, e := range errs {
		t.Fatal(e)
	}
	now := pool.Now().Round(0) // rest ends are wall-clock times (pool.onWall)
	if d := g.untilRenewal(now); d != time.Hour {
		t.Fatalf("nothing waiting: %v", d)
	}
	accts := g.provs()[0].Accounts()
	accts[0].State.SetWindow("seven_day", pool.Window{Kind: pool.KindWeek, Minutes: 10080, UsedPercent: 100, ResetAt: now.Add(40 * time.Minute)})
	accts[1].State.Fail(pool.FailRate, now.Add(10*time.Minute))
	if d := g.untilRenewal(now); d != 10*time.Minute+renewLag {
		t.Fatalf("rest ends in 10m: %v", d)
	}
	if d := g.untilRenewal(now.Add(11 * time.Minute)); d != 29*time.Minute+renewLag {
		t.Fatalf("week renews in 29m: %v", d)
	}
}
