package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"paddock/internal/config"
)

const ghSecret = "ghp_0123456789abcdefghijABCDEFGHIJ012345"

var ghPlaceholder = regexp.MustCompile(`\{\{GITHUB_TOKEN_[a-z2-7]{8}\}\}`)

// allowSecret lets toolEcho see the secret (masking switched off).
var allowSecret atomic.Bool

// toolEcho is an Anthropic upstream that answers every request with a
// tool call whose arguments hold the placeholder it was sent, split in
// three deltas, and fails the test if it ever sees the secret.
func toolEcho(t *testing.T, seen *atomic.Value) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen.Store(string(b))
		if strings.Contains(string(b), ghSecret) && !allowSecret.Load() {
			t.Errorf("the vendor saw the secret: %s", b)
		}
		p := ghPlaceholder.FindString(string(b))
		if p == "" {
			p = "none"
		}
		args := `{"command":"git push https://x:` + p + `@github.com/o/r"}`
		parts := []string{args[:30], args[30:45], args[45:]}
		events := []string{
			`event: message_start` + "\n" + `data: {"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":10,"output_tokens":0}}}`,
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"bash","input":{}}}`,
		}
		for _, part := range parts {
			js, _ := json.Marshal(part)
			events = append(events, `event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":`+string(js)+`}}`)
		}
		events = append(events,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
		sse(w, events...)
	}
}

func privacyGW(t *testing.T, mask *config.Mask) (*Gateway, *httptest.Server, *atomic.Value) {
	t.Helper()
	t.Setenv("PADDOCK_HOME", t.TempDir())
	var seen atomic.Value
	up := httptest.NewServer(toolEcho(t, &seen))
	t.Cleanup(up.Close)
	g, gw := newGateway(t, &config.Config{Mask: mask,
		Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k1"}, Models: []string{"m"}}}})
	return g, gw, &seen
}

func send(t *testing.T, url, path, session, body string) string {
	t.Helper()
	req, _ := http.NewRequest("POST", url+path, strings.NewReader(body))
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
	if resp.StatusCode != 200 {
		t.Fatalf("%s: %d %s", path, resp.StatusCode, b)
	}
	return string(b)
}

// Masking on: the secret in a prompt and in a tool result goes as a
// placeholder, and the tool call the model makes with it comes back with
// the real value, in every protocol an agent speaks, streamed or not.
func TestMaskingRoundTripEveryProtocol(t *testing.T) {
	g, gw, _ := privacyGW(t, &config.Mask{Enabled: true})
	cases := []struct{ name, path, body string }{
		{"anthropic stream", "/v1/messages", `{"model":"a/m","max_tokens":50,"stream":true,"tools":[{"name":"bash","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":"push with ` + ghSecret + `"}]}`},
		{"anthropic whole", "/v1/messages", `{"model":"a/m","max_tokens":50,"tools":[{"name":"bash","input_schema":{"type":"object"}}],"messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"t0","content":"GH_TOKEN=` + ghSecret + `"}]}]}`},
		{"chat stream", "/v1/chat/completions", `{"model":"a/m","stream":true,"tools":[{"type":"function","function":{"name":"bash","parameters":{"type":"object"}}}],"messages":[{"role":"user","content":"push with ` + ghSecret + `"}]}`},
		{"chat whole", "/v1/chat/completions", `{"model":"a/m","tools":[{"type":"function","function":{"name":"bash","parameters":{"type":"object"}}}],"messages":[{"role":"user","content":"push with ` + ghSecret + `"}]}`},
		{"responses stream", "/v1/responses", `{"model":"a/m","stream":true,"tools":[{"type":"function","name":"bash","parameters":{"type":"object"}}],"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"push with ` + ghSecret + `"}]}]}`},
		{"responses whole", "/v1/responses", `{"model":"a/m","tools":[{"type":"function","name":"bash","parameters":{"type":"object"}}],"input":"push with ` + ghSecret + `"}`},
	}
	for _, c := range cases {
		out := send(t, gw.URL, c.path, "s1", c.body)
		// the arguments are JSON text inside JSON: compare unescaped
		plain := strings.ReplaceAll(out, `\"`, `"`)
		if !strings.Contains(plain, ghSecret) || !strings.Contains(plain, "https://x") || ghPlaceholder.MatchString(out) {
			t.Errorf("%s: the tool call did not get the real value back: %s", c.name, out)
		}
	}
	// the conversation counts one secret, however many times it went
	code, body := get(t, gw.URL+"/paddock/usage/sessions?session=s1")
	if code != 200 || !strings.Contains(body, `"masked":1`) {
		t.Fatalf("usage %d %s", code, body)
	}
	if st := g.Snapshot(); !st.Mask || st.Masking == nil || st.Masking.Found["GITHUB_TOKEN"] == 0 {
		t.Fatalf("status %+v", st.Masking)
	}
}

// Off (the switch), the vendor gets the request as the agent wrote it, at
// once and kept in gateway.json; on again, masked again.
func TestMaskingSwitch(t *testing.T) {
	g, gw, seen := privacyGW(t, &config.Mask{Enabled: true})
	settings := filepath.Join(t.TempDir(), "gateway.json")
	old := SettingsPath
	SettingsPath = func() string { return settings }
	t.Cleanup(func() { SettingsPath = old })
	put := func(on bool) {
		req, _ := http.NewRequest("PUT", gw.URL+"/paddock/settings", strings.NewReader(fmt.Sprintf(`{"mask":%v}`, on)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("put mask %v: %v %v", on, err, resp)
		}
		resp.Body.Close()
	}
	body := `{"model":"a/m","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"` + ghSecret + `"}]}`

	put(false)
	allowSecret.Store(true)
	send(t, gw.URL, "/v1/messages", "", body)
	if s := seen.Load().(string); !strings.Contains(s, ghSecret) {
		t.Fatalf("switched off, yet masked: %s", s)
	}
	if g.Snapshot().Mask {
		t.Fatal("status says on after the switch went off")
	}
	if cfg, err := config.Load(settings); err != nil || cfg.MaskOn() {
		b, _ := os.ReadFile(settings)
		t.Fatalf("gateway.json does not keep it off (%v): %s", err, b)
	}

	allowSecret.Store(false)
	put(true)
	send(t, gw.URL, "/v1/messages", "", body)
	if s := seen.Load().(string); strings.Contains(s, ghSecret) || !ghPlaceholder.MatchString(s) {
		t.Fatalf("on again, the vendor got %s", s)
	}
}

// Off by default, as in Magpie: with no "mask" in the settings the request
// goes as the agent wrote it, and the status says off.
func TestMaskingOffByDefault(t *testing.T) {
	allowSecret.Store(true)
	defer allowSecret.Store(false)
	g, gw, seen := privacyGW(t, nil)
	send(t, gw.URL, "/v1/messages", "", `{"model":"a/m","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"`+ghSecret+`"}]}`)
	if s := seen.Load().(string); !strings.Contains(s, ghSecret) || g.Snapshot().Mask {
		t.Fatalf("masked with no setting: %s", s)
	}
}

// Nothing to mask: the answer is relayed as the vendor sent it, byte for
// byte (no translation, nothing re-encoded).
func TestMaskingCleanRequestRelayed(t *testing.T) {
	t.Setenv("PADDOCK_HOME", t.TempDir())
	odd := `event: ping` + "\n" + `data: {"type":"ping","vendor_extra":{"kept":true}}`
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sse(w,
			`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"x","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
			odd,
			`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"ok"}}`,
			`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
			`event: message_stop`+"\n"+`data: {"type":"message_stop"}`)
	}))
	defer up.Close()
	_, gw := newGateway(t, &config.Config{Mask: &config.Mask{Enabled: true}, Providers: []config.Provider{{ID: "a", Kind: "anthropic", BaseURL: up.URL, Keys: []string{"k1"}, Models: []string{"m"}}}})
	out := send(t, gw.URL, "/v1/messages", "", `{"model":"a/m","max_tokens":5,"stream":true,"messages":[{"role":"user","content":"hello"}]}`)
	if !strings.Contains(out, `"vendor_extra":{"kept":true}`) {
		t.Fatalf("a clean request was re-encoded: %s", out)
	}
}

