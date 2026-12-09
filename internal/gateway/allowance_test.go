package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
)

// ask sends a request in format path ("/v1/messages", "/v1/responses")
// for session, returning the answer.
func askPath(t *testing.T, url, path, session string) *http.Response {
	t.Helper()
	body := `{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	if path == "/v1/responses" {
		body = `{"model":"a/m","stream":true,"input":"hi"}`
	}
	req, _ := http.NewRequest("POST", url+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.Header.Set("x-paddock-session", session)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return resp
}

// Every account used up for hours: the agent is told in the words it ends
// the turn on (no retry), the session waits for allowance until the first
// account is back, and the log names where the request was meant to go
// and who rests, why and until when.
func TestOutOfAllowanceEndsTheTurn(t *testing.T) {
	gw, g, k := keyedGW(t, "", "key-one", "key-two")
	k.set("key-one", "spent")
	k.set("key-two", "spent")
	for i, path := range []string{"/v1/messages", "/v1/messages", "/v1/responses"} {
		resp := askPath(t, gw.URL, path, "s1")
		b, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 429 || resp.Header.Get("X-Should-Retry") != "false" {
			t.Fatalf("request %d: %d, X-Should-Retry %q: %s", i, resp.StatusCode, resp.Header.Get("X-Should-Retry"), b)
		}
		if ra := resp.Header.Get("Retry-After"); ra == "" {
			t.Fatalf("request %d: no Retry-After", i)
		}
		var e struct {
			Type  string `json:"type"`
			Error struct {
				Type     string `json:"type"`
				Code     string `json:"code"`
				Message  string `json:"message"`
				ResetsAt int64  `json:"resets_at"`
			} `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		if !strings.Contains(e.Error.Message, "Out of allowance") || !strings.Contains(e.Error.Message, "used up until") {
			t.Fatalf("request %d: %s", i, b)
		}
		if path == "/v1/responses" {
			// what Codex never retries, with when it resets
			if e.Error.Type != "usage_limit_reached" || e.Error.Code != "insufficient_quota" || e.Error.ResetsAt != k.reset.Unix() ||
				resp.Header.Get("X-Codex-Promo-Message") == "" {
				t.Fatalf("responses: %s %v", b, resp.Header)
			}
		} else if e.Error.Type != "rate_limit_error" {
			t.Fatalf("messages: %s", b)
		}
	}
	h, ok := g.HoldOf("s1")
	if !ok || !h.Until.Equal(k.reset.Truncate(time.Second)) || len(h.Resting) != 2 || h.Resting[0].Why != RestUsedUp {
		t.Fatalf("hold %+v %v (reset %v)", h, ok, k.reset)
	}
	for _, e := range g.Routes() {
		if e.Provider != "a" || e.Upstream != "m" || len(e.Resting) != 2 {
			t.Fatalf("entry names nowhere: %+v", e)
		}
	}
	for _, e := range g.Routes() { // tried or not, every entry names an account
		if e.Account == "" || e.AccountID == "" {
			t.Fatalf("the entry names no account: %+v", e)
		}
	}
	// the hold is listed in the status, and over once a request is served
	k.set("key-two", "ok")
	g.Providers()[0].Accounts()[1].State = pool.State{}
	if st := g.Snapshot(); len(st.Holds) != 1 {
		t.Fatalf("status holds %+v", st.Holds)
	}
	_, _ = io.ReadAll(resp0(t, gw.URL))
	if _, ok := g.HoldOf("s1"); ok {
		t.Fatal("hold kept after the session was served")
	}
}

// resp0 is a served request of session s1, read to its end (the entry
// and the hold are done with once the answer is).
func resp0(t *testing.T, url string) io.Reader {
	resp := askPath(t, url, "/v1/messages", "s1")
	if resp.StatusCode != 200 {
		t.Fatalf("served: %d", resp.StatusCode)
	}
	return resp.Body
}

// One account used up, another with room: the request moves on and is
// served; nothing waits.
func TestOutOfAllowanceMovesToAnotherAccount(t *testing.T) {
	gw, g, k := keyedGW(t, "order", "key-one", "key-two")
	k.set("key-one", "spent")
	resp := askPath(t, gw.URL, "/v1/messages", "s2")
	if resp.StatusCode != 200 || k.last() != "key-two" {
		t.Fatalf("%d by %s", resp.StatusCode, k.last())
	}
	if _, ok := g.HoldOf("s2"); ok {
		t.Fatal("a session that was served waits")
	}
}

