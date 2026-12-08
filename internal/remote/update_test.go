package remote

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// fakeUpdater is a Hub's updater that records what it is asked.
type fakeUpdater struct {
	check   UpdateCheck
	err     error
	release chan struct{} // Update waits for it
	updates atomic.Int32
	fail    error
	by      atomic.Value
}

func (f *fakeUpdater) Check(ctx context.Context) (UpdateCheck, error) { return f.check, f.err }

func (f *fakeUpdater) Update(ctx context.Context, progress func(UpdateStep)) error {
	f.updates.Add(1)
	f.by.Store(UpdateBy(ctx))
	progress(UpdateStep{Step: StepDownloading, Percent: 40})
	if f.release != nil {
		<-f.release
	}
	return f.fail
}

type logBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuf) Write(p []byte) (int, error) { l.mu.Lock(); defer l.mu.Unlock(); return l.b.Write(p) }
func (l *logBuf) String() string              { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

func updateEnv(t *testing.T, up HubUpdater) (*env, *logBuf) {
	e := newEnv(t)
	var lb logBuf
	e.srv.opts.Self = HubSelf{Release: "0.0.5", Build: "cli", OS: "linux", Arch: "amd64"}
	e.srv.opts.Updater = up
	e.srv.opts.Running = func(context.Context) (int, error) { return 3, nil }
	e.srv.log = slog.New(slog.NewTextHandler(&lb, nil))
	return e, &lb
}

func code(err error) int {
	var se *StatusError
	if errors.As(err, &se) {
		return se.Code
	}
	return 0
}

// Every device sees the Hub's version; only a full one may update it.
func TestHubUpdatePolicy(t *testing.T) {
	up := &fakeUpdater{check: UpdateCheck{Current: "0.0.5", Latest: "0.0.6", Available: true}}
	e, _ := updateEnv(t, up)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for _, p := range []pairing.Perm{pairing.PermView, pairing.PermApprove} {
		dev, store, rec := e.pair(t, p, relay.RouteLAN)
		c := connect(t, dev, store, rec, relay.RouteLAN, nil)
		who, err := c.Whoami(ctx)
		if err != nil || who.Hub.Release != "0.0.5" || who.Hub.Build != "cli" || who.Hub.OS != "linux" || who.Hub.ID != e.hub.ID() {
			t.Fatalf("%s: whoami %+v %v", p, who, err)
		}
		if _, err := c.HubUpdate(ctx, false); code(err) != http.StatusForbidden {
			t.Fatalf("%s: check %v", p, err)
		}
		if _, err := c.StartHubUpdate(ctx); code(err) != http.StatusForbidden {
			t.Fatalf("%s: update %v", p, err)
		}
		if _, err := c.HubUpdateStatus(ctx); code(err) != http.StatusForbidden {
			t.Fatalf("%s: status %v", p, err)
		}
	}
	if up.updates.Load() != 0 {
		t.Fatal("a view or approve device updated the Hub")
	}
	// and HubPolicy itself refuses them, whatever the handler does
	for _, p := range []pairing.Perm{pairing.PermView, pairing.PermApprove} {
		for _, m := range []string{http.MethodGet, http.MethodPost} {
			r, _ := http.NewRequest(m, "http://hub/v1/update", nil)
			if HubPolicy(p, r) {
				t.Fatalf("HubPolicy lets %s %s /v1/update", p, m)
			}
		}
	}
	r, _ := http.NewRequest(http.MethodPost, "http://hub/v1/update", nil)
	if !HubPolicy(pairing.PermFull, r) {
		t.Fatal("HubPolicy refuses a full device")
	}
}

// A full device updates the Hub to the latest release, once at a time;
// the request names no source, and who asked is logged.
func TestHubUpdateFull(t *testing.T) {
	up := &fakeUpdater{check: UpdateCheck{Current: "0.0.5", Latest: "0.0.6", Available: true}, release: make(chan struct{})}
	e, lb := updateEnv(t, up)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)

	info, err := c.HubUpdate(ctx, true)
	if err != nil || info.Latest != "0.0.6" || !info.Available || !info.CanUpdate || info.Running != 3 || info.Status.State != "idle" {
		t.Fatalf("info %+v %v", info, err)
	}

	// No URL, file or version but "latest".
	for _, body := range []string{`{"version":"0.0.4"}`, `{"url":"https://evil.example/paddock"}`, `{"version":"latest","file":"x"}`, `not json`} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://hub/v1/update", strings.NewReader(body))
		if err := c.do(req, nil); code(err) != http.StatusBadRequest {
			t.Fatalf("%s: %v", body, err)
		}
	}
	if up.updates.Load() != 0 {
		t.Fatal("updated on a request naming a source")
	}

	st, err := c.StartHubUpdate(ctx)
	if err != nil || st.State != "running" || st.From != "0.0.5" || st.To != "0.0.6" || st.By != "Test Phone" {
		t.Fatalf("start %+v %v", st, err)
	}
	if _, err := c.StartHubUpdate(ctx); code(err) != http.StatusConflict {
		t.Fatalf("a second update at once: %v", err)
	}
	waitFor(t, func() bool {
		st, _ := c.HubUpdateStatus(ctx)
		return st.Step != nil && st.Step.Step == StepDownloading && st.Step.Percent == 40
	})
	close(up.release)
	waitFor(t, func() bool { st, _ := c.HubUpdateStatus(ctx); return st.State == "restarting" })
	if up.updates.Load() != 1 || up.by.Load() != "Test Phone" {
		t.Fatalf("%d updates, by %v", up.updates.Load(), up.by.Load())
	}
	if l := lb.String(); !strings.Contains(l, "hub update requested by a device") || !strings.Contains(l, `name="Test Phone"`) || !strings.Contains(l, dev.ID()) {
		t.Fatalf("not logged with the device: %s", l)
	}

	// A device demoted since its session began may update no more.
	if err := e.reg.SetPerm(dev.ID(), pairing.PermApprove); err != nil {
		t.Fatal(err)
	}
	e.srv.upd.status = UpdateStatus{}
	if _, err := c.StartHubUpdate(ctx); code(err) != http.StatusForbidden {
		t.Fatalf("demoted: %v", err)
	}
}

