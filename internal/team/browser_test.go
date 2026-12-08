package team

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/browser"
)

// Sessions on this machine get the `browser` MCP server when the Hub
// offers it, npx is installed and its setting is on; sessions on nodes
// never do.
func TestBrowserServer(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "npx"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(bin, "npx.cmd"), []byte("@echo off\n"), 0o755)
	t.Setenv("PATH", bin)
	h := &Hub{opts: Options{Home: home, Browser: true, BrowserCommand: "paddock", BrowserArgs: []string{"mcp-browser"}},
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s, ok := h.browserServer(agentd.Meta{ID: "a"})
	if !ok || s.Name != "browser" || s.Command != "paddock" || s.Args[0] != "mcp-browser" ||
		len(s.Env) != 1 || s.Env[0].Name != browser.EnvHome || s.Env[0].Value != home {
		t.Fatalf("browser server %+v %v", s, ok)
	}
	if _, ok := h.browserServer(agentd.Meta{ID: "b", Node: "laptop"}); ok {
		t.Error("a node's session got this machine's browser")
	}
	off := false
	if err := browser.New(home).SaveSettings(browser.Settings{Agents: &off}); err != nil {
		t.Fatal(err)
	}
	if _, ok := h.browserServer(agentd.Meta{ID: "a"}); ok {
		t.Error("browser server while turned off")
	}
	h.opts.Browser = false
	if _, ok := h.browserServer(agentd.Meta{ID: "a"}); ok {
		t.Error("browser server from a Hub without one")
	}
}
