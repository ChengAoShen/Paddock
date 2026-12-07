package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/config"
	"paddock/internal/providers/providertest"
)

func fakeGoogle(t *testing.T) *providertest.Google {
	g := providertest.NewGoogle(t)
	oldBase, oldTok, oldMan, oldKR := GoogleBaseOverride, GoogleTokenURL, AgyManifestURL, readAgyKeyring
	GoogleBaseOverride, GoogleTokenURL, AgyManifestURL = g.URL, g.URL+"/token", g.URL+"/manifest"
	readAgyKeyring = func() ([]byte, error) { return nil, errors.New("no keyring in tests") }
	agyVersion.Lock()
	agyVersion.v = ""
	agyVersion.Unlock()
	t.Cleanup(func() {
		GoogleBaseOverride, GoogleTokenURL, AgyManifestURL, readAgyKeyring = oldBase, oldTok, oldMan, oldKR
	})
	return g
}

func agyTokenFile(t *testing.T, email string) string {
	tok := fmt.Sprintf(`{"token":{"access_token":"old","refresh_token":"rt-%s","expiry":"2020-01-01T00:00:00Z","token_type":"Bearer"},"id_token_email":%q}`, email, email)
	p := filepath.Join(t.TempDir(), "antigravity-oauth-token")
	if err := os.WriteFile(p, []byte("go-keyring-base64:"+base64.StdEncoding.EncodeToString([]byte(tok))), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAntigravityProvider(t *testing.T) {
	g := fakeGoogle(t)
	p, err := NewAntigravityProvider(config.Provider{ID: "agy", Homes: []string{agyTokenFile(t, "me@gmail.com")}})
	if err != nil {
		t.Fatal(err)
	}
	a := p.Accounts()[0]
	if a.Label != "me@gmail.com" {
		t.Fatalf("label %q", a.Label)
	}
	models := strings.Join(p.Models(context.Background()), ",")
	if !strings.Contains(models, "gemini-3-flash") || !strings.Contains(models, "claude-sonnet-4-6") || strings.Contains(models, "chat_") || strings.Contains(models, "gemini-old") {
		t.Fatalf("models %s", models)
	}
	if fam := g.Last("fetchAvailableModels"); fam["project"] != "proj-1" {
		t.Fatalf("%v", fam)
	}
	body := `{"contents":[{"role":"user","parts":[{"text":"hi"}]},{"role":"model","parts":[{"functionCall":{"id":"call.1","name":"f","args":{}}}]},{"role":"user","parts":[{"functionResponse":{"id":"call.1","name":"f","response":{"output":"ok"}}}]}],
		"tools":[{"functionDeclarations":[{"name":"f","parametersJsonSchema":{"type":"object","properties":{"x":{"anyOf":[{"type":"string"},{"type":"null"}]}},"additionalProperties":false}}]}],"generationConfig":{"maxOutputTokens":50}}`
	req, err := p.Build(context.Background(), a, Request{Model: "gemini-3-flash", Format: Gemini, Body: []byte(body)})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(req.URL.String(), "/v1internal:streamGenerateContent?alt=sse") || !strings.HasPrefix(req.Header.Get("User-Agent"), "antigravity/hub/9.9.9") {
		t.Fatalf("%s %s", req.URL, req.Header.Get("User-Agent"))
	}
	var env map[string]any
	b, _ := io.ReadAll(req.Body)
	_ = json.Unmarshal(b, &env)
	inner := env["request"].(map[string]any)
	s := string(b)
	if env["project"] != "proj-1" || env["requestType"] != "agent" || env["userAgent"] != "antigravity" || inner["sessionId"] == nil ||
		!strings.Contains(s, `"result":"ok"`) || !strings.Contains(s, `"id":"call_1"`) || !strings.Contains(s, skipSignature) ||
		!strings.Contains(s, `"nullable":true`) || strings.Contains(s, "additionalProperties") || strings.Contains(s, "maxOutputTokens") {
		t.Fatalf("envelope %s", s)
	}
	if err := p.PollUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	snap := a.State.Snapshot()
	if w := snap.Windows["Gemini 5h"]; w.Kind != "5h" || int(w.UsedPercent+0.5) != 40 {
		t.Fatalf("windows %+v", snap.Windows)
	}
	if w := snap.Windows["Gemini week"]; w.Kind != "week" {
		t.Fatalf("windows %+v", snap.Windows)
	}
	if a.Plan() != "g1-pro-tier" {
		t.Fatalf("plan %q", a.Plan())
	}
}

func TestGeminiCLIProvider(t *testing.T) {
	g := fakeGoogle(t)
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "oauth_creds.json"), []byte(`{"access_token":"old","refresh_token":"rt","expiry_date":1}`), 0o600)
	os.WriteFile(filepath.Join(dir, "google_accounts.json"), []byte(`{"active":"cli@gmail.com"}`), 0o600)
	p, err := NewGeminiCLIProvider(config.Provider{ID: "gcli", Homes: []string{filepath.Join(dir, "oauth_creds.json")}})
	if err != nil {
		t.Fatal(err)
	}
	a := p.Accounts()[0]
	req, err := p.Build(context.Background(), a, Request{Model: "gemini-2.5-pro", Body: []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}],"tools":[{"functionDeclarations":[{"name":"f","parametersJsonSchema":{"type":"object"}}]}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(req.Body)
	if !strings.Contains(string(b), `"user_prompt_id"`) || !strings.Contains(string(b), "parametersJsonSchema") || !strings.HasPrefix(req.Header.Get("User-Agent"), "GeminiCLI/") {
		t.Fatalf("%s", b)
	}
	if lc := g.Last("loadCodeAssist"); lc["metadata"].(map[string]any)["pluginType"] != "GEMINI" {
		t.Fatalf("%v", lc)
	}
	if err := p.PollUsage(context.Background()); err != nil {
		t.Fatal(err)
	}
	w := a.State.Snapshot().Windows
	if w["gemini-2.5-pro"].UsedPercent != 50 || w["gemini-2.5-pro"].Kind != "day" || len(w) != 1 || a.Label != "cli@gmail.com" {
		t.Fatalf("%+v %s", w, a.Label)
	}
}

func TestGrokProvider(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer grok-key" {
			http.Error(w, "no", 401)
			return
		}
		if r.URL.Path == "/models" {
			fmt.Fprint(w, `{"data":[{"id":"grok-4.7"},{"id":"grok-4.6"}]}`)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, "event: response.completed\ndata: {}\n\n")
	}))
	t.Cleanup(srv.Close)
	old := GrokBase
	GrokBase = srv.URL
	t.Cleanup(func() { GrokBase = old })
	home := t.TempDir()
	os.WriteFile(filepath.Join(home, "auth.json"), []byte(`{"https://auth.x.ai":{"key":"grok-key","email":"x@x.com","expires_at":"2100-01-01T00:00:00Z"}}`), 0o600)
	p, err := NewGrokProvider(config.Provider{ID: "grok", Homes: []string{home}})
	if err != nil {
		t.Fatal(err)
	}
	if ms := p.Models(context.Background()); len(ms) != 2 || ms[0] != "grok-4.6" {
		t.Fatalf("%v", ms)
	}
	req, err := p.Build(context.Background(), p.Accounts()[0], Request{Model: "grok-4.7", Body: []byte(`{"input":"hi","tools":[{"type":"custom","name":"apply_patch"}],"tool_choice":"auto"}`)})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := p.Client().Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatal(err, resp.StatusCode)
	}
	resp.Body.Close()
	if got["model"] != "grok-4.7" || got["tools"] != nil || got["tool_choice"] != nil {
		t.Fatalf("%v", got)
	}
	if p.Accounts()[0].Label != "x@x.com" {
		t.Fatal(p.Accounts()[0].Label)
	}
}
