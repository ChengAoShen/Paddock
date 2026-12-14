package gateway

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/translate"
)

// A Claude Code subagent, which sends its lead's session id, is kept apart
// from its lead by x-claude-code-agent-id (magpie's stickKeyOf).
func TestStickKeyKeepsSubagentApart(t *testing.T) {
	delay := stickSaveDelay
	stickSaveDelay = time.Hour // saved here by hand, not after the test's folder is gone
	t.Cleanup(func() { stickSaveDelay = delay })
	var seen atomic.Value
	up := httptest.NewServer(anthropicUp(t, &seen))
	defer up.Close()
	dir := t.TempDir()
	f := false
	g, _ := New(&config.Config{Discover: &f, Providers: []config.Provider{{ID: "an", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"ka", "kb"}, Models: []string{"m"}}}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := g.LoadState(filepath.Join(dir, "state.json")); err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(g.Handler())
	defer gw.Close()
	send := func(agent string) {
		req, _ := http.NewRequest("POST", gw.URL+"/v1/messages", strings.NewReader(`{"model":"an/m","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`))
		req.Header.Set("x-claude-code-session-id", "conv-1")
		if agent != "" {
			req.Header.Set("x-claude-code-agent-id", agent)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
	send("")
	send("sub-7")
	lead, okLead := g.sticky.get("an/m||conv-1")
	sub, okSub := g.sticky.get("an/m||conv-1|agent:sub-7")
	if !okLead || !okSub {
		t.Fatalf("stickies %+v", g.sticky.m)
	}

	// kept on disk beside the state, and read back by a Hub started again
	if err := g.sticky.save(); err != nil {
		t.Fatal(err)
	}
	g2, _ := New(&config.Config{Discover: &f, Providers: []config.Provider{{ID: "an", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"ka", "kb"}, Models: []string{"m"}}}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := g2.LoadState(filepath.Join(dir, "state.json")); err != nil {
		t.Fatal(err)
	}
	if got, ok := g2.sticky.get("an/m||conv-1"); !ok || got.account != lead.account {
		t.Fatalf("lead after restart: %+v %v", got, ok)
	}
	if got, ok := g2.sticky.get("an/m||conv-1|agent:sub-7"); !ok || got.account != sub.account {
		t.Fatalf("subagent after restart: %+v %v", got, ok)
	}

	// an expired one is not read back; the file holds the newest only
	var docs []stickDoc
	b, _ := os.ReadFile(filepath.Join(dir, "stickies.json"))
	json.Unmarshal(b, &docs)
	for i := range docs {
		docs[i].At = docs[i].At.Add(-2 * stickTTL)
	}
	b, _ = json.Marshal(docs)
	os.WriteFile(filepath.Join(dir, "stickies.json"), b, 0o600)
	g3, _ := New(&config.Config{Discover: &f}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	g3.LoadState(filepath.Join(dir, "state.json"))
	if len(g3.sticky.m) != 0 {
		t.Fatalf("expired stickies read back: %+v", g3.sticky.m)
	}
}

// A group's thresholds move a conversation off its account only at a new
// user turn; within a turn (a tool result) it stays on what it cached. An
// account on its overflow credits keeps its conversations past 98%.
func TestStickyMovesOnlyAtUserTurn(t *testing.T) {
	g, _, _ := rulesGW(t, config.Group{ID: "g", Strategy: "order", Models: []string{"a/m", "b/n"}, SwitchAfter: 2})
	now := time.Now()
	old := pool.Now
	pool.Now = func() time.Time { return now }
	t.Cleanup(func() { pool.Now = old })
	st := acctOf(g, "a", "key1")
	st.Fail(pool.FailServer, time.Time{})
	st.Fail(pool.FailServer, time.Time{})
	now = now.Add(5 * time.Minute)
	targets := g.Resolve(t.Context(), "group/g")
	g.sticky.set("conv", targets[0], targets[0].Provider.Accounts()[0], "", "")
	tool := translate.MsgRequest{Messages: []translate.Message{
		{Role: "user", Content: translate.Content{{Type: "text", Text: "go"}}},
		{Role: "assistant", Content: translate.Content{{Type: "tool_use", ID: "t1", Name: "x", Input: json.RawMessage(`{}`)}}},
		{Role: "user", Content: translate.Content{{Type: "tool_result", ToolUseID: "t1"}}}}}
	if p := g.plan(&inbound{model: "group/g", stick: "conv", hub: tool}, targets, 0); !p.stuck || p.ordered[0].a.ID != "key1" {
		t.Fatalf("moved within a turn: %v", p.ordered[0].a.ID)
	}
	if p := g.plan(&inbound{model: "group/g", stick: "conv"}, targets, 0); p.stuck || p.ordered[0].a.ID == "key1" {
		t.Fatalf("not moved at a user turn")
	}

	// on overflow credits: the window full, the account still kept
	st.Succeed()
	st.SetCredits(pool.Credits{On: true, Balance: 50, Told: true})
	st.SetWindow("5h", pool.Window{Kind: pool.Kind5h, UsedPercent: 100, ResetAt: now.Add(time.Hour)})
	seats := []seat{{t: targets[0], a: targets[0].Provider.Accounts()[1]}, {t: targets[0], a: targets[0].Provider.Accounts()[0]}}
	if out, stuck := g.sticky.first("conv", seats); !stuck || out[0].a.ID != "key1" {
		t.Fatalf("an account on overflow credits lost its conversation")
	}
	st.SetCredits(pool.Credits{})
	if _, stuck := g.sticky.first("conv", seats); stuck {
		t.Fatalf("a spent account kept its conversation")
	}
}
