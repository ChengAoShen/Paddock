package agentd

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/acp/acptest"
)

// fakeVendor stands in for the gateway's direct pick of one vendor's
// accounts: a and b, each its own sign-in home, a run out when told so.
type fakeVendor struct {
	mu    sync.Mutex
	homes map[string]string
	spent map[string]time.Time
	order []string
	// turned are the accounts whose turn's end the gateway was told of.
	turned []string
}

func newFakeVendor(t *testing.T, names ...string) *fakeVendor {
	t.Helper()
	root := t.TempDir()
	v := &fakeVendor{homes: map[string]string{}, spent: map[string]time.Time{}, order: names}
	for _, n := range names {
		v.homes[n] = filepath.Join(root, n)
	}
	oldAsk, oldPost := askDirect, gatewayPost
	askDirect = func(_, kind, _ string, avoid ...string) (directPick, bool) { return v.pick(kind, avoid), true }
	gatewayPost = func(_, path string, body any) bool {
		if path == "/paddock/direct/turned" {
			b, _ := json.Marshal(body)
			var req struct {
				Account string `json:"account"`
			}
			_ = json.Unmarshal(b, &req)
			v.mu.Lock()
			v.turned = append(v.turned, req.Account)
			v.mu.Unlock()
		}
		if path == "/paddock/direct/spent" {
			b, _ := json.Marshal(body)
			var req struct {
				Account string    `json:"account"`
				Until   time.Time `json:"until"`
			}
			_ = json.Unmarshal(b, &req)
			v.mu.Lock()
			v.spent[strings.TrimPrefix(req.Account, "claude/")] = req.Until
			v.mu.Unlock()
		}
		return true
	}
	t.Cleanup(func() { askDirect, gatewayPost = oldAsk, oldPost })
	return v
}

func (v *fakeVendor) pick(kind string, avoid []string) directPick {
	v.mu.Lock()
	defer v.mu.Unlock()
	p := directPick{Kind: kind}
	for _, n := range v.order {
		a := directAcct{Provider: kind, ID: n, Label: n + "@example.com", Home: v.homes[n], Used: 10, Usable: true}
		if until, ok := v.spent[n]; ok {
			a.Usable, a.Why, a.Until = false, "quota", until
		}
		for _, x := range avoid {
			if x == a.key() {
				a.Usable = false
			}
		}
		if a.Usable && p.Next == "" {
			p.Next = a.key()
		}
		if !a.Usable && !a.Until.IsZero() && (p.Until.IsZero() || a.Until.Before(p.Until)) {
			p.Until = a.Until
		}
		p.Accounts = append(p.Accounts, a)
	}
	if p.Next != "" {
		p.Until = time.Time{}
	}
	return p
}

// sayings are the agent's messages since seq, joined.
func switches(t *testing.T, m *Manager, id string) []AccountSwitch {
	t.Helper()
	all, _ := m.store.ReadEvents(id, 0)
	var out []AccountSwitch
	for _, e := range all {
		if e.Kind == EventAccountSwitch {
			var sw AccountSwitch
			_ = json.Unmarshal(e.Data, &sw)
			out = append(out, sw)
		}
	}
	return out
}

