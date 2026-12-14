package gateway

import (
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/config"
	"paddock/internal/providers"
)

// A ChatGPT account compacts Codex's conversation itself: the request goes
// to it with compaction_trigger as Codex sent it (Paddock's checkpoints
// expanded, the tools kept, no summary prompt) and its stream back as it
// came; another vendor is still asked for a summary (magpie's
// codex_backend.go).
func TestCompactionTriggerUnchangedForChatGPT(t *testing.T) {
	t.Setenv("PADDOCK_HOME", t.TempDir())
	user := t.TempDir()
	t.Setenv("HOME", user)
	home := filepath.Join(user, ".codex")
	os.MkdirAll(home, 0o700)
	os.WriteFile(filepath.Join(home, "auth.json"), fakeCodexAuth("me@example.com", "acct-1"), 0o600)
	t.Setenv("CODEX_HOME", home)
	f := false
	g, errs := New(&config.Config{Discover: &f, OwnLogins: map[string]bool{"codex": true}, Providers: []config.Provider{
		{ID: "codex", Kind: "codex", Homes: []string{home}},
		{ID: "a", Kind: "anthropic", BaseURL: "http://127.0.0.1:1", Keys: []string{"k"}, Models: []string{"m"}},
	}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	req := `{"model":"codex/gpt-5","stream":true,"tools":[{"type":"function","name":"exec_command","parameters":{"type":"object"}}],"input":[
		{"type":"compaction","encrypted_content":"` + checkpointPrefix + `ZWFybGllcg"},
		{"type":"message","role":"user","content":"original task"},{"type":"compaction_trigger"}]}`
	r, _ := http.NewRequest("POST", "/v1/responses", strings.NewReader(req))
	in, err := g.parse(providers.Responses, r, []byte(req))
	if err != nil || !in.compact {
		t.Fatalf("parse: %v compact %v", err, in.compact)
	}
	codex := Target{Provider: g.provider("codex"), Model: "gpt-5"}
	other := Target{Provider: g.provider("a"), Model: "m"}
	if !nativeCompact(in, codex, providers.Responses) || nativeCompact(in, other, providers.Anthropic) {
		t.Fatalf("native: codex %v, other %v", nativeCompact(in, codex, providers.Responses), nativeCompact(in, other, providers.Anthropic))
	}
	b, err := g.upstreamBody(in, codex, providers.Responses)
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	if !strings.Contains(body, `"type":"compaction_trigger"`) || strings.Contains(body, compactPrompt) || !strings.Contains(body, "exec_command") ||
		!strings.Contains(body, `Conversation summary:\nearlier`) || strings.Contains(body, checkpointPrefix) || !strings.Contains(body, `"model":"gpt-5"`) {
		t.Fatalf("to the ChatGPT backend: %s", body)
	}
	b, _ = g.upstreamBody(in, other, providers.Anthropic)
	if body := string(b); strings.Contains(body, "compaction_trigger") || !strings.Contains(body, compactPrompt) || strings.Contains(body, "exec_command") {
		t.Fatalf("to another vendor: %s", body)
	}
	// a client that does not stream gets the summary made as before
	in.stream = false
	if nativeCompact(in, codex, providers.Responses) {
		t.Fatalf("native for a client that does not stream")
	}
}