// A rate limit of a minute is a moment's wait: said as before, for the
// agent to retry by itself.
func TestShortRateLimitIsRetried(t *testing.T) {
	gw, g, k := keyedGW(t, "", "key-one")
	k.mu.Lock()
	k.reset = pool.Now().Add(time.Minute)
	k.mu.Unlock()
	k.set("key-one", "spent")
	resp := askPath(t, gw.URL, "/v1/messages", "s3")
	if resp.StatusCode != 429 || resp.Header.Get("X-Should-Retry") != "" {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	if _, ok := g.HoldOf("s3"); ok {
		t.Fatal("a minute's wait held the session")
	}
}

// slowGW is a gateway on one provider "a" whose upstream answers each
// request with what answer says.
func slowGW(t *testing.T, answer http.HandlerFunc) (*httptest.Server, *Gateway) {
	t.Helper()
	up := httptest.NewServer(answer)
	t.Cleanup(up.Close)
	f := false
	g, errs := New(&config.Config{Discover: &f, Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL,
		Keys: []string{"key-one", "key-two"}, Models: []string{"m"}}}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, e := range errs {
		t.Fatal(e)
	}
	s := httptest.NewServer(g.Handler())
	t.Cleanup(s.Close)
	return s, g
}

// A request the agent cancels is logged as cancelled: no account rests,
// none is tried next, and the flow counts it apart from the errors.
func TestCancelIsNobodysFailure(t *testing.T) {
	started := make(chan struct{}, 4)
	gw, g := slowGW(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.ReadAll(r.Body) // a server sees the client go only once the body is read
		started <- struct{}{}
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, "POST", gw.URL+"/v1/messages",
		strings.NewReader(`{"model":"a/m","max_tokens":10,"stream":true,"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("x-paddock-session", "s4")
	go func() { <-started; cancel() }()
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
	}
	deadline := time.Now().Add(5 * time.Second)
	for len(g.Routes()) == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	rs := g.Routes()
	if len(rs) != 1 || !rs[0].Canceled || rs[0].Status != StatusCanceled || rs[0].AccountID == "" {
		t.Fatalf("routes %+v", rs)
	}
	if len(started) != 0 {
		t.Fatal("a cancelled request was tried on the next account")
	}
	for _, a := range g.Providers()[0].Accounts() {
		if _, f := a.State.Rest(); f != pool.FailNone {
			t.Fatalf("%s rests after a cancel (%v)", a.Label, f)
		}
	}
	for _, e := range g.FlowNow().Windows["5m"] {
		if e.Errors != 0 || e.Refused {
			t.Fatalf("flow counts a cancel as failed: %+v", e)
		}
	}
}

// The Claude bridge answers "busy" only when stuck (its line didn't move
// for a long time): the agent is told to try again by itself (503,
// overloaded, X-Should-Retry), and no account rests for it.
func TestBusyIsRetriedByTheAgentWithoutResting(t *testing.T) {
	gw, g := slowGW(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(503)
		fmt.Fprint(w, `{"type":"error","error":{"type":"api_error","message":"25 Claude Code processes are running, as many as may run at once; none ended or could be let go within 10m0s"}}`)
	})
	resp := askPath(t, gw.URL, "/v1/messages", "s5")
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 503 || resp.Header.Get("X-Should-Retry") != "true" || resp.Header.Get("Retry-After") == "" ||
		!strings.Contains(string(b), "overloaded_error") {
		t.Fatalf("%d %v %s", resp.StatusCode, resp.Header, b)
	}
	for _, a := range g.Providers()[0].Accounts() {
		if _, f := a.State.Rest(); f != pool.FailNone {
			t.Fatalf("%s rests for a busy machine (%v)", a.Label, f)
		}
	}
}

// agentd tells the gateway a session's conversation is over; with no
// Claude provider nothing is kept for it.
func TestDropSession(t *testing.T) {
	gw, _ := slowGW(t, func(w http.ResponseWriter, r *http.Request) {})
	resp, err := http.Post(gw.URL+"/paddock/sessions/s-over/drop", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || strings.TrimSpace(string(b)) != `{"ended":0}` {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
}

// While the Claude bridge holds a request in line (Caller.Queued), the
// request is listed as queued, and the wait is noted on its route entry.
func TestQueuedWhileTheBridgeWaits(t *testing.T) {
	_, g := slowGW(t, func(w http.ResponseWriter, r *http.Request) {})
	in := &inbound{session: "agent-1", paddock: "s-queued"}
	c := g.caller(in, Target{Provider: g.Providers()[0], Model: "m"})
	if c.Session != "s-queued" {
		t.Fatalf("session %q", c.Session)
	}
	done := c.Queued()
	q := g.Snapshot().Queued
	if len(q) != 1 || q[0].Session != "s-queued" || q[0].Model != "m" {
		t.Fatalf("queued %+v", q)
	}
	time.Sleep(20 * time.Millisecond)
	done()
	if q := g.Snapshot().Queued; len(q) != 0 {
		t.Fatalf("still queued: %+v", q)
	}
	if in.waited < 20*time.Millisecond {
		t.Fatalf("waited %s", in.waited)
	}
}

// An account whose week is used up shows as resting until it renews,
// though no request has been refused yet.
func TestSpentWeekLooksResting(t *testing.T) {
	_, g, _ := keyedGW(t, "", "key-one")
	reset := pool.Now().Add(72 * time.Hour)
	g.Providers()[0].Accounts()[0].State.SetWindow("seven_day", pool.Window{Kind: pool.KindWeek, UsedPercent: 100, ResetAt: reset})
	a := g.Snapshot().Providers[0].Accounts[0]
	if !a.RestUntil.Equal(reset) || a.RestWhy != "quota" {
		t.Fatalf("status %v %q", a.RestUntil, a.RestWhy)
	}
	if rs, until := g.restingFor([]Target{{Provider: g.Providers()[0], Model: "m"}}); len(rs) != 1 || rs[0].Why != RestUsedUp || !until.Equal(reset) {
		t.Fatalf("resting %+v %v", rs, until)
	}
}

// An account resting for one cause is listed once, however many of the
// request's models it serves (group/best lists every model of each
// provider): before, the 429's words named it once per model.
func TestRestingListsAnAccountOnce(t *testing.T) {
	_, g, _ := keyedGW(t, "", "key-one", "key-two")
	p := g.Providers()[0]
	p.Accounts()[0].State.Fail(pool.FailQuota, pool.Now().Add(2*time.Hour))
	p.Accounts()[1].State.Fail(pool.FailRate, time.Time{})
	rs, _ := g.restingFor([]Target{{Provider: p, Model: "m"}, {Provider: p, Model: "n"}, {Provider: p, Model: "o"}})
	if len(rs) != 2 {
		t.Fatalf("%d entries: %s", len(rs), restingText(rs))
	}
}
