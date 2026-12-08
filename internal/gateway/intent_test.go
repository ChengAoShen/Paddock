package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/pool"
)

func hashAcct(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:12]
}

// A pooled Claude session asking a 1M-context model gets it where the
// account's plan includes it (claude --model '<model>[1m]'), and runs with
// the standard window, said in the routing log, where it does not; fast
// mode and the effort asked reach Claude Code the same way.
func TestClaudeLongFastEffortThroughPool(t *testing.T) {
	gw, g := claudeGWMode(t, "print", claudeHomePlan(t, "max@example.com", "max", "claude-opus-4-6", "claude-opus-5-5"))
	code, body := post(t, gw.URL+"/v1/messages", `{"model":"claude/claude-opus-4-6[1m]","max_tokens":5,"stream":true,
		"output_config":{"effort":"xhigh"},"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "model=claude-opus-4-6[1m] effort=xhigh fast=false") {
		t.Fatalf("1M on max: %d %s", code, body)
	}
	// fast mode, asked the Anthropic way, on a model that has it
	code, body = post(t, gw.URL+"/v1/messages", `{"model":"claude/claude-opus-5-5","max_tokens":5,"stream":true,"speed":"fast",
		"messages":[{"role":"user","content":"fast please"}]}`)
	if code != 200 || !strings.Contains(body, "model=claude-opus-5-5 effort= fast=true") {
		t.Fatalf("fast: %d %s", code, body)
	}
	// fast asked of a model without it: standard speed, and the log says so
	code, body = post(t, gw.URL+"/v1/messages", `{"model":"claude/claude-opus-4-6","max_tokens":5,"stream":true,"speed":"fast",
		"messages":[{"role":"user","content":"fast again"}]}`)
	if code != 200 || !strings.Contains(body, "fast=false") || !hasNotice(g.Routes()[0], "fast mode") {
		t.Fatalf("fast fallback: %d %s %+v", code, body, g.Routes()[0])
	}
	// an effort said in the Responses way keeps its level (a thinking
	// budget's translation would have made xhigh high)
	code, body = post(t, gw.URL+"/v1/responses", `{"model":"claude/claude-opus-5-5","stream":true,"reasoning":{"effort":"xhigh"},"input":"effort"}`)
	if code != 200 || !strings.Contains(body, "effort=xhigh") {
		t.Fatalf("responses effort: %d %s", code, body)
	}
	// Codex's fast, its service tier, is Claude's fast mode
	code, body = post(t, gw.URL+"/v1/responses", `{"model":"claude/claude-opus-5-5","stream":true,"service_tier":"fast","input":"codex fast"}`)
	if code != 200 || !strings.Contains(body, "fast=true") {
		t.Fatalf("service tier fast: %d %s", code, body)
	}
}

func hasNotice(r RouteEntry, s string) bool {
	for _, n := range r.Notices {
		if strings.Contains(n, s) {
			return true
		}
	}
	return false
}

// On a plan that has Opus 4.6's 1M only on usage credits, the request runs
// with the standard window, and the routing log says why.
func TestClaudeLongFallsBackVisibly(t *testing.T) {
	gw, g := claudeGWMode(t, "print", claudeHomePlan(t, "pro@example.com", "pro", "claude-opus-4-6"))
	code, body := post(t, gw.URL+"/v1/messages", `{"model":"claude-opus-4-6[1m]","max_tokens":5,"stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "model=claude-opus-4-6 effort") {
		t.Fatalf("%d %s", code, body)
	}
	r := g.Routes()[0]
	if !hasNotice(r, "usage credits") || !hasNotice(r, "pro@example.com") {
		t.Fatalf("no notice: %+v", r)
	}
}

// Claude Code's own notice that fast mode fell back reaches the log.
func TestClaudeFastFallbackNotice(t *testing.T) {
	gw, g := claudeGWMode(t, "print", claudeHomePlan(t, "max@example.com", "max", "claude-opus-5-5"))
	code, body := post(t, gw.URL+"/v1/messages", `{"model":"claude/claude-opus-5-5","max_tokens":5,"stream":true,"speed":"fast",
		"messages":[{"role":"user","content":"CREDITS_OUT"}]}`)
	if code != 200 || !hasNotice(g.Routes()[0], "Out of usage credits") {
		t.Fatalf("%d %s %+v", code, body, g.Routes()[0])
	}
}

// The model list offers the [1m] variants a plan of the pool includes.
func TestModelListOffersLongVariants(t *testing.T) {
	gw, _ := claudeGWMode(t, "print", claudeHomePlan(t, "max@example.com", "max", "claude-opus-4-6", "claude-sonnet-4-6", "claude-opus-5-5"))
	resp, err := http.Get(gw.URL + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	s := string(b)
	if !strings.Contains(s, `"claude/claude-opus-4-6[1m]"`) || strings.Contains(s, "sonnet-4-6[1m]") || strings.Contains(s, "opus-5-5[1m]") {
		t.Fatalf("%s", s)
	}
	var st Status
	resp, _ = http.Get(gw.URL + "/paddock/status")
	_ = json.NewDecoder(resp.Body).Decode(&st)
	resp.Body.Close()
	c := st.Providers[0].Accounts[0].Caps
	if c == nil || len(c.Long) != 1 || len(c.LongCredits) != 1 || len(c.Fast) != 1 {
		t.Fatalf("caps %+v", c)
	}
}

// An account whose "Week · Opus" is used up is passed over for Opus, its
// plan's windows having room, and still serves Sonnet; the refusal rests
// nothing.
func TestModelWindowExhaustion(t *testing.T) {
	a := claudeHomePlan(t, "a@example.com", "max")
	b := claudeHomePlan(t, "b@example.com", "max")
	if err := os.WriteFile(filepath.Join(a, ".fake-opus-spent"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	gw, g := claudeGWMode(t, "print", a, b)
	g.strategy["claude"] = pool.Ordered
	ask := func(model, text string) RouteEntry {
		t.Helper()
		code, body := post(t, gw.URL+"/v1/messages", `{"model":"claude/`+model+`","max_tokens":5,"stream":true,"messages":[{"role":"user","content":"`+text+`"}]}`)
		if code != 200 {
			t.Fatalf("%s: %d %s", model, code, body)
		}
		return g.Routes()[0]
	}
	if r := ask("claude-opus-4-8", "one"); r.Account != "b@example.com" {
		t.Fatalf("opus went to %+v", r)
	}
	accts := g.Snapshot().Providers[0].Accounts
	if !accts[0].RestUntil.IsZero() || accts[0].Windows["seven_day_opus"].Model != "opus" {
		t.Fatalf("a rested, or its opus window unread: %+v", accts[0])
	}
	if r := ask("claude-sonnet-5-5", "two"); r.Account != "a@example.com" {
		t.Fatalf("sonnet went to %+v", r)
	}
	// the next Opus request is not sent to a at all
	if r := ask("claude-opus-4-8", "three"); r.Account != "b@example.com" || strings.HasPrefix(r.Reason, "failover") {
		t.Fatalf("opus tried a again: %+v", r)
	}
}