// The Hub decides: nothing newer, someone needed at the Hub, a failed
// update (the Hub stays), or no updater at all.
func TestHubUpdateRefusals(t *testing.T) {
	up := &fakeUpdater{check: UpdateCheck{Current: "0.0.6", Latest: "0.0.6"}}
	e, _ := updateEnv(t, up)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	dev, store, rec := e.pair(t, pairing.PermFull, relay.RouteLAN)
	c := connect(t, dev, store, rec, relay.RouteLAN, nil)
	if _, err := c.StartHubUpdate(ctx); code(err) != http.StatusConflict || !strings.Contains(err.Error(), "latest release") {
		t.Fatalf("up to date: %v", err)
	}
	up.check = UpdateCheck{Current: "0.0.5", Latest: "0.0.6", Available: true, Manual: "needs someone at the Hub: click Update"}
	if _, err := c.StartHubUpdate(ctx); code(err) != http.StatusConflict || !strings.Contains(err.Error(), "needs someone at the Hub") {
		t.Fatalf("manual: %v", err)
	}
	if info, _ := c.HubUpdate(ctx, false); info.CanUpdate || info.Manual == "" {
		t.Fatalf("manual info %+v", info)
	}
	up.check, up.fail = UpdateCheck{Current: "0.0.5", Latest: "0.0.6", Available: true}, errors.New("signature refused")
	if _, err := c.StartHubUpdate(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, func() bool {
		st, _ := c.HubUpdateStatus(ctx)
		return st.State == "failed" && st.Error == "signature refused"
	})
	if up.updates.Load() != 1 {
		t.Fatalf("%d updates", up.updates.Load())
	}
	e.srv.opts.Updater = nil
	if _, err := c.StartHubUpdate(ctx); code(err) != http.StatusNotImplemented {
		t.Fatalf("no updater: %v", err)
	}
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
