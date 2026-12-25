package agentd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A bare Claude Code alias (a 0.0.22 default, an older phone) is asked as
// the full id Claude Code sends, and refused only when the vendor has no
// account in the pool.
func TestPoolServesAliases(t *testing.T) {
	serve := func(known map[string]string) (string, *[]string) {
		var asked []string
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req struct{ Model string }
			_ = json.NewDecoder(r.Body).Decode(&req)
			asked = append(asked, req.Model)
			n, ok := known[req.Model]
			if !ok {
				n = "nothing in the pool serves " + req.Model
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"nothing": n})
		}))
		t.Cleanup(s.Close)
		return s.URL, &asked
	}
	ctx := context.Background()
	base, asked := serve(map[string]string{"claude-opus-5-6": "", "claude-sonnet-5-6": "", "claude-opus-5-5": ""})
	for _, m := range []string{"opus", "sonnet[1m]", "default", "claude-opus-5-5"} {
		if _, err := poolServes(ctx, base, "claude", "Claude Code", m); err != nil {
			t.Errorf("%s: %v", m, err)
		}
	}
	if (*asked)[0] != "claude-opus-5-6" || (*asked)[1] != "claude-sonnet-5-6" {
		t.Errorf("asked %v", *asked)
	}
	// a plan without the newest generation: the newest it has
	base, _ = serve(map[string]string{"claude-opus-5-5": "", "claude-opus-4-8": "", "claude/claude-opus-5-6": ""})
	if use, err := poolServes(ctx, base, "claude", "Claude Code", "opus"); err != nil || use != "claude/claude-opus-5-5" {
		t.Errorf("opus where the pool stops at 5.5: %q %v", use, err)
	}
	// a bare Codex model nothing lists: the codex vendor has an account
	base, _ = serve(map[string]string{"codex/gpt-old": ""})
	if _, err := poolServes(ctx, base, "codex", "Codex", "gpt-old"); err != nil {
		t.Errorf("bare codex model: %v", err)
	}
	// the vendor truly has no account and own login is off: refused
	base, _ = serve(map[string]string{"claude/claude-haiku-5-5": "No account in the pool serves it"})
	if _, err := poolServes(ctx, base, "claude", "Claude Code", "haiku"); err == nil {
		t.Error("haiku with no Claude account in the pool started")
	}
	base, _ = serve(nil)
	if _, err := poolServes(ctx, base, "claude", "Claude Code", "opus"); err == nil {
		t.Error("opus with no claude provider at all started")
	}
}
