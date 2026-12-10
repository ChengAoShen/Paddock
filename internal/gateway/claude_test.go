package gateway

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"paddock/internal/claudebridge/fakeclaude"
	"paddock/internal/config"
	"paddock/internal/config/hometest"
	"paddock/internal/pool"
	"paddock/internal/providers"
	"paddock/internal/providers/providertest"
	"paddock/internal/translate"
)

func TestMain(m *testing.M) {
	if fakeclaude.Active() {
		fakeclaude.Main()
	}
	os.Exit(hometest.Run(m))
}

// claudeHome makes a Claude Code config dir signed in as email.
func claudeHome(t *testing.T, email string) string {
	t.Helper()
	dir := t.TempDir()
	st := `{"oauthAccount":{"emailAddress":"` + email + `","organizationType":"claude_max","organizationUuid":"org1","accountUuid":"acct-` + email + `"}}`
	if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(st), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func claudeGW(t *testing.T, homes ...string) (*httptest.Server, *Gateway) {
	t.Helper()
	return claudeGWMode(t, "", homes...)
}

// claudeGWMode is claudeGW with the bridge's mode configured; the
// interactive mode's work folder goes in a home of the test's own.
func claudeGWMode(t *testing.T, mode string, homes ...string) (*httptest.Server, *Gateway) {
	t.Helper()
	t.Setenv("FAKE_CLAUDE", "1") // the runs the bridge starts act as claude
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	f := false
	cfg := &config.Config{Discover: &f, Providers: []config.Provider{{ID: "claude", Kind: "claude", Binary: os.Args[0], Homes: homes}}}
	if mode != "" {
		cfg.Claude = &config.Claude{Mode: mode}
	}
	g, errs := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, e := range errs {
		t.Fatal(e)
	}
	s := httptest.NewServer(g.Handler())
	t.Cleanup(s.Close)
	return s, g
}

func TestClaudeBridgeChatToolRoundTrip(t *testing.T) {
	gw, g := claudeGW(t, claudeHome(t, "a@example.com"))
	tools := `"tools":[{"type":"function","function":{"name":"echo","parameters":{"type":"object","properties":{"text":{"type":"string"}}}}}]`
	code, body := post(t, gw.URL+"/v1/chat/completions", `{"model":"claude/claude-haiku-5-5","stream":true,`+tools+`,
		"messages":[{"role":"user","content":"please use tool"}]}`)
	if code != 200 || !strings.Contains(body, `"name":"echo"`) || !strings.Contains(body, `"finish_reason":"tool_calls"`) {
		t.Fatalf("%d %s", code, body)
	}
	code, body = post(t, gw.URL+"/v1/chat/completions", `{"model":"claude/claude-haiku-5-5","stream":true,`+tools+`,
		"messages":[{"role":"user","content":"please use tool"},
		{"role":"assistant","tool_calls":[{"id":"toolu_fake1","type":"function","function":{"name":"echo","arguments":"{\"text\":\"ping\"}"}}]},
		{"role":"tool","tool_call_id":"toolu_fake1","content":"pong"}]}`)
	if code != 200 || !strings.Contains(body, "tool said: ") || !strings.Contains(body, "pong") {
		t.Fatalf("%d %s", code, body)
	}
	st := g.Snapshot()
	a := st.Providers[0].Accounts[0]
	if a.Label != "a@example.com" || a.Plan != "max" || a.Requests != 2 {
		t.Fatalf("%+v", a)
	}
	if w := a.Windows["five_hour"]; w.UsedPercent != 25 || w.Kind != "5h" {
		t.Fatalf("windows %+v", a.Windows)
	}
}

// The interactive mode is the default; print mode is a config fallback.
func TestClaudeBridgeModes(t *testing.T) {
	for _, mode := range []string{"", "print"} {
		gw, _ := claudeGWMode(t, mode, claudeHome(t, "a@example.com"))
		code, body := post(t, gw.URL+"/v1/chat/completions", `{"model":"claude/claude-haiku-5-5","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
		tui := strings.Contains(body, "mode=tui")
		if code != 200 || !strings.Contains(body, "turn=1") || tui != (mode == "" && runtime.GOOS != "windows") {
			t.Fatalf("mode %q: %d %s", mode, code, body)
		}
	}
	f := false
	if _, errs := New(&config.Config{Discover: &f, Claude: &config.Claude{Mode: "tui"}, Providers: []config.Provider{{ID: "claude", Kind: "claude", Binary: os.Args[0], Homes: []string{claudeHome(t, "a@example.com")}}}},
		slog.New(slog.NewTextHandler(io.Discard, nil))); len(errs) == 0 {
		t.Fatal("an unknown mode was taken")
	}
}

func TestClaudeBridgeResponses(t *testing.T) {
	gw, _ := claudeGW(t, claudeHome(t, "a@example.com"))
	code, body := post(t, gw.URL+"/v1/responses", `{"model":"claude-haiku-5-5","stream":true,"input":"hello"}`)
	if code != 200 || !strings.Contains(body, "response.completed") || !strings.Contains(body, "turn=1") {
		t.Fatalf("%d %s", code, body)
	}
}

// Claude Code's own requests through the gateway are pooled with the
// Claude logins: served by the bridge, its credential never sent on.
func TestClaudeCodeRequestIsPooled(t *testing.T) {
	gw, g := claudeGW(t, claudeHome(t, "a@example.com"))
	req, _ := http.NewRequest("POST", gw.URL+"/v1/messages?beta=true", strings.NewReader(
		`{"model":"claude-haiku-5-5","max_tokens":5,"stream":true,"system":[{"type":"text","text":"x-anthropic-billing-header: cc_version=2"},{"type":"text","text":"You are Claude Code, Anthropic's official CLI for Claude."}],"messages":[{"role":"user","content":"hi"}]}`))
	req.Header.Set("Authorization", "Bearer sk-ant-oat01-secret")
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	msg := collectAnthropic(t, string(b))
	if resp.StatusCode != 200 || len(msg.Content) == 0 || !strings.Contains(msg.Content[0].Text, "turn=1") {
		t.Fatalf("%d %s", resp.StatusCode, b)
	}
	if g.Snapshot().Providers[0].Accounts[0].Requests != 1 {
		t.Fatal("not counted")
	}
}

// An account whose window is spent rests, and the next account answers.
func TestClaudeFailoverToNextAccount(t *testing.T) {
	gw, g := claudeGW(t, claudeHome(t, "a@example.com"), claudeHome(t, "b@example.com"))
	code, body := post(t, gw.URL+"/v1/messages", `{"model":"claude/m","max_tokens":5,"messages":[{"role":"user","content":"FAIL_LIMIT"}]}`)
	if code != 429 {
		t.Fatalf("%d %s", code, body)
	}
	var e struct {
		Error struct{ Type string } `json:"error"`
	}
	_ = json.Unmarshal([]byte(body), &e)
	resting := 0
	for _, a := range g.Snapshot().Providers[0].Accounts {
		if !a.RestUntil.IsZero() {
			resting++
		}
	}
	if resting != 2 || e.Error.Type != "rate_limit_error" {
		t.Fatalf("resting %d, %s", resting, body)
	}
}

func TestAntigravityThroughGateway(t *testing.T) {
	g := providertest.NewGoogle(t)
	oldBase, oldTok, oldMan := providers.GoogleBaseOverride, providers.GoogleTokenURL, providers.AgyManifestURL
	providers.GoogleBaseOverride, providers.GoogleTokenURL, providers.AgyManifestURL = g.URL, g.URL+"/token", g.URL+"/manifest"
	t.Cleanup(func() {
		providers.GoogleBaseOverride, providers.GoogleTokenURL, providers.AgyManifestURL = oldBase, oldTok, oldMan
	})
	tok := filepath.Join(t.TempDir(), "tok")
	os.WriteFile(tok, []byte(`{"token":{"access_token":"x","refresh_token":"rt","expiry":"2020-01-01T00:00:00Z"},"id_token_email":"g@gmail.com"}`), 0o600)
	gw := newGW(t, &config.Config{Providers: []config.Provider{{ID: "agy", Kind: "antigravity", Homes: []string{tok}}}})

	// a Responses agent (Codex) gets Gemini's text, streamed
	code, body := post(t, gw.URL+"/v1/responses", `{"model":"agy/gemini-3-flash","stream":true,"instructions":"be brief","input":"hi"}`)
	if code != 200 || !strings.Contains(body, "Bonjour") || !strings.Contains(body, "response.completed") {
		t.Fatalf("%d %s", code, body)
	}
	sent := g.Last("streamGenerateContent")
	if sent["model"] != "gemini-3-flash" || sent["project"] != "proj-1" {
		t.Fatalf("%v", sent)
	}
	// a Chat agent's tool call and its result
	g.Tool = "weather"
	tools := `"tools":[{"type":"function","function":{"name":"weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}]`
	code, body = post(t, gw.URL+"/v1/chat/completions", `{"model":"agy/gemini-3-flash","stream":true,`+tools+`,"messages":[{"role":"user","content":"weather?"}]}`)
	if code != 200 || !strings.Contains(body, `"name":"weather"`) || !strings.Contains(body, `"finish_reason":"tool_calls"`) {
		t.Fatalf("%d %s", code, body)
	}
	g.Tool = ""
	code, body = post(t, gw.URL+"/v1/chat/completions", `{"model":"agy/gemini-3-flash",`+tools+`,"messages":[{"role":"user","content":"weather?"},
		{"role":"assistant","tool_calls":[{"id":"call_r1_1","type":"function","function":{"name":"weather","arguments":"{\"city\":\"Paris\"}"}}]},
		{"role":"tool","tool_call_id":"call_r1_1","content":"sunny"}]}`)
	if code != 200 || !strings.Contains(body, "Bonjour") {
		t.Fatalf("%d %s", code, body)
	}
	s, _ := json.Marshal(g.Last("streamGenerateContent"))
	if !strings.Contains(string(s), `"result":"sunny"`) || !strings.Contains(string(s), `"name":"weather"`) {
		t.Fatalf("%s", s)
	}
	// a Gemini agent (Gemini CLI, agy) through the Gemini inbound
	code, body = post(t, gw.URL+"/v1beta/models/agy/gemini-3-flash:streamGenerateContent?alt=sse", `{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`)
	if code != 200 || !strings.Contains(body, "Bonjour") {
		t.Fatalf("%d %s", code, body)
	}
}

func TestWarmUp(t *testing.T) {
	t.Setenv("PADDOCK_HOME", t.TempDir())
	_, g := claudeGW(t, claudeHome(t, "a@example.com"))
	g.cfg.Warmup = &config.Warmup{Times: []string{"07:00"}, Zone: "UTC"}
	at := time.Date(2026, 12, 7, 7, 20, 0, 0, time.UTC)
	if n := g.WarmUp(context.Background(), at.Add(-30*time.Minute)); n != 0 {
		t.Fatalf("warmed before the time: %d", n)
	}
	if n := g.WarmUp(context.Background(), at); n != 1 {
		t.Fatalf("warmed %d", n)
	}
	if n := g.WarmUp(context.Background(), at.Add(20*time.Minute)); n != 0 {
		t.Fatalf("warmed twice: %d", n)
	}
	if n := g.WarmUp(context.Background(), at.Add(2*time.Hour)); n != 0 {
		t.Fatalf("warmed past the slack: %d", n)
	}
	// a running 5-hour window is left alone
	a := g.Providers()[0].Accounts()[0]
	a.State.SetWindow("five_hour", pool.Window{Kind: pool.Kind5h, Minutes: 300, UsedPercent: 3, ResetAt: at.Add(24*time.Hour + 3*time.Hour)})
	if n := g.WarmUp(context.Background(), at.Add(24*time.Hour)); n != 0 {
		t.Fatalf("warmed a running window: %d", n)
	}
}

func TestClaudeBridgeBillsOmittedInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("interactive mode needs a Unix terminal")
	}
	t.Setenv("FAKE_NO_TAP", "1")
	for _, stream := range []string{"true", "false"} {
		t.Run(stream, func(t *testing.T) {
			gw, g := claudeGW(t, claudeHome(t, "a@example.com"))
			base := `{"model":"claude-haiku-5-5","max_tokens":64,"stream":` + stream + `,
				"tools":[{"name":"echo","input_schema":{"type":"object","properties":{"text":{"type":"string"}}}}],
				"messages":[{"role":"user","content":"use tool"}`
			code, body := post(t, gw.URL+"/v1/messages", base+`]}`)
			if code != 200 || !strings.Contains(body, "toolu_fake1") {
				t.Fatalf("tool request: %d %s", code, body)
			}
			code, body = post(t, gw.URL+"/v1/messages", base+`,
				{"role":"assistant","content":[{"type":"tool_use","id":"toolu_fake1","name":"echo","input":{"text":"ping"}}]},
				{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_fake1","content":"pong"}]}]}`)
			if code != 200 || !strings.Contains(body, "pong") {
				t.Fatalf("tool result: %d %s", code, body)
			}
			var msg translate.MsgResponse
			if stream == "true" {
				msg = collectAnthropic(t, body)
			} else if err := json.Unmarshal([]byte(body), &msg); err != nil {
				t.Fatal(err)
			}
			if msg.Usage.InputTokens != 10 || msg.Usage.OutputTokens != 12 {
				t.Fatalf("client usage = %+v", msg.Usage)
			}
			routes := g.Routes()
			if len(routes) != 2 {
				t.Fatalf("route count = %d", len(routes))
			}
			a := routes[0]
			if a.InputTokens != 20 || a.OutputTokens != 12 {
				t.Fatalf("gateway accounted for %d input and %d output tokens", a.InputTokens, a.OutputTokens)
			}
		})
	}
}
