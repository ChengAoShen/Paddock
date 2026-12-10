//go:build !windows

package claudebridge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An account left unused has an expired access token; Renew runs Claude
// Code's /usage in its home, which renews it, and Token reads it after.
func TestRenewExpiredSignIn(t *testing.T) {
	dir := t.TempDir()
	cred := func(access string, exp time.Time) string {
		return fmt.Sprintf(`{"claudeAiOauth":{"accessToken":%q,"expiresAt":%d}}`, access, exp.UnixMilli())
	}
	creds := filepath.Join(dir, ".credentials.json")
	if err := os.WriteFile(creds, []byte(cred("old", time.Now().Add(-time.Hour))), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Token(dir); !errors.Is(err, ErrExpired) {
		t.Fatalf("Token = %v, want ErrExpired", err)
	}
	// a fake claude that, asked /usage, renews the sign-in in its home
	bin := filepath.Join(t.TempDir(), "claude")
	script := "#!/bin/sh\n" +
		`[ "$2" = "/usage" ] || exit 3` + "\n" +
		`printf '%s' '` + cred("new", time.Now().Add(time.Hour)) + `' > "$CLAUDE_CONFIG_DIR/.credentials.json"` + "\n" +
		`echo '{"is_error":false,"result":"ok"}'` + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	b := New(Options{Binary: bin})
	if err := b.Renew(context.Background(), dir); err != nil {
		t.Fatalf("Renew: %v", err)
	}
	tok, err := Token(dir)
	if err != nil || tok != "new" {
		t.Fatalf("Token = %q, %v; want the renewed one", tok, err)
	}
	if b, _ := os.ReadFile(creds); !strings.Contains(string(b), `"new"`) {
		t.Fatalf("credentials not renewed: %s", b)
	}
}
