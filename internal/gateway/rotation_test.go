package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
)

// keyed is an Anthropic-format upstream whose keys answer as told: "ok",
// "spent" (a 429 for a used-up plan window, renewing at reset) or "down"
// (a 500). It counts which key served each request.
type keyed struct {
	mu     sync.Mutex
	how    map[string]string
	served []string
	reset  time.Time
	seen   atomic.Value
}

func (k *keyed) set(key, how string) { k.mu.Lock(); k.how[key] = how; k.mu.Unlock() }

func (k *keyed) handler(t *testing.T) http.HandlerFunc {
	good := anthropicUp(t, &k.seen)
	return func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("x-api-key")
		k.mu.Lock()
		how := k.how[key]
		reset := k.reset
		k.mu.Unlock()
		switch how {
		case "spent":
			w.WriteHeader(429)
			fmt.Fprintf(w, `{"type":"error","error":{"type":"rate_limit_error","message":"usage limit reached|%d"}}`, reset.Unix())
			return
		case "down":
			w.WriteHeader(500)
			fmt.Fprint(w, `{"type":"error","error":{"type":"api_error","message":"boom"}}`)
			return
		}
		k.mu.Lock()
		k.served = append(k.served, key)
		k.mu.Unlock()
		good(w, r)
	}
}

func (k *keyed) last() string {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.served) == 0 {
		return ""
	}
	return k.served[len(k.served)-1]
}

// keyedGW is a gateway with one Anthropic-format provider "a" of keys,
// ordered by strategy.
func keyedGW(t *testing.T, strategy string, keys ...string) (*httptest.Server, *Gateway, *keyed) {
	t.Helper()
	k := &keyed{how: map[string]string{}, reset: pool.Now().Add(2 * time.Hour)}
	up := httptest.NewServer(k.handler(t))
	t.Cleanup(up.Close)
	f := false
	g, errs := New(&config.Config{Discover: &f, Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL,
		Keys: keys, Models: []string{"m"}, Strategy: strategy}}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, e := range errs {
		t.Fatal(e)
	}
	s := httptest.NewServer(g.Handler())
	t.Cleanup(s.Close)
	return s, g, k
}

