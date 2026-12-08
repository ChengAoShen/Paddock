package main

import (
	"bytes"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/config"
	"paddock/internal/gateway"
)

func TestRoutingExportImport(t *testing.T) {
	gateway.SettingsPath = func() string { return "" }
	f := false
	g, _ := gateway.New(&config.Config{Discover: &f, Failover: "quota",
		Providers: []config.Provider{{ID: "k", Kind: "openai-chat", BaseURL: "http://127.0.0.1:9", Keys: []string{"sk-secret"}, Models: []string{"m1"}}},
		Groups:    []config.Group{{ID: "coding", Models: []string{"k/m1"}}}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s := httptest.NewServer(g.Handler())
	defer s.Close()
	file := filepath.Join(t.TempDir(), "paddock-routing.json")
	var out bytes.Buffer
	routingCmd(s.URL, []string{"export", file}, &out)
	b, _ := os.ReadFile(file)
	if !strings.Contains(string(b), `"coding"`) || strings.Contains(string(b), "sk-secret") {
		t.Fatalf("export: %s", b)
	}
	out.Reset()
	routingCmd(s.URL, []string{"import", file}, &out)
	if !strings.Contains(out.String(), "nothing changed yet") {
		t.Errorf("preview: %s", out.String())
	}
	out.Reset()
	routingCmd(s.URL, []string{"import", file, "--apply"}, &out)
	if !strings.Contains(out.String(), "applied") {
		t.Errorf("apply: %s", out.String())
	}
}
