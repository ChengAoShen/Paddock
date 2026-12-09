package agentd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
)

// holdGateway is a gateway that says every session waits for allowance
// for wait from the moment it is asked, while held is set.
func holdGateway(t *testing.T, wait time.Duration, held *atomic.Bool) *Manager {
	t.Helper()
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !held.Load() || !strings.HasPrefix(r.URL.Path, "/paddock/holds/") {
			http.NotFound(w, r)
			return
		}
		now := time.Now()
		_ = json.NewEncoder(w).Encode(map[string]any{"model": "pool/m", "at": now, "until": now.Add(wait),
			"message": "Out of allowance for pool/m", "resting": []map[string]any{{"provider": "pool", "account": "a@x", "why": "used_up", "until": now.Add(wait)}}})
	}))
	t.Cleanup(gw.Close)
	reg := &Registry{agents: map[string]Agent{}}
	env := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	reg.Add(Agent{ID: "fake", Name: "Fake", Icon: "fake", Command: acptest.Command(), Args: acptest.Args(), Env: env})
	m, err := New(Options{Home: t.TempDir(), Registry: reg, Gateway: gw.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

// A turn the gateway ended for want of allowance: the session is idle and
// waits, says until when, and goes on by itself when the time comes.
func TestAllowanceWaitThenGoesOn(t *testing.T) {
	allowanceMargin = 20 * time.Millisecond
	t.Cleanup(func() { allowanceMargin = 5 * time.Second })
	var held atomic.Bool
	held.Store(true)
	m := holdGateway(t, 400*time.Millisecond, &held)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Pool: true, Prompt: &PromptRequest{Text: "hello"}})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	var end map[string]any
	until(t, m, ch, "", func(e Event) bool {
		if e.Kind == EventTurnEnd {
			_ = json.Unmarshal(e.Data, &end)
			return true
		}
		return false
	})
	if end["error_kind"] != ErrorKindAllowance || end["allowance"] == nil {
		t.Fatalf("turn_end %v", end)
	}
	got, err := m.Session(meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusIdle || got.Allowance == nil || got.Allowance.Until.IsZero() || len(got.Allowance.Resting) != 1 {
		t.Fatalf("meta %+v allowance %+v", got.Status, got.Allowance)
	}
	held.Store(false) // the allowance is back
	var states []string
	text := until(t, m, ch, "", func(e Event) bool {
		if e.Kind == EventAllowance {
			var a AllowanceEvent
			_ = json.Unmarshal(e.Data, &a)
			states = append(states, a.State)
		}
		return e.Kind == EventTurnEnd
	})
	if text != "echo: "+AllowanceContinue || len(states) != 1 || states[0] != "resumed" {
		t.Fatalf("went on with %q, states %v", text, states)
	}
	if got, _ := m.Session(meta.ID); got.Allowance != nil {
		t.Fatalf("still waits: %+v", got.Allowance)
	}
}

// A Stop ends the wait: nothing goes on by itself.
func TestAllowanceWaitCancelled(t *testing.T) {
	allowanceMargin = 20 * time.Millisecond
	t.Cleanup(func() { allowanceMargin = 5 * time.Second })
	var held atomic.Bool
	held.Store(true)
	m := holdGateway(t, 300*time.Millisecond, &held)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Pool: true, Prompt: &PromptRequest{Text: "hello"}})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventTurnEnd))
	if err := m.Cancel(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventAllowance)) // cancelled
	if got, _ := m.Session(meta.ID); got.Allowance != nil {
		t.Fatalf("still waits: %+v", got.Allowance)
	}
	time.Sleep(600 * time.Millisecond)
	if got, _ := m.Session(meta.ID); got.Turns != 1 {
		t.Fatalf("went on after a Stop: %d turns", got.Turns)
	}
}
