package browser

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// The Chrome extension's service worker (MV3) sleeps after 30 seconds
// without events, and its socket to the bridge closes with it; WebSocket
// traffic keeps it awake (Chrome 116 and later). It does not keep itself
// awake. While paired it has one alarm, every extCheckinPeriod, and on it
// asks the bridge one cheap question, GET /ext/checkin: is there work?
// Only when the answer is yes does it open its socket. The answer is yes
// when
//
//   - an agent's tool call waits for it (Browser.Ensure asks GET /ext/want
//     first, which marks the wait for extWakeWait);
//   - agents drove tabs within extKeepFor, so the socket should stay;
//   - a Resume of the person's waits to be delivered (resumePending).
//
// While agents drive tabs (a command within extKeepFor) the bridge pings
// the connected worker every extPingEvery so it stays between their tool
// calls; after that it gets no traffic and sleeps. An agent's first call
// after a quiet time waits at most one alarm period: extWakeWait is the
// period and a margin.
//
// The status reads of the Browser page (the tab list) are not agent
// commands: an open page does not keep the worker awake.
var (
	extPingEvery     = 20 * time.Second
	extKeepFor       = 10 * time.Minute
	extCheckinPeriod = time.Minute // background.js: CHECKIN_MINUTES
	extWakeWait      = extCheckinPeriod + 30*time.Second
	extWantPoll      = 20 * time.Second // the longest one GET /ext/want waits
	extSilentAfter   = 3 * time.Minute  // with no check-in for this long, it is not there
)

// ExtWaiting is what an agent is told while its tool call waits for the
// extension to check in.
const ExtWaiting = "The Paddock extension checks in every minute; waiting for it…"

// errExtAsleep is what an agent is told when the extension did not
// connect in time.
var errExtAsleep = errors.New("Paddock's Chrome extension did not check in within 90 seconds. " +
	"It checks in every minute while Chrome runs: check that Chrome is open, that the Paddock extension is installed and turned on in chrome://extensions, " +
	"and that it is paired (Paddock › Browser)")

// isDemand: an extension command that agents send (they drive tabs);
// listing the tabs is not one.
func isDemand(typ string) bool {
	switch typ {
	case "cdp", "new_tab", "close_tab", "activate_tab":
		return true
	}
	return false
}

func (eb *ExtBridge) clock() time.Time {
	if eb.now != nil {
		return eb.now()
	}
	return time.Now()
}

// noteDemand records an agent command, and wakes the keepalive.
func (eb *ExtBridge) noteDemand() {
	eb.mu.Lock()
	eb.lastDemand = eb.clock()
	eb.mu.Unlock()
	select {
	case eb.demand <- struct{}{}:
	default:
	}
}

// hasWork is the check-in's answer: whether the extension should connect.
func (eb *ExtBridge) hasWork() bool {
	now := eb.clock()
	eb.mu.Lock()
	want, last := eb.wantUntil, eb.lastDemand
	eb.mu.Unlock()
	switch {
	case now.Before(want):
		return true
	case !last.IsZero() && now.Sub(last) < eb.keepFor:
		return true
	}
	return eb.b.resumePending()
}

// Checkins is how many check-ins the extension made (GET /ext/checkin).
func (eb *ExtBridge) Checkins() int64 { return eb.checkins.Load() }

// handleCheckin answers the extension's alarm: {"work": bool}. It needs
// the pairing token, like the socket.
func (eb *ExtBridge) handleCheckin(w http.ResponseWriter, r *http.Request) {
	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("token")), []byte(eb.tok)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	eb.checkins.Add(1)
	eb.heard()
	eb.b.noteExt(r.URL.Query().Get("v"), r.Header.Get("Origin"))
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]bool{"work": eb.hasWork()})
}

// heard notes that the extension spoke: it is there.
func (eb *ExtBridge) heard() {
	eb.mu.Lock()
	eb.lastHeard = eb.clock()
	eb.mu.Unlock()
}

// Silent tells whether the extension, paired, has not been heard from for
// extSilentAfter: it was removed or turned off, or Chrome is closed. It
// checks in every minute otherwise.
func (eb *ExtBridge) Silent() bool {
	eb.mu.Lock()
	defer eb.mu.Unlock()
	return eb.extConn == nil && eb.clock().Sub(eb.lastHeard) > extSilentAfter
}

// handleState answers {"silent": bool}: the status page of the app on this
// machine, which has no bridge of its own, asks it.
func (eb *ExtBridge) handleState(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(map[string]bool{"silent": eb.Silent()})
}

