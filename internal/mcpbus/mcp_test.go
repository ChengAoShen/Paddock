package mcpbus

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("MCPBUS_TEST_BROWSER") == "1" {
		fakeBrowserMain() // browser_test.go
		return
	}
	if os.Getenv("MCPBUS_TEST_SERVER") == "1" {
		if err := Main(); err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

// The team's tools: no ask or publish; web_search and web_fetch only for a
// program without its own (the server reads EnvWeb).
func TestToolSets(t *testing.T) {
	names := func(ts []Tool) map[string]bool {
		m := map[string]bool{}
		for _, x := range ts {
			m[x.Name] = true
		}
		return m
	}
	all, own := names(ToolsOf(SetTeam, false)), names(ToolsOf(SetTeam, true))
	for _, keep := range []string{"list_teammates", "send_message", "read_inbox", "wait_for_message", "delegate", "consult", "report",
		"share", "present", "request_mode", "generate_image", "vision"} {
		if !all[keep] || !own[keep] {
			t.Errorf("%s missing", keep)
		}
	}
	for _, gone := range []string{"ask", "publish"} {
		if all[gone] {
			t.Errorf("%s still offered", gone)
		}
	}
	if !all["web_search"] || !all["web_fetch"] || own["web_search"] || own["web_fetch"] {
		t.Errorf("web tools: all %v own %v", all, own)
	}
	if !OwnWeb("claude") || !OwnWeb("codex") || OwnWeb("gemini") || OwnWeb("") {
		t.Error("OwnWeb")
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	env := []string{"MCPBUS_TEST_SERVER=1", EnvURL + "=" + srv.URL, EnvSession + "=s1", EnvToken + "=tok", EnvWeb + "=own"}
	c, err := Dial(context.Background(), os.Args[0], []string{"-test.run=^$"}, env)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if got := names(c.Tools); len(got) != len(own) || got["web_search"] {
		t.Errorf("served %v", got)
	}
}

func TestProxy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("X-Paddock-Session") != "s1" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"bad token"}`))
			return
		}
		var req struct {
			Tool      string          `json:"tool"`
			Arguments json.RawMessage `json:"arguments"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		if req.Tool == "wait_for_message" {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Second):
			}
		}
		json.NewEncoder(w).Encode(Text(req.Tool + " " + string(req.Arguments)))
	}))
	defer srv.Close()
	ctx := context.Background()
	env := []string{"MCPBUS_TEST_SERVER=1", EnvURL + "=" + srv.URL, EnvSession + "=s1", EnvToken + "=tok"}
	c, err := Dial(ctx, os.Args[0], []string{"-test.run=^$"}, env)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if len(c.Tools) != len(ToolsOf(SetTeam, false)) {
		t.Errorf("tools %d", len(c.Tools))
	}
	for _, tl := range c.Tools {
		var s map[string]any
		if json.Unmarshal(tl.InputSchema, &s) != nil || s["type"] != "object" {
			t.Errorf("schema of %s", tl.Name)
		}
	}
	r, err := c.Call(ctx, "send_message", map[string]string{"to": "bob", "text": "hi"})
	if err != nil || !strings.Contains(r.Joined(), `send_message {"text":"hi","to":"bob"}`) {
		t.Fatalf("%+v %v", r, err)
	}
	// A blocked call can be cancelled while others go through.
	cctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	if _, err := c.Call(cctx, "wait_for_message", map[string]any{}); err == nil {
		t.Error("wait not cancelled")
	}
	if time.Since(start) > 3*time.Second {
		t.Error("cancel slow")
	}
	if r, _ := c.Call(ctx, "list_teammates", nil); !strings.HasPrefix(r.Joined(), "list_teammates") {
		t.Errorf("after cancel %+v", r)
	}
}
