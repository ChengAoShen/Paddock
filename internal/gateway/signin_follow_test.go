package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/claudeauth"
)

// Signed in to another account, the first request for a model only the
// new one offers is served by the pool as that account, with no usage read
// between (2026-12-24: twelve requests and more went on the program's own
// sign-in until the pool noticed).
func TestAnotherSignInServesAtOnce(t *testing.T) {
	home := claudeHome(t, "old@example.com")
	info, err := claudeauth.ReadInfo(home)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, "cache", "model-catalog")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	name := info.Org + "-" + sha12(info.Account) + "-cc.json"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(`{"catalog":{"config":{"models":[{"id":"claude-haiku-5-5"}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	gw, g := claudeGW(t, home)
	const ask = `{"model":"claude-opus-5-6","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"hi"}]}`
	if code, body := post(t, gw.URL+"/v1/messages", ask); code != 400 || !strings.Contains(body, NoAccount) {
		t.Fatalf("the old account's catalog has no Opus 5.6: %d %s", code, body)
	}
	other := claudeHome(t, "new@example.com")
	b, err := os.ReadFile(filepath.Join(other, ".claude.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, body := post(t, gw.URL+"/v1/messages", ask); code != 200 {
		t.Fatalf("after the sign-in: %d %s", code, body)
	}
	if l := g.Routes(); len(l) == 0 || l[0].Account != "new@example.com" || l[0].Own {
		t.Fatalf("routes %+v", l)
	}
}

func sha12(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])[:12]
}
