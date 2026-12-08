package agentd

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
)

// signInManager is a Manager with a Claude Code-like fake agent and a
// default home whose sign-in the test sets.
func signInManager(t *testing.T) (*Manager, func(*SignIn)) {
	t.Helper()
	var who atomic.Pointer[SignIn]
	reg := &Registry{agents: map[string]Agent{}}
	env := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	// Native "claude" makes it Claude Code to agentd; with no driver asked
	// for it runs its command, the fake.
	reg.Add(Agent{ID: "cc", Name: "Claude Code", Native: "claude", Command: acptest.Command(), Args: acptest.Args(), Env: env})
	m, err := New(Options{Home: t.TempDir(), Registry: reg, SignIn: func() *SignIn { return who.Load() }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	set := func(s *SignIn) {
		who.Store(s)
		m.signIns.mu.Lock()
		m.signIns.at = time.Time{}
		m.signIns.mu.Unlock()
	}
	return m, set
}

func nextAccount(t *testing.T, ch <-chan Event) AccountEvent {
	t.Helper()
	timeout := time.After(15 * time.Second)
	for {
		select {
		case e := <-ch:
			if e.Kind == EventAccount {
				var a AccountEvent
				_ = json.Unmarshal(e.Data, &a)
				return a
			}
		case <-timeout:
			t.Fatal("no account event")
		}
	}
}

// A refused turn keeps its prompt, held; the session records who it began
// as and who is signed in now.
func TestAccountRefusalHoldsPrompt(t *testing.T) {
	m, set := signInManager(t)
	alice := &SignIn{Email: "alice@example.com", Account: "a", Org: "o"}
	set(alice)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "cc", Dir: t.TempDir(), Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	if !meta.SignIn.Same(alice) {
		t.Fatalf("started as %+v", meta.SignIn)
	}
	ch, _ := m.Events(ctx, meta.ID, 0)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "other"}); err != nil {
		t.Fatal(err)
	}
	a := nextAccount(t, ch)
	if a.State != "refused" || !a.Held || !strings.Contains(a.Message, "belongs to another account") || !a.StartedAs.Same(alice) {
		t.Fatalf("account event %+v", a)
	}
	// The turn's end says its kind.
	for e := range ch {
		if e.Kind == EventTurnEnd {
			if !strings.Contains(string(e.Data), acp.ErrorKindAccount) {
				t.Fatalf("turn_end %s", e.Data)
			}
			break
		}
	}
	got, _ := m.Session(meta.ID)
	if !got.QueuePaused || len(got.Queue) != 1 || got.Queue[0].Text != "other" || got.Turns != 0 {
		t.Fatalf("the refused prompt is not held: %+v", got)
	}
	// A prompt sent now waits behind it.
	_ = m.Prompt(ctx, meta.ID, PromptRequest{Text: "later"})
	if got, _ := m.Session(meta.ID); len(got.Queue) != 2 || got.Queue[0].Text != "other" {
		t.Fatalf("queue %+v", got.Queue)
	}
	bob := &SignIn{Email: "bob@example.com", Account: "b", Org: "o"}
	set(bob)
	if got, _ := m.Session(meta.ID); !got.SignInNow.Same(bob) {
		t.Fatalf("now %+v", got.SignInNow)
	}
}

// A direct session resumed under another sign-in sends nothing until the
// user lets it; the turn that then goes through makes that sign-in the
// session's.
func TestResumeUnderAnotherSignInWaits(t *testing.T) {
	m, set := signInManager(t)
	alice := &SignIn{Email: "alice@example.com", Account: "a", Org: "o"}
	set(alice)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "cc", Dir: t.TempDir(), Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, meta.ID, StatusIdle)
	if err := m.Stop(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	bob := &SignIn{Email: "bob@example.com", Account: "b", Org: "o"}
	set(bob)
	if _, err := m.Resume(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	ch, _ := m.Events(ctx, meta.ID, 0)
	if a := nextAccount(t, ch); a.State != "changed" || !a.Held || !a.Now.Same(bob) {
		t.Fatalf("account event %+v", a)
	}
	waitStatus(t, m, meta.ID, StatusIdle)
	_ = m.Prompt(ctx, meta.ID, PromptRequest{Text: "hello"})
	time.Sleep(300 * time.Millisecond)
	if got, _ := m.Session(meta.ID); got.Turns != 0 || !got.QueuePaused || len(got.Queue) != 1 {
		t.Fatalf("sent under another sign-in: %+v", got)
	}
	if err := m.ResumeQueue(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		got, _ := m.Session(meta.ID)
		if got.Turns == 1 && got.Status == StatusIdle && got.SignIn.Same(bob) && got.SignInNow == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after Retry: %+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
