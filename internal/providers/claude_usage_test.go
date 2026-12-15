//go:build !windows

package providers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"paddock/internal/claudeauth"
	"paddock/internal/config"
)

// A usage read on an account whose sign-in expired says so and starts no
// program: Claude Code renews the sign-in on the account's next real run.
// (It used to start Claude Code to renew it, from every few-minute read.)
func TestClaudeUsageNeverStartsClaudeCode(t *testing.T) {
	home := t.TempDir()
	signIn(t, home, "acct-1", "a@example.com")
	exp := time.Now().Add(-time.Hour).UnixMilli()
	cred := fmt.Sprintf(`{"claudeAiOauth":{"accessToken":"old","expiresAt":%d}}`, exp)
	if err := os.WriteFile(filepath.Join(home, ".credentials.json"), []byte(cred), 0o600); err != nil {
		t.Fatal(err)
	}
	// a fake claude that leaves a mark when started
	mark := filepath.Join(t.TempDir(), "started")
	bin := filepath.Join(t.TempDir(), "claude")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\ntouch "+mark+"\necho '{\"is_error\":false}'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	old := claudeauth.UsageURL
	claudeauth.UsageURL = srv.URL
	t.Cleanup(func() { claudeauth.UsageURL = old })

	p, err := NewClaudeProvider(config.Provider{ID: "claude", Kind: "claude", Binary: bin, Homes: []string{home}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	a := p.Accounts()[0]
	if err := p.PollUsage(context.Background()); !errors.Is(err, claudeauth.ErrExpired) {
		t.Fatalf("PollUsage = %v, want ErrExpired", err)
	}
	if err := p.PollAccountUsage(context.Background(), a.ID); !errors.Is(err, claudeauth.ErrExpired) {
		t.Fatalf("PollAccountUsage = %v, want ErrExpired", err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Fatal("a usage read started Claude Code")
	}
	if s := a.State.Snapshot(); !strings.Contains(s.QuotaError, "expired") {
		t.Fatalf("the account does not say its sign-in expired: %q", s.QuotaError)
	}
	if hits.Load() != 0 {
		t.Fatalf("the usage endpoint was asked with an expired token: %d", hits.Load())
	}
}
