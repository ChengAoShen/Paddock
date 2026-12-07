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
	if os.Getenv("MCPBUS_TEST_SERVER") == "1" {
		if err := Main(); err != nil {
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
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
	if len(c.Tools) != len(Tools()) {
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
