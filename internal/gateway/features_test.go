package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
	"paddock/internal/pricing"
	"paddock/internal/translate"
)

// newGateway is newGW returning the gateway too, for its state.
func newGateway(t *testing.T, cfg *config.Config) (*Gateway, *httptest.Server) {
	t.Helper()
	f := false
	cfg.Discover = &f
	g, errs := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, e := range errs {
		t.Fatal(e)
	}
	s := httptest.NewServer(g.Handler())
	t.Cleanup(s.Close)
	return g, s
}

// keyEcho is a chat upstream that answers with the key it was sent.
func keyEcho(hits *sync.Map) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if hits != nil {
			n, _ := hits.LoadOrStore(key, new(atomic.Int32))
			n.(*atomic.Int32).Add(1)
		}
		sse(w,
			`data: {"id":"c1","choices":[{"index":0,"delta":{"role":"assistant","content":"`+key+`"}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`data: {"id":"c1","choices":[],"usage":{"prompt_tokens":1000,"completion_tokens":100}}`,
			`data: [DONE]`)
	}
}

// ask sends an Anthropic request and returns the reply's text.
func ask(t *testing.T, url, model string, headers map[string]string, msgs string) string {
	t.Helper()
	req, _ := http.NewRequest("POST", url+"/v1/messages", strings.NewReader(fmt.Sprintf(`{"model":%q,"max_tokens":50,"stream":true,"messages":%s}`, model, msgs)))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d: %s", resp.StatusCode, b)
	}
	msg := collectAnthropic(t, string(b))
	if len(msg.Content) == 0 {
		t.Fatalf("no content: %s", b)
	}
	return msg.Content[0].Text
}

const hi = `[{"role":"user","content":"hi"}]`

func TestGroupStrategies(t *testing.T) {
	up := httptest.NewServer(keyEcho(nil))
	defer up.Close()
	prov := func(id, key string) config.Provider {
		return config.Provider{ID: id, Kind: "openai-chat", BaseURL: up.URL, Keys: []string{key}, Models: []string{"m"}}
	}
	cfg := &config.Config{Providers: []config.Provider{prov("pa", "key-a"), prov("pb", "key-b")}, Sticky: new(bool)}
	for _, s := range []string{"smart", "order", "usage", "pace", "rotate"} {
		cfg.Groups = append(cfg.Groups, config.Group{ID: s, Strategy: s, Models: []string{"pb/m", "pa/m"}})
	}
	g, gw := newGateway(t, cfg)
	now := time.Now()
	// pb: 10 % used, renews in 100 h; pa: 50 % used, renews in 1 h.
	g.byID["pb"].Accounts()[0].State.SetWindow("w", pool.Window{UsedPercent: 10, ResetAt: now.Add(100 * time.Hour)})
	g.byID["pa"].Accounts()[0].State.SetWindow("w", pool.Window{UsedPercent: 50, ResetAt: now.Add(time.Hour)})
	want := map[string]string{
		"smart": "key-a", // renews soonest
		"order": "key-b", // listed first
		"usage": "key-b", // least used
		"pace":  "key-a", // 50 %/h left beats 0.9 %/h
	}
	for s, key := range want {
		if got := ask(t, gw.URL, "group/"+s, nil, hi); got != key {
			t.Errorf("%s: served by %s, want %s", s, got, key)
		}
	}
	var seq []string
	for range 4 {
		seq = append(seq, ask(t, gw.URL, "group/rotate", nil, hi))
	}
	if strings.Join(seq, ",") != "key-b,key-a,key-b,key-a" {
		t.Errorf("rotate: %v", seq)
	}
}

func TestUnknownStrategyRejected(t *testing.T) {
	f := false
	_, errs := New(&config.Config{Discover: &f, Groups: []config.Group{{ID: "x", Strategy: "random"}}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) == 0 {
		t.Fatal("unknown strategy accepted")
	}
}

func TestSessionStickiness(t *testing.T) {
	var fail atomic.Value // key to answer 429
	fail.Store("")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if key == fail.Load().(string) {
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"message":"slow down"}}`)
			return
		}
		keyEcho(nil)(w, r)
	}))
	defer up.Close()
	_, gw := newGateway(t, &config.Config{Providers: []config.Provider{{ID: "p", Kind: "openai-chat", BaseURL: up.URL,
		Keys: []string{"key-1", "key-2", "key-3"}, Models: []string{"m"}, Strategy: "rotate"}}})

	// By session header: rotate would move every turn; the session stays.
	sess := map[string]string{"x-claude-code-session-id": "s1"}
	first := ask(t, gw.URL, "p/m", sess, hi)
	for range 3 {
		if got := ask(t, gw.URL, "p/m", sess, hi); got != first {
			t.Fatalf("session moved from %s to %s", first, got)
		}
	}
	// Without a header, by how the conversation began.
	conv := func(turns int) string {
		msgs := []string{`{"role":"user","content":"start of a long task"}`}
		for i := 1; i < turns; i++ {
			msgs = append(msgs, `{"role":"assistant","content":"ok"}`, fmt.Sprintf(`{"role":"user","content":"step %d"}`, i))
		}
		return "[" + strings.Join(msgs, ",") + "]"
	}
	start := ask(t, gw.URL, "p/m", nil, conv(1))
	for n := 2; n < 5; n++ {
		if got := ask(t, gw.URL, "p/m", nil, conv(n)); got != start {
			t.Fatalf("turn %d moved from %s to %s", n, start, got)
		}
	}
	// The sticky account fails: the conversation moves and stays moved.
	fail.Store(first)
	moved := ask(t, gw.URL, "p/m", sess, hi)
	if moved == first {
		t.Fatal("served by the failing account")
	}
	fail.Store("")
	if got := ask(t, gw.URL, "p/m", sess, hi); got != moved {
		t.Fatalf("after failover went to %s, want %s", got, moved)
	}
}