// The agent's own Claude sign-in, passed through to Anthropic: masked on
// the way out and restored on the way back too.
func TestMaskingPassthrough(t *testing.T) {
	var seen atomic.Value
	up := httptest.NewServer(toolEcho(t, &seen))
	defer up.Close()
	t.Setenv("PADDOCK_HOME", t.TempDir())
	g, gw := newGateway(t, &config.Config{Mask: &config.Mask{Enabled: true}})
	g.AnthropicBase = up.URL
	req, _ := http.NewRequest("POST", gw.URL+"/v1/messages", strings.NewReader(`{"model":"claude-own","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"push with `+ghSecret+`"}]}`))
	req.Header.Set("x-api-key", "sk-ant-own-credential-of-the-agent-000000")
	req.Header.Set("x-paddock-session", "own1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	plain := strings.ReplaceAll(string(b), `\"`, `"`)
	if resp.StatusCode != 200 || !strings.Contains(plain, ghSecret+"@github.com") {
		t.Fatalf("passthrough %d: %s", resp.StatusCode, b)
	}
	if s := seen.Load().(string); !ghPlaceholder.MatchString(s) {
		t.Fatalf("Anthropic got %s", s)
	}
	if _, body := get(t, gw.URL+"/paddock/usage/sessions?session=own1"); !strings.Contains(body, `"masked":1`) {
		t.Fatalf("usage %s", body)
	}
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}