// ExtSilent asks the bridge whether the paired extension is silent (see
// ExtBridge.Silent); false when it cannot be known.
func (b *Browser) ExtSilent(ctx context.Context) bool {
	if b.Settings.EffectiveMode() != ModeExtension || !b.ExtPaired() {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", b.ExtEndpoint()+"/ext/state", nil)
	if err != nil {
		return false
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	var st struct {
		Silent bool `json:"silent"`
	}
	return res.StatusCode == http.StatusOK && json.NewDecoder(res.Body).Decode(&st) == nil && st.Silent
}

// handleWant is an agent's tool call waiting for the extension: the
// next check-in is told there is work. It answers once the extension is
// connected, or after ?wait= seconds (at most extWantPoll):
// {"connected": bool}.
func (eb *ExtBridge) handleWant(w http.ResponseWriter, r *http.Request) {
	eb.mu.Lock()
	if until := eb.clock().Add(extWakeWait); until.After(eb.wantUntil) {
		eb.wantUntil = until
	}
	connCh := eb.connCh
	eb.mu.Unlock()
	wait, _ := strconv.Atoi(r.URL.Query().Get("wait"))
	d := min(time.Duration(wait)*time.Second, extWantPoll)
	if !eb.Connected() && d > 0 {
		t := time.NewTimer(d)
		select {
		case <-connCh:
		case <-t.C:
		case <-r.Context().Done():
		case <-eb.ctx.Done():
		}
		t.Stop()
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]bool{"connected": eb.Connected()})
}

// keepAlive pings the extension while agents drive it, so its worker does
// not sleep between their tool calls; otherwise it waits for demand and
// sends nothing.
func (eb *ExtBridge) keepAlive(ctx context.Context) {
	for {
		eb.mu.Lock()
		last := eb.lastDemand
		eb.mu.Unlock()
		if last.IsZero() || eb.clock().Sub(last) >= eb.keepFor {
			select {
			case <-ctx.Done():
				return
			case <-eb.demand:
				continue
			}
		}
		t := time.NewTimer(eb.pingEvery)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		eb.tellOverlay(false)
		_ = eb.sendExt(ctx, extMsg{Type: "ping"})
	}
}

// extSeenPath records that the extension has connected (paired) once.
func (b *Browser) extSeenPath() string { return filepath.Join(b.Dir(), "extension-seen") }

func (b *Browser) markExtSeen() {
	if _, err := os.Stat(b.extSeenPath()); err == nil {
		return
	}
	if os.MkdirAll(b.Dir(), 0o700) == nil {
		_ = os.WriteFile(b.extSeenPath(), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
	}
}

// ExtPaired reports whether the extension has connected to this home's
// bridge before: asleep, it is paired still.
func (b *Browser) ExtPaired() bool {
	_, err := os.Stat(b.extSeenPath())
	return err == nil
}

// A Resume the extension did not get (it was asleep) is kept here, so it
// is sent when it connects next, after a Hub restart too.
func (b *Browser) resumePath() string { return filepath.Join(b.Dir(), "ext-resume") }

func (b *Browser) resumePending() bool {
	_, err := os.Stat(b.resumePath())
	return err == nil
}

func (b *Browser) setResumePending(on bool) {
	if !on {
		_ = os.Remove(b.resumePath())
		return
	}
	if os.MkdirAll(b.Dir(), 0o700) == nil {
		_ = os.WriteFile(b.resumePath(), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600)
	}
}

// waitExtension waits for the extension to connect to the bridge, up to
// extWakeWait: its worker may be asleep until its next check-in. waiting,
// when set, is told once that it waits.
func (b *Browser) waitExtension(ctx context.Context, waiting func(string)) error {
	if b.Running(ctx) != nil {
		return nil
	}
	if waiting != nil {
		waiting(ExtWaiting)
	}
	end := time.Now().Add(extWakeWait)
	for {
		left := time.Until(end)
		if left <= 0 {
			return errExtAsleep
		}
		// The bridge holds the request until the extension connects.
		secs := int(min(left, extWantPoll) / time.Second)
		start := time.Now()
		err := b.want(ctx, max(secs, 1))
		if b.Running(ctx) != nil {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil && time.Since(start) < time.Second {
			// No bridge (yet): try again in a second.
			t := time.NewTimer(time.Second)
			select {
			case <-ctx.Done():
				t.Stop()
				return ctx.Err()
			case <-t.C:
			}
		}
	}
}

// want asks the bridge to wake the extension and waits up to secs for it.
func (b *Browser) want(ctx context.Context, secs int) error {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(secs)*time.Second+5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", b.ExtEndpoint()+"/ext/want?wait="+strconv.Itoa(secs), nil)
	if err != nil {
		return err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("bridge: " + res.Status)
	}
	return nil
}