func TestCostInSnapshot(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(anthropicUp(t, &seen))
	defer up.Close()
	g, gw := newGateway(t, &config.Config{Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k1"},
		Models: []string{"claude-sonnet-5-5", "house-model"}}},
		Prices: map[string]pricingPrice{"house-model": {Currency: "CNY", Input: 72000, Output: 0}}, CNYPerUSD: 7.2})
	ask(t, gw.URL, "a/claude-sonnet-5-5", nil, hi)
	ask(t, gw.URL, "a/house-model", nil, hi)
	st := g.Snapshot()
	sonnet := st.Models["claude-sonnet-5-5"]
	// 10 in at $2/M + 2 out at $10/M
	if sonnet.Requests != 1 || math.Abs(sonnet.CostUSD-40e-6) > 1e-12 {
		t.Fatalf("sonnet %+v", sonnet)
	}
	house := st.Models["house-model"] // 10 tokens at ¥72000/M = ¥0.72 = $0.1
	if math.Abs(house.CostUSD-0.1) > 1e-9 || math.Abs(house.CostCNY-0.72) > 1e-9 {
		t.Fatalf("house %+v", house)
	}
	acct := st.Providers[0].Accounts[0]
	if acct.Requests != 2 || math.Abs(acct.CostUSD-(0.1+40e-6)) > 1e-9 || len(acct.Models) != 2 {
		t.Fatalf("account %+v", acct)
	}
	if math.Abs(st.CostCNY-st.CostUSD*7.2) > 1e-9 {
		t.Fatalf("totals %v %v", st.CostUSD, st.CostCNY)
	}
}

const secret = "sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"

// maskEcho is an Anthropic upstream that fails the test if it sees the
// secret, and answers with the placeholder it got, split across deltas.
func maskEcho(t *testing.T) http.HandlerFunc {
	ph := regexp.MustCompile(`\{\{API_KEY_[a-z2-7]{8}\}\}`)
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), secret) {
			t.Errorf("the vendor saw the secret: %s", b)
		}
		p := ph.FindString(string(b))
		if p == "" {
			t.Errorf("no placeholder sent: %s", b)
			p = "{{API_KEY_missing0}}"
		}
		js, _ := json.Marshal("key is " + p[:7])
		js2, _ := json.Marshal(p[7:] + " ok")
		sse(w,
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+string(js)+`}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+string(js2)+`}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":2}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	}
}