// Two Claude accounts: when the first runs out, the conversation moves to
// the second by itself (the program started again in its home, the same
// conversation resumed), says so, and goes on. With both out it waits for
// the first one back.
func TestDirectSessionMovesToTheNextAccount(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	v := newFakeVendor(t, "a", "b")
	m := fakeAs(t, "claude", "")
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "claude", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if meta.Gateway || meta.Account == nil || meta.Account.Key != "claude/a" || meta.Account.Home != v.homes["a"] {
		t.Fatalf("not direct on a: %+v %+v", meta, meta.Account)
	}
	id := meta.ID
	waitStatus(t, m, id, StatusIdle)
	acpID := m.get(id).Meta().ACPSession
	if err := m.Prompt(ctx, id, PromptRequest{Text: "quota-at a"}); err != nil {
		t.Fatal(err)
	}
	// moved to b, and going on there by itself
	deadline := time.Now().Add(10 * time.Second)
	for {
		if s := m.get(id); s != nil {
			if mt := s.Meta(); mt.Account != nil && mt.Account.Key == "claude/b" && mt.Status == StatusIdle && mt.Turns >= 2 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("not moved to b: %+v", m.get(id))
		}
		time.Sleep(20 * time.Millisecond)
	}
	got := m.get(id).Meta()
	if got.ACPSession != acpID {
		t.Fatalf("another conversation: %q, was %q", got.ACPSession, acpID)
	}
	sw := switches(t, m, id)
	if len(sw) != 1 || sw[0].From != "a@example.com" || sw[0].To != "b@example.com" || sw[0].Why != "quota" || sw[0].Window != "5h" ||
		time.Until(sw[0].Until) < 2*time.Hour {
		t.Fatalf("the line: %+v", sw)
	}
	ch, _ := m.Events(ctx, id, lastSeq(t, m, id))
	if err := m.Prompt(ctx, id, PromptRequest{Text: "quota-at a"}); err != nil {
		t.Fatal(err)
	}
	out := until(t, m, ch, "", isKind(EventTurnEnd))
	if !strings.Contains(out, "home: b") { // the "continue" ended just now
		out = until(t, m, ch, "", isKind(EventTurnEnd))
	}
	if !strings.Contains(out, "home: b") {
		t.Fatalf("not run in b's home: %q", out)
	}

	// both out: it waits for the first one back, and says until when
	if err := m.Prompt(ctx, id, PromptRequest{Text: "quota-at b"}); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(10 * time.Second)
	for {
		mt, _ := m.Session(id)
		if mt.Allowance != nil {
			if want := v.spent["a"]; !mt.Allowance.Until.Equal(want) && !(want.IsZero()) {
				t.Fatalf("waits until %v, want %v", mt.Allowance.Until, want)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not waiting: %+v", mt)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(switches(t, m, id)); n != 1 {
		t.Fatalf("moved again with none left: %d", n)
	}
}

// Claude Code refusing the conversation on the account it moved to: the
// session goes on through the gateway, held to the vendor's accounts, and
// the refused prompt is sent again there.
func TestRefusedAfterMoveGoesThroughTheGateway(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	newFakeVendor(t, "a", "b")
	m := fakeWith(t, map[string]string{acptest.RefuseHomeEnv: "b"})
	a, _ := m.reg.Get("fake")
	a.ID = "claude"
	m.reg.Add(a)
	m.opts.Gateway = "http://127.0.0.1:9" // nothing there: only the URL is given
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "claude", Dir: t.TempDir(), Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, meta.ID, StatusIdle)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "quota-at a"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second) // a busy machine is slow, never stuck
	for {
		if s := m.get(meta.ID); s != nil {
			if mt := s.Meta(); mt.Gateway && mt.Only == "claude" && mt.Status == StatusIdle && mt.Turns >= 2 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("not through the gateway: %+v", m.get(meta.ID))
		}
		time.Sleep(20 * time.Millisecond)
	}
	sw := switches(t, m, meta.ID)
	if len(sw) != 2 || sw[0].Why != "quota" || sw[1].Why != "refused" || sw[1].Route != "gateway" {
		t.Fatalf("%+v", sw)
	}
}

// A pinned account is never left: out of allowance, the session waits for it.
func TestPinnedAccountWaits(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	newFakeVendor(t, "a", "b")
	m := fakeAs(t, "claude", "")
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "claude", Dir: t.TempDir(), Account: "claude/b"})
	if err != nil || meta.Account == nil || meta.Account.Key != "claude/b" || !meta.Account.Pinned {
		t.Fatalf("pin: %+v %v", meta.Account, err)
	}
	waitStatus(t, m, meta.ID, StatusIdle)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "quota-at b"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		mt, _ := m.Session(meta.ID)
		if mt.Allowance != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("not waiting: %+v", mt)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if sw := switches(t, m, meta.ID); len(sw) != 0 {
		t.Fatalf("a pinned account was left: %+v", sw)
	}
}

// The person's choice of account for the next turn: an idle session moves
// at once and stays there.
func TestSetAccountMovesNow(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	newFakeVendor(t, "a", "b")
	m := fakeAs(t, "claude", "")
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "claude", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, meta.ID, StatusIdle)
	got, err := m.SetAccount(ctx, meta.ID, "claude/b")
	if err != nil || got.Account == nil || got.Account.Key != "claude/b" || !got.Account.Pinned {
		t.Fatalf("%+v %v", got.Account, err)
	}
	waitStatus(t, m, meta.ID, StatusIdle)
	if _, err := m.SetAccount(ctx, meta.ID, "auto"); err != nil {
		t.Fatal(err)
	}
	if mt, _ := m.Session(meta.ID); mt.Account.Pinned {
		t.Fatal("auto kept the pin")
	}
	if sw := switches(t, m, meta.ID); len(sw) != 1 || sw[0].Why != "person" {
		t.Fatalf("%+v", sw)
	}
}

// A turn on a direct session's account ends: the gateway is told, so it
// reads that account's usage (gateway usagewhen.go).
func TestTurnEndTellsTheGateway(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	v := newFakeVendor(t, "a", "b")
	m := fakeAs(t, "claude", "")
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "claude", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, meta.ID, StatusIdle)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "hello"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		v.mu.Lock()
		got := slices.Clone(v.turned)
		v.mu.Unlock()
		if len(got) > 0 {
			if len(got) != 1 || got[0] != "claude/a" {
				t.Fatalf("told %v, want [claude/a]", got)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the gateway was not told of the turn's end")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
