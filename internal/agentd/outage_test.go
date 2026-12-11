package agentd

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
)

// outageManagerAt is an agentd with the fake agent in home, and a
// function that starts another one there (agentd after a restart).
func outageManagerAt(t *testing.T, home string) (*Manager, func() *Manager) {
	t.Helper()
	reg := &Registry{agents: map[string]Agent{}}
	env := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	reg.Add(Agent{ID: "fake", Name: "Fake", Icon: "fake", Command: acptest.Command(), Args: acptest.Args(), Env: env})
	start := func() *Manager {
		m, err := New(Options{Home: home, Registry: reg})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		return m
	}
	return start(), start
}

// idleSession makes a session and waits until it is idle.
func idleSession(t *testing.T, m *Manager, req CreateRequest) (Meta, <-chan Event) {
	t.Helper()
	if req.Dir == "" {
		req.Dir = t.TempDir()
	}
	meta, err := m.Create(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	nextEvent(t, ch, func(ev Event) bool { return ev.Kind == EventStatus && strings.Contains(string(ev.Data), `"idle"`) })
	return m.get(meta.ID).Meta(), ch
}

// exited waits until the session's program is seen to have ended.
func exited(t *testing.T, m *Manager, id string) Meta {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		meta, err := m.Session(id)
		if err != nil {
			t.Fatal(err)
		}
		if meta.Status == StatusExited && m.get(id) == nil {
			return meta
		}
		if time.Now().After(deadline) {
			t.Fatalf("the session did not end: %+v", meta)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func listed(t *testing.T, m *Manager, id string) Meta {
	t.Helper()
	all, err := m.Sessions()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range all {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("session %s is not in the list of %d", id, len(all))
	return Meta{}
}

// resumed resumes the session and runs one more turn in it.
func resumed(t *testing.T, m *Manager, id, acpSession string) {
	t.Helper()
	ctx := context.Background()
	if _, err := m.Resume(ctx, id); err != nil {
		t.Fatalf("resume: %v", err)
	}
	var since int64
	if past, _ := m.store.ReadEvents(id, 0); len(past) > 0 {
		since = past[len(past)-1].Seq
	}
	ch, err := m.Events(ctx, id, since)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Prompt(ctx, id, PromptRequest{Text: "hello again"}); err != nil {
		t.Fatal(err)
	}
	var end struct {
		Error string `json:"error"`
	}
	ev := nextEvent(t, ch, isKind(EventTurnEnd))
	_ = json.Unmarshal(ev.Data, &end)
	got, _ := m.Session(id)
	if end.Error != "" || got.Outage != nil || got.Status != StatusIdle || got.ACPSession != acpSession {
		t.Fatalf("after the resume: %+v (outage %+v, turn error %q), want idle on %s", got, got.Outage, end.Error, acpSession)
	}
}

// A program that is killed leaves its session where it was: listed,
// saying it is disconnected and why, with the handle a resume loads; so
// too after agentd restarts, and a resume carries the conversation on.
func TestKilledAgentStaysAndResumes(t *testing.T) {
	home := t.TempDir()
	m, restart := outageManagerAt(t, home)
	meta, ch := idleSession(t, m, CreateRequest{Agent: "fake"})
	text, _ := turn(t, m, ch, meta.ID, "pid", nil)
	_, num, _ := strings.Cut(strings.TrimSpace(text), "pid: ")
	pid, err := strconv.Atoi(strings.TrimSpace(num))
	if err != nil {
		t.Fatalf("no pid in %q", text)
	}
	p, _ := os.FindProcess(pid)
	if err := p.Kill(); err != nil {
		t.Fatal(err)
	}
	got := exited(t, m, meta.ID)
	o := got.Outage
	if o == nil || o.Kind != OutageDisconnected || o.Reason == "" || o.From != "exit" || o.Resume == "" || o.Resume != meta.ACPSession || o.Running {
		t.Fatalf("outage %+v of %+v", o, got)
	}
	if l := listed(t, m, meta.ID); l.Outage == nil || l.Status != StatusExited {
		t.Fatalf("listed as %+v", l)
	}
	evs, _ := m.store.ReadEvents(meta.ID, 0)
	var told bool
	for _, e := range evs {
		told = told || (e.Kind == EventOutage && strings.Contains(string(e.Data), OutageDisconnected))
	}
	if !told {
		t.Error("no outage event in the session's log")
	}
	// agentd restarts: the outage and its handle were kept.
	m.Close()
	m2 := restart()
	if l := listed(t, m2, meta.ID); l.Outage == nil || l.Outage.Kind != OutageDisconnected || l.Outage.Resume != meta.ACPSession || l.Outage.From != "exit" {
		t.Fatalf("after the restart: %+v", l.Outage)
	}
	resumed(t, m2, meta.ID, meta.ACPSession)
}

// agentd itself stopping without stopping its sessions (a crash, a
// kill, the power) leaves them live in the index: they read as
// disconnected, with why, and resume.
func TestSessionOfDeadAgentdIsDisconnected(t *testing.T) {
	home := t.TempDir()
	m, restart := outageManagerAt(t, home)
	meta, _ := idleSession(t, m, CreateRequest{Agent: "fake"})
	m.Close()
	// As the index was when agentd died: the session still running.
	m2 := restart()
	kept, err := m2.store.Load(meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	kept.Status = StatusRunning
	if err := m2.store.Save(kept); err != nil {
		t.Fatal(err)
	}
	for _, got := range []Meta{listed(t, m2, meta.ID), func() Meta { s, _ := m2.Session(meta.ID); return s }()} {
		if got.Status != StatusExited || got.Outage == nil || got.Outage.Kind != OutageDisconnected || got.Outage.From != "restart" || got.Outage.Resume != meta.ACPSession {
			t.Fatalf("read as %s %+v", got.Status, got.Outage)
		}
	}
	resumed(t, m2, meta.ID, meta.ACPSession)
}

// A program that ends because its vendor refused for want of allowance
// is exhausted, not just disconnected: it says until when, and resumes.
func TestQuotaExitIsExhausted(t *testing.T) {
	m, _ := outageManagerAt(t, t.TempDir())
	meta, _ := idleSession(t, m, CreateRequest{Agent: "fake"})
	if err := m.Prompt(context.Background(), meta.ID, PromptRequest{Text: "die API Error: 429 Too Many Requests: quota exceeded, try again in 3h 5m"}); err != nil {
		t.Fatal(err)
	}
	got := exited(t, m, meta.ID)
	o := got.Outage
	if o == nil || o.Kind != OutageExhausted || o.From != "exit" || !strings.Contains(o.Reason, "429") || o.Provider != "fake" || o.Resume != meta.ACPSession {
		t.Fatalf("outage %+v", o)
	}
	if d := time.Until(o.Until); d < 3*time.Hour || d > 3*time.Hour+6*time.Minute {
		t.Errorf("back in %v, want 3h5m", d)
	}
	if l := listed(t, m, meta.ID); l.Outage == nil || l.Outage.Kind != OutageExhausted {
		t.Fatalf("listed as %+v", l.Outage)
	}
	resumed(t, m, meta.ID, meta.ACPSession)
}

// A turn refused for want of allowance, the program still running: the
// session is exhausted where it is, idle, and the next turn that ends
// well clears it. A subagent's refusal reaches the session that ran it,
// and outlasts that turn, which itself ended well.
func TestQuotaInTheStreamIsExhausted(t *testing.T) {
	m, _ := outageManagerAt(t, t.TempDir())
	meta, ch := idleSession(t, m, CreateRequest{Agent: "fake", Model: "fake-large"})
	ctx := context.Background()
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "quota"}); err != nil {
		t.Fatal(err)
	}
	ev := nextEvent(t, ch, isKind(EventTurnEnd))
	var end struct {
		Kind   string  `json:"error_kind"`
		Outage *Outage `json:"outage"`
	}
	_ = json.Unmarshal(ev.Data, &end)
	if end.Kind != ErrorKindQuota || end.Outage == nil {
		t.Fatalf("turn end %s", ev.Data)
	}
	got, _ := m.Session(meta.ID)
	o := got.Outage
	if got.Status != StatusIdle || o == nil || o.Kind != OutageExhausted || o.From != "turn" || !o.Running || o.Model != "fake-large" {
		t.Fatalf("after the refused turn: %s %+v", got.Status, o)
	}
	if d := time.Until(o.Until); d < 2*time.Hour+29*time.Minute || d > 2*time.Hour+31*time.Minute {
		t.Errorf("back in %v, want 2h30m", d)
	}
	if text, _ := turn(t, m, ch, meta.ID, "hello", nil); !strings.Contains(text, "hello") {
		t.Fatalf("the next turn: %q", text)
	}
	if got, _ := m.Session(meta.ID); got.Outage != nil {
		t.Fatalf("still exhausted after a turn that ended well: %+v", got.Outage)
	}
	// The subagent's refusal.
	turn(t, m, ch, meta.ID, "subquota", nil)
	got, _ = m.Session(meta.ID)
	o = got.Outage
	if got.Status != StatusIdle || o == nil || o.Kind != OutageExhausted || o.From != "subagent" || !o.Running || !strings.Contains(o.Reason, "429") {
		t.Fatalf("after the subagent's refusal: %s %+v", got.Status, o)
	}
	if d := time.Until(o.Until); d < 80*time.Second || d > 91*time.Second {
		t.Errorf("back in %v, want 90s", d)
	}
}

// A pool session whose program ends while the gateway holds it for want
// of allowance names the account that rests and when it is back.
func TestPoolExitNamesTheAccount(t *testing.T) {
	var held atomic.Bool
	held.Store(true)
	m := holdGateway(t, time.Hour, &held)
	meta, _ := idleSession(t, m, CreateRequest{Agent: "fake", Pool: true})
	if err := m.Prompt(context.Background(), meta.ID, PromptRequest{Text: "die stream ended"}); err != nil {
		t.Fatal(err)
	}
	o := exited(t, m, meta.ID).Outage
	if o == nil || o.Kind != OutageExhausted || o.Account != "a@x" || o.Provider != "pool" || o.Model != "pool/m" {
		t.Fatalf("outage %+v", o)
	}
	if d := time.Until(o.Until); d < 59*time.Minute || d > 61*time.Minute {
		t.Errorf("back in %v, want an hour", d)
	}
}

func TestQuotaWords(t *testing.T) {
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		text  string
		quota bool
		in    time.Duration
	}{
		{"API Error: 429 Too Many Requests", true, 0},
		{"rate_limit_error: try again in 2h 30m", true, 150 * time.Minute},
		{"You've hit your limit · resets 2026-12-11T15:00:00Z", true, 5 * time.Hour},
		{"RESOURCE_EXHAUSTED: quota exceeded. Please retry in 41.5s", true, 41500 * time.Millisecond},
		{"insufficient_quota", true, 0},
		{"retry after 30 seconds", false, 30 * time.Second},
		{"connection reset by peer", false, 0},
		{"exit status 1", false, 0},
		{"wrote 4290 bytes", false, 0},
	} {
		if got := quotaError(c.text); got != c.quota {
			t.Errorf("quotaError(%q) = %v", c.text, got)
		}
		var want time.Time
		if c.in > 0 {
			want = now.Add(c.in)
		}
		if got := quotaUntil(c.text, now); !got.Equal(want) {
			t.Errorf("quotaUntil(%q) = %v, want %v", c.text, got, want)
		}
	}
}
