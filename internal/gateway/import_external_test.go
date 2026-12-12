package gateway

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"paddock/internal/config"
)

func TestExternalImport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	files := map[string]string{
		".cc-switch/config.json":        `{"providers":{"relay":{"name":"Relay","baseUrl":"https://relay.example/v1","apiKey":"relay-secret-1234","format":"responses","models":["gpt-test"]},"loop":{"baseUrl":"http://127.0.0.2:9000","apiKey":"fake-loop-secret"}}}`,
		".cc-switch/providers.json":     `{"providers":[{"name":"Backup","endpoint":"https://backup.example","token":"backup-secret-7777"},{"name":"Self","endpoint":"http://gateway.example:3535/v1","token":"self-secret-8888"}]}`,
		".config/cc-switch/config.json": "{",
		".claude/settings.json":         `{"env":{"ANTHROPIC_BASE_URL":"https://claude.example","ANTHROPIC_AUTH_TOKEN":"claude-secret-5678"},"model":"claude-test"}`,
		".codex/config.toml":            "model = 'gpt-test'\n[model_providers.\"Example.AI\"]\nname = 'Codex test'\nbase_url = 'https://codex.example/api'\nenv_key = 'EXTERNAL_IMPORT_TEST_KEY'\nwire_api = 'responses'\n[model_providers.local]\nbase_url = 'http://localhost.:3535'\n[model_providers.v6]\nbase_url = 'http://[::1]:3535'\n",
		".codex/auth.json":              `{"OPENAI_API_KEY":"codex-secret-9101"}`,
	}
	for name, body := range files {
		path := filepath.Join(home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	oldPath := SettingsPath
	path := filepath.Join(home, "gateway.json")
	SettingsPath = func() string { return path }
	t.Cleanup(func() { SettingsPath = oldPath })
	if err := os.WriteFile(path, []byte(`{"listen":"gateway.example:3535","providers":[{"id":"claude","base_url":"https://claude.example/v1","kind":"anthropic","keys":["other-secret"]},{"id":"codex","kind":"openai-responses","keys":["codex-secret-9101"],"unknown":true}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	g, errs := New(&config.Config{Listen: "gateway.example:3535"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	handler := g.Handler()
	request := func(method, route, body string) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, "/paddock/import/external/"+route, strings.NewReader(body)))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, route, rec.Code, rec.Body)
		}
		return rec.Body.Bytes()
	}
	scan := func() map[string]ExternalCandidate {
		t.Helper()
		body := request("GET", "scan", "")
		for _, secret := range []string{"relay-secret-1234", "backup-secret-7777", "claude-secret-5678", "codex-secret-9101", "fake-loop-secret", "self-secret-8888"} {
			if strings.Contains(string(body), secret) {
				t.Fatal("raw key in scan response")
			}
		}
		var result ExternalScanResult
		if err := json.Unmarshal(body, &result); err != nil {
			t.Fatal(err)
		}
		if len(result.Notes) < 4 {
			t.Fatalf("missing source notes: %v", result.Notes)
		}
		out := map[string]ExternalCandidate{}
		for _, c := range result.Candidates {
			out[c.Name] = c
		}
		return out
	}
	found := scan()
	if len(found) != 4 || found["Relay"].KeyHint != "…1234" || found["Relay"].Status != "new" ||
		found["Backup"].Status != "new" || found["Claude Code"].Status != "exists" ||
		found["Codex test"].Status != "exists" || found["Codex test"].Source != "Codex" {
		t.Fatalf("preview: %+v", found)
	}
	if again := scan(); !reflect.DeepEqual(again, found) {
		t.Fatal("unstable scan IDs")
	}
	relay, claude := found["Relay"].ID, found["Claude Code"].ID
	payload, _ := json.Marshal(map[string][]string{"ids": {relay, claude, relay, "stale"}})
	var applied map[string][]string
	if err := json.Unmarshal(request("POST", "apply", string(payload)), &applied); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(applied["added"], []string{relay}) || !reflect.DeepEqual(applied["skipped"], []string{claude, relay, "stale"}) {
		t.Fatalf("apply: %v", applied)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"gateway.example:3535", "relay-secret-1234", "gpt-test", `"unknown": true`} {
		if !strings.Contains(string(saved), want) {
			t.Errorf("setting %q missing", want)
		}
	}
	if strings.Contains(string(saved), "backup-secret") || len(g.Providers()) != 1 {
		t.Fatal("unexpected provider imported")
	}
	found = scan()
	if found["Relay"].Status != "exists" || found["Backup"].Status != "new" {
		t.Fatalf("post-apply scan: %+v", found)
	}
	for file, want := range files {
		got, err := os.ReadFile(filepath.Join(home, file))
		if err != nil || string(got) != want {
			t.Errorf("source %s changed: %v", file, err)
		}
	}
}

func TestExternalWritePathRejectsToolDirectoryAliases(t *testing.T) {
	home := t.TempDir()
	tool := filepath.Join(home, ".claude")
	if err := os.Mkdir(tool, 0700); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(home, "paddock")
	if err := os.Symlink(tool, alias); err != nil {
		t.Fatal(err)
	}
	if externalWritePath(filepath.Join(alias, "gateway.json"), home) {
		t.Fatal("accepted tool directory via symlink")
	}
	if !externalWritePath(filepath.Join(home, "other", "gateway.json"), home) {
		t.Fatal("rejected gateway settings path")
	}
}

func TestConcurrentExternalImportProviderAndSettings(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".claude")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"env":{"ANTHROPIC_BASE_URL":"https://claude.example","ANTHROPIC_AUTH_TOKEN":"fake-import-key"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, "gateway.json")
	oldPath := SettingsPath
	SettingsPath = func() string { return path }
	t.Cleanup(func() { SettingsPath = oldPath })
	g, errs := New(&config.Config{Listen: "127.0.0.1:3535"}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	handler := g.Handler()
	request := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		return rec
	}
	scan := request("GET", "/paddock/import/external/scan", "")
	var candidates ExternalScanResult
	if err := json.Unmarshal(scan.Body.Bytes(), &candidates); scan.Code != http.StatusOK || err != nil || len(candidates.Candidates) != 1 {
		t.Fatalf("scan failed: %d %s", scan.Code, scan.Body)
	}
	apply, err := json.Marshal(map[string][]string{"ids": {candidates.Candidates[0].ID}})
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 4)
	for _, edit := range []struct{ method, path, body string }{
		{"POST", "/paddock/import/external/apply", string(apply)},
		{"POST", "/paddock/providers", `{"preset":"deepseek","plan":"api","key":"fake-added-key","id":"added"}`},
		{"PUT", "/paddock/settings", `{"failover":"off"}`},
		{"PUT", "/paddock/settings", `{"group":"auto","tiers":{"light":"added/model"}}`},
	} {
		go func() {
			<-start
			results <- request(edit.method, edit.path, edit.body)
		}()
	}
	close(start)
	for range cap(results) {
		if rec := <-results; rec.Code != http.StatusOK {
			t.Errorf("edit failed: %d %s", rec.Code, rec.Body)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var saved config.Config
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, provider := range saved.Providers {
		for _, key := range provider.Keys {
			keys[key] = true
		}
	}
	if !keys["fake-import-key"] || !keys["fake-added-key"] || saved.Failover != "off" ||
		len(saved.Groups) != 1 || saved.Groups[0].Tiers.Ref("light") != "added/model" {
		t.Errorf("concurrent edits lost from gateway.json: %s", data)
	}
}