func TestPrivacyMasking(t *testing.T) {
	t.Setenv("PADDOCK_HOME", t.TempDir())
	up := httptest.NewServer(maskEcho(t))
	defer up.Close()
	g, gw := newGateway(t, &config.Config{Mask: &config.Mask{Enabled: true},
		Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k1"}, Models: []string{"m"}}}})

	// Streaming, same format: restored across the split.
	msgs := fmt.Sprintf(`[{"role":"user","content":"my key is %s"}]`, secret)
	if got := ask(t, gw.URL, "a/m", nil, msgs); got != "key is "+secret+" ok" {
		t.Fatalf("stream reply %q", got)
	}
	// Whole response to a chat client.
	code, body := post(t, gw.URL+"/v1/chat/completions", fmt.Sprintf(`{"model":"a/m","messages":[{"role":"user","content":"use %s"}]}`, secret))
	if code != 200 || !strings.Contains(body, "key is "+secret+" ok") {
		t.Fatalf("chat %d: %s", code, body)
	}
	rec := g.Snapshot().Masking
	if rec == nil || rec.Requests != 2 || rec.Found["API_KEY"] != 2 || rec.Restored != 2 {
		t.Fatalf("record %+v", rec)
	}
	b, _ := json.Marshal(g.Snapshot())
	if strings.Contains(string(b), secret) {
		t.Fatal("the status shows the secret")
	}
}

func TestGeminiInbound(t *testing.T) {
	var seen atomic.Value
	chat := httptest.NewServer(chatUp(&seen))
	defer chat.Close()
	anth := httptest.NewServer(anthropicUp(t, &seen))
	defer anth.Close()
	_, gw := newGateway(t, &config.Config{Providers: []config.Provider{
		{ID: "glm", Kind: "openai-chat", BaseURL: chat.URL, Keys: []string{"k"}, Models: []string{"glm-5"}},
		{ID: "a", Kind: "anthropic", BaseURL: anth.URL, Keys: []string{"k"}, Models: []string{"m"}},
	}, Groups: []config.Group{{ID: "coding", Models: []string{"glm/glm-5"}}}})

	// Streaming over SSE, to a chat upstream, through a group with a slash.
	code, body := post(t, gw.URL+"/v1beta/models/group/coding:streamGenerateContent?alt=sse",
		`{"systemInstruction":{"parts":[{"text":"be brief"}]},"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	var text, finish string
	var usage *translate.GeminiUsage
	rd := translate.NewSSEReader(strings.NewReader(body))
	for {
		ev, err := rd.Next()
		if err != nil {
			break
		}
		var c translate.GeminiResponse
		if err := json.Unmarshal(ev.Data, &c); err != nil {
			t.Fatalf("chunk %s: %v", ev.Data, err)
		}
		for _, p := range c.Candidates[0].Content.Parts {
			if !p.Thought {
				text += p.Text
			}
		}
		if c.Candidates[0].FinishReason != "" {
			finish, usage = c.Candidates[0].FinishReason, c.UsageMetadata
		}
	}
	if text != "Bonjour" || finish != "STOP" || usage == nil || usage.PromptTokenCount != 20 {
		t.Fatalf("text %q finish %q usage %+v", text, finish, usage)
	}
	if up := seen.Load().(string); !strings.Contains(up, `"be brief"`) || !strings.Contains(up, `"glm-5"`) {
		t.Fatalf("upstream got %s", up)
	}

	// Whole response with a function call, from an Anthropic upstream.
	code, body = post(t, gw.URL+"/v1beta/models/a/m:generateContent",
		`{"contents":[{"role":"user","parts":[{"text":"weather?"}]}],"tools":[{"functionDeclarations":[{"name":"get_weather","parameters":{"type":"OBJECT","properties":{"city":{"type":"STRING"}}}}]}]}`)
	if code != 200 {
		t.Fatalf("status %d: %s", code, body)
	}
	var whole translate.GeminiResponse
	if err := json.Unmarshal([]byte(body), &whole); err != nil {
		t.Fatal(err)
	}
	fc := whole.Candidates[0].Content.Parts[0].FunctionCall
	if fc == nil || fc.Name != "get_weather" || string(fc.Args) != `{"city":"Paris"}` {
		t.Fatalf("function call: %s", body)
	}

	// A stream without alt=sse is a JSON array.
	code, body = post(t, gw.URL+"/v1beta/models/a/m:streamGenerateContent", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)
	var arr []translate.GeminiResponse
	if code != 200 || json.Unmarshal([]byte(body), &arr) != nil || len(arr) != 1 || arr[0].Candidates[0].Content.Parts[0].Text != "Hello world" {
		t.Fatalf("array %d: %s", code, body)
	}

	// Errors come in Google's shape.
	code, body = post(t, gw.URL+"/v1beta/models/nope:generateContent", `{"contents":[]}`)
	if code != 404 || !strings.Contains(body, `"NOT_FOUND"`) {
		t.Fatalf("error %d: %s", code, body)
	}
	code, body = post(t, gw.URL+"/v1beta/models/a/m:countTokens", `{"contents":[{"parts":[{"text":"hello there"}]}]}`)
	if code != 200 || !strings.Contains(body, "totalTokens") {
		t.Fatalf("count %d: %s", code, body)
	}
}

func TestProviderProxyRoutesRequests(t *testing.T) {
	var proxied atomic.Value
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied.Store(r.URL.String())
		keyEcho(nil)(w, r)
	}))
	defer proxy.Close()
	_, gw := newGateway(t, &config.Config{Providers: []config.Provider{{ID: "p", Kind: "openai-chat",
		BaseURL: "http://vendor.invalid/v1", Keys: []string{"key-1"}, Models: []string{"m"}, Proxy: proxy.URL}}})
	if got := ask(t, gw.URL, "p/m", nil, hi); got != "key-1" {
		t.Fatalf("reply %q", got)
	}
	if u, _ := proxied.Load().(string); u != "http://vendor.invalid/v1/chat/completions" {
		t.Fatalf("proxy saw %q", u)
	}
}

func TestQuotaPollInSnapshot(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"42.00"}]}`)
	}))
	defer up.Close()
	g, _ := newGateway(t, &config.Config{Providers: []config.Provider{{ID: "ds", Preset: "deepseek", Keys: []string{"sk-x-123456789"},
		Endpoints: map[string]string{"chat": up.URL + "/v1"}}}})
	g.PollUsage(context.Background())
	w := g.Snapshot().Providers[0].Accounts[0].Windows["balance"]
	if w.Kind != pool.KindBalance || w.Balance != 42 || w.Currency != "CNY" {
		t.Fatalf("balance %+v", w)
	}
}

// pricingPrice keeps the config literal short.
type pricingPrice = pricing.Price
