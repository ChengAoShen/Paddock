package team

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/browser"
	"paddock/internal/mcpbus"
)

// Sessions on this machine may use the browser when the Hub offers it,
// npx is installed and its setting is on; sessions on nodes never do. A
// program that asks for its tools again when told is given them that way,
// any other through the one tool that runs them.
func TestBrowserServer(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "npx"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(bin, "npx.cmd"), []byte("@echo off\n"), 0o755)
	t.Setenv("PATH", bin)
	h := &Hub{opts: Options{Home: home, Browser: true, BrowserCommand: "paddock", BrowserArgs: []string{"mcp-browser"}},
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s, ok := h.browserSpec(agentd.Meta{ID: "a", Agent: "codex"})
	if !ok || s.Mode != mcpbus.BrowserProxy || len(s.Command) != 2 || s.Command[0] != "paddock" || s.Command[1] != "mcp-browser" ||
		len(s.Env) != 2 || s.Env[0] != browser.EnvHome+"="+home || s.Env[1] != browser.EnvSession+"=a" {
		t.Fatalf("browser %+v %v", s, ok)
	}
	if s, _ := h.browserSpec(agentd.Meta{ID: "c", Agent: "claude"}); s.Mode != mcpbus.BrowserTools {
		t.Errorf("claude: %q", s.Mode)
	}
	if _, ok := h.browserSpec(agentd.Meta{ID: "b", Node: "laptop"}); ok {
		t.Error("a node's session got this machine's browser")
	}
	off := false
	if err := browser.New(home).SaveSettings(browser.Settings{Agents: &off}); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.browserSpec(agentd.Meta{ID: "a"}); ok {
		t.Error("browser while turned off")
	}
	h.opts.Browser = false
	if _, ok := h.browserSpec(agentd.Meta{ID: "a"}); ok {
		t.Error("browser from a Hub without one")
	}
}

// fakeBrowserMain serves one tool the way Playwright MCP does.
func fakeBrowserMain() {
	tools := []mcpbus.Tool{{Name: "browser_navigate", Description: "Navigate to a URL",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"}},"required":["url"]}`)}}
	_ = mcpbus.Serve(context.Background(), os.Stdin, os.Stdout, "browser", "t", tools, func(_ context.Context, tool string, args json.RawMessage) (mcpbus.Result, error) {
		var a struct{ URL string }
		_ = json.Unmarshal(args, &a)
		return mcpbus.Text(tool + " " + a.URL), nil
	})
}

// A conversation starts without the browser's tools; its agent's first
// use adds them, the conversation says so, and they stay on after its
// program starts again. The person can turn the browser on by hand; a
// conversation without one says why not.
func TestBrowserOnFirstUse(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "npx"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	e := newEnv(t)
	e.h.opts.Browser, e.h.opts.BrowserCommand, e.h.opts.BrowserArgs = true, os.Args[0], []string{"-test.run=^$"}
	ctx := context.Background()
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, meta.ID, 0)
	state := func(id string) string {
		m, _ := e.m.Session(id)
		return m.Browser
	}
	if s := state(meta.ID); s != agentd.BrowserReady {
		t.Fatalf("browser %q at the start", s)
	}
	run := func(turns int, steps ...acptest.Step) {
		t.Helper()
		if err := e.m.Prompt(ctx, meta.ID, agentd.PromptRequest{Text: acptest.Script(steps...)}); err != nil {
			t.Fatal(err)
		}
		e.idle(t, meta.ID, turns)
	}
	run(1, acptest.Step{Tools: "paddock"})
	if s := saidBy(e, meta.ID); !strings.Contains(s, ",browser\n") || strings.Contains(s, "browser_navigate") {
		t.Fatalf("tools at the start: %q", s)
	}
	run(2, acptest.Step{Tool: "browser", Args: json.RawMessage(`{"action":"navigate","args":{"url":"https://example.com"}}`)})
	if s := saidBy(e, meta.ID); !strings.Contains(s, "browser: browser_navigate https://example.com") {
		t.Fatalf("browser call: %q", s)
	}
	if s := state(meta.ID); s != agentd.BrowserOn {
		t.Fatalf("browser %q after use", s)
	}
	notes := 0
	for _, ev := range e.h.readLog(meta.ID) {
		if ev.Kind == agentd.EventNotice && strings.Contains(string(ev.Data), agentd.BrowserNote) {
			notes++
		}
	}
	if notes != 1 {
		t.Errorf("%d notes that the browser was added", notes)
	}
	if err := e.m.Stop(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.m.Resume(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	e.idle(t, meta.ID, 2)
	if s := state(meta.ID); s != agentd.BrowserOn {
		t.Fatalf("browser %q after a restart", s)
	}

	// By hand, through the API.
	other, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, other.ID, 0)
	e.post(t, "/v1/sessions/"+other.ID+"/browser", map[string]any{}, nil)
	if s := state(other.ID); s != agentd.BrowserOn {
		t.Fatalf("browser %q turned on by hand", s)
	}
	e.h.opts.Browser = false
	none, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.idle(t, none.ID, 0)
	res, err := http.Post(e.api.URL+"/v1/sessions/"+none.ID+"/browser", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), "no browser") {
		t.Errorf("by hand without a browser: %d %s", res.StatusCode, b)
	}
}