// askAs sends a request for session (x-paddock-session), the conversation
// first said as first.
func askAs(t *testing.T, url, session, first string) (int, string) {
	t.Helper()
	req, _ := http.NewRequest("POST", url+"/v1/messages", strings.NewReader(
		`{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"`+first+`"}]}`))
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.Header.Set("x-paddock-session", session)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func labelOf(g *Gateway, i int) string { return g.Providers()[0].Accounts()[i].Label }

// Under every account order, a used-up account and a failing one are
// passed over and the request is served; the used-up one is not tried
// again until its window renews.
func TestEveryStrategyRotatesPastSpentAndFailing(t *testing.T) {
	for _, s := range pool.Strategies {
		t.Run(s, func(t *testing.T) {
			gw, _, k := keyedGW(t, s, "key-one", "key-two", "key-three")
			k.set("key-one", "spent")
			k.set("key-two", "down")
			for i := range 4 {
				code, body := askAs(t, gw.URL, "", fmt.Sprintf("conversation %d", i))
				if code != 200 || k.last() != "key-three" {
					t.Fatalf("request %d: %d by %q: %s", i, code, k.last(), body)
				}
			}
		})
	}
}

// Rotation takes turns among the accounts with room; usage puts the least
// used first; pace the one with most left per hour; order keeps the list.
func TestStrategiesOrderAccounts(t *testing.T) {
	now := pool.Now()
	cases := map[string][]string{
		pool.Ordered:   {"key-one", "key-one", "key-one"},
		pool.Rotate:    {"key-one", "key-two", "key-three"},
		pool.LeastUsed: {"key-three", "key-three", "key-three"},
		pool.Pace:      {"key-two", "key-two", "key-two"},
		pool.Smart:     {"key-three", "key-three", "key-three"},
	}
	for s, want := range cases {
		t.Run(s, func(t *testing.T) {
			f := false
			gw, g, k := keyedGW(t, s, "key-one", "key-two", "key-three")
			g.cfg.Sticky = &f
			as := g.Providers()[0].Accounts()
			// one: 50 % used, renews in 100 h; two: 60 %, in 1 h; three: 10 %, in 30 min
			as[0].State.SetWindow("w", pool.Window{UsedPercent: 50, ResetAt: now.Add(100 * time.Hour)})
			as[1].State.SetWindow("w", pool.Window{UsedPercent: 60, ResetAt: now.Add(time.Hour)})
			as[2].State.SetWindow("w", pool.Window{UsedPercent: 10, ResetAt: now.Add(30 * time.Minute)})
			if s == pool.Pace {
				// pace: two has 40 %/h left, three 180 %/h: make three nearly spent
				as[2].State.SetWindow("w", pool.Window{UsedPercent: 99, ResetAt: now.Add(30 * time.Minute)})
			}
			for i, w := range want {
				if code, body := askAs(t, gw.URL, "", fmt.Sprintf("c%d", i)); code != 200 || k.last() != w {
					t.Fatalf("request %d: %d by %q, want %q: %s", i, code, k.last(), w, body)
				}
			}
		})
	}
}

// The routing log names the session's account before when it changes,
// and why: used up, error; and sticky when it stays.
func TestSwitchReasons(t *testing.T) {
	gw, g, k := keyedGW(t, pool.Ordered, "key-one", "key-two", "key-three")
	routes := func() []RouteEntry { return g.Routes() }
	if code, _ := askAs(t, gw.URL, "s1", "hello"); code != 200 {
		t.Fatal(code)
	}
	if r := routes()[0]; r.Session != "s1" || r.Account != labelOf(g, 0) || r.Why != WhyOrder || r.SwitchedFrom != "" {
		t.Fatalf("first: %+v", r)
	}
	if code, _ := askAs(t, gw.URL, "s1", "hello"); code != 200 || routes()[0].Why != WhySticky {
		t.Fatalf("second: %+v", routes()[0])
	}
	k.set("key-one", "spent")
	askAs(t, gw.URL, "s1", "hello")
	if r := routes()[0]; r.Account != labelOf(g, 1) || r.SwitchedFrom != labelOf(g, 0) || r.Why != WhyUsedUp {
		t.Fatalf("used up: %+v", r)
	}
	k.set("key-two", "down")
	askAs(t, gw.URL, "s1", "hello")
	if r := routes()[0]; r.Account != labelOf(g, 2) || r.SwitchedFrom != labelOf(g, 1) || r.Why != WhyError {
		t.Fatalf("error: %+v", r)
	}
	// another session's first request starts on the order's first with room
	askAs(t, gw.URL, "s2", "other")
	if r := routes()[0]; r.Session != "s2" || r.SwitchedFrom != "" || r.Why != WhyOrder {
		t.Fatalf("s2: %+v", r)
	}
	if on := g.Snapshot().Providers[0].Accounts[2].Sessions; len(on) != 2 || on[0] != "s1" || on[1] != "s2" {
		t.Fatalf("sessions on three: %v", on)
	}
}

// Two Paddock sessions whose agent sends no session id and which began
// with the same words are two conversations: under rotate they take
// turns, and each stays where it began. Before, they hashed alike and the
// second was stuck to the first one's account.
func TestStickinessKeepsPaddockSessionsApart(t *testing.T) {
	gw, _, k := keyedGW(t, pool.Rotate, "key-one", "key-two")
	askAs(t, gw.URL, "s1", "same prompt")
	first := k.last()
	askAs(t, gw.URL, "s2", "same prompt")
	if second := k.last(); second == first {
		t.Fatalf("both sessions on %s", first)
	}
	askAs(t, gw.URL, "s1", "same prompt")
	if k.last() != first {
		t.Fatalf("s1 moved from %s to %s", first, k.last())
	}
}

// A conversation stuck to an account does not stay on it once the account
// is used up: stickiness never wins over exhaustion.
func TestStickinessYieldsToExhaustion(t *testing.T) {
	gw, g, k := keyedGW(t, pool.Rotate, "key-one", "key-two")
	askAs(t, gw.URL, "s", "same conversation")
	first := k.last()
	other := "key-two"
	if first == other {
		other = "key-one"
	}
	askAs(t, gw.URL, "s", "same conversation")
	if k.last() != first {
		t.Fatalf("not sticky: %q then %q", first, k.last())
	}
	// its window fills up (as a poll reads it), with no refusal yet
	i := 0
	if first == "key-two" {
		i = 1
	}
	g.Providers()[0].Accounts()[i].State.SetWindow("w", pool.Window{UsedPercent: 100, ResetAt: pool.Now().Add(time.Hour)})
	askAs(t, gw.URL, "s", "same conversation")
	if k.last() != other {
		t.Fatalf("stuck on the used-up account %q", k.last())
	}
}

// An account used up comes back at its window's reset, by the clock,
// without a restart.
func TestSpentAccountComesBackAtReset(t *testing.T) {
	start := time.Now()
	var mu sync.Mutex
	clock := start
	pool.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	defer func() { pool.Now = time.Now }()
	gw, _, k := keyedGW(t, pool.Ordered, "key-one", "key-two")
	k.set("key-one", "spent")
	if code, _ := askAs(t, gw.URL, "", "a"); code != 200 || k.last() != "key-two" {
		t.Fatalf("%d %q", code, k.last())
	}
	k.set("key-one", "ok")
	if askAs(t, gw.URL, "", "b"); k.last() != "key-two" {
		t.Fatalf("resting account tried before its reset: %q", k.last())
	}
	mu.Lock()
	clock = start.Add(2*time.Hour + time.Minute)
	mu.Unlock()
	if askAs(t, gw.URL, "", "c"); k.last() != "key-one" {
		t.Fatalf("not back after its reset: %q", k.last())
	}
}

// A session's usage of each account, and its share of the account's
// windows: two of the three requests the account served since its 5h
// window began were the session's.
func TestSessionUsage(t *testing.T) {
	gw, g, _ := keyedGW(t, pool.Ordered, "key-one")
	g.Providers()[0].Accounts()[0].State.SetWindow("five_hour",
		pool.Window{Kind: pool.Kind5h, Minutes: 300, UsedPercent: 30, ResetAt: pool.Now().Add(time.Hour)})
	askAs(t, gw.URL, "s1", "x")
	askAs(t, gw.URL, "s1", "x")
	askAs(t, gw.URL, "s2", "y")
	resp, err := http.Get(gw.URL + "/paddock/usage/sessions?session=s1")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var us []SessionUsage
	if err := json.NewDecoder(resp.Body).Decode(&us); err != nil || len(us) != 1 || len(us[0].Accounts) != 1 {
		t.Fatalf("%v %+v", err, us)
	}
	a := us[0].Accounts[0]
	if a.Requests != 2 || a.InputTokens != 20 || a.OutputTokens != 4 || a.Label != labelOf(g, 0) || len(a.Windows) != 1 {
		t.Fatalf("%+v", a)
	}
	if w := a.Windows[0]; w.Name != "five_hour" || w.Used != 30 || w.Share < 19.9 || w.Share > 20.1 {
		t.Fatalf("share %+v", w)
	}
	if got := g.Routes()[0]; got.Session != "s2" || got.InputTokens != 10 {
		t.Fatalf("route %+v", got)
	}
}

// Anthropic's context-1m beta reaches an API-key Anthropic provider, the
// [1m] model asked sent as the model's id.
func TestLongContextBetaForwarded(t *testing.T) {
	var beta, model atomic.Value
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		beta.Store(r.Header.Get("anthropic-beta"))
		var m struct{ Model string }
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &m)
		model.Store(m.Model)
		sse(w, `event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	}))
	defer up.Close()
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k"}, Models: []string{"claude-opus-4-6"}}}})
	req, _ := http.NewRequest("POST", gw.URL+"/v1/messages", strings.NewReader(`{"model":"a/claude-opus-4-6[1m]","max_tokens":5,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("anthropic-beta", "context-1m-2025-08-07")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || beta.Load() != "context-1m-2025-08-07" || model.Load() != "claude-opus-4-6" {
		t.Fatalf("%d beta %v model %v", resp.StatusCode, beta.Load(), model.Load())
	}
}

// claudeHomePlan is claudeHome on a plan, its catalog listing models.
func claudeHomePlan(t *testing.T, email, plan string, models ...string) string {
	t.Helper()
	dir := t.TempDir()
	st := `{"oauthAccount":{"emailAddress":"` + email + `","organizationType":"claude_` + plan + `","organizationUuid":"org1","accountUuid":"acct-` + email + `"}}`
	if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(st), 0o600); err != nil {
		t.Fatal(err)
	}
	if len(models) > 0 {
		var ms []string
		for _, m := range models {
			ms = append(ms, `{"id":"`+m+`"}`)
		}
		cat := filepath.Join(dir, "cache", "model-catalog")
		_ = os.MkdirAll(cat, 0o700)
		name := "org1-" + hashAcct("acct-"+email) + "-cc.json"
		if err := os.WriteFile(filepath.Join(cat, name), []byte(`{"catalog":{"config":{"models":[`+strings.Join(ms, ",")+`]}}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}
