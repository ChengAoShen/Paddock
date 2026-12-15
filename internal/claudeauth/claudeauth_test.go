package claudeauth

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// A home's sign-in is read from its .claude.json; one with no account is
// signed out, and its models fall back to the defaults without a catalog.
func TestReadInfo(t *testing.T) {
	dir := t.TempDir()
	if _, err := ReadInfo(dir); !SignedOut(err) {
		t.Fatalf("no state file: %v, want signed out", err)
	}
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"oauthAccount":null}`)
	if _, err := ReadInfo(dir); !errors.Is(err, ErrSignedOut) {
		t.Fatalf("no account: %v", err)
	}
	write(`{"oauthAccount":{"emailAddress":"a@b.c","organizationType":"claude_max","organizationUuid":"o1","accountUuid":"u1"}}`)
	in, err := ReadInfo(dir)
	if err != nil || in.Email != "a@b.c" || in.Plan != "max" || in.Org != "o1" || in.Account != "u1" {
		t.Fatalf("ReadInfo = %+v, %v", in, err)
	}
	if got := Models(dir, in); !slices.Equal(got, DefaultModels) {
		t.Errorf("Models without a catalog = %v", got)
	}
	if HomeDir(dir) != dir {
		t.Errorf("HomeDir(%s) = %s", dir, HomeDir(dir))
	}
}

// Token reads the access token from the home's credentials file and
// says when it has run out; Claude Code renews it, never Paddock.
func TestToken(t *testing.T) {
	dir := t.TempDir()
	old := readKeychain
	readKeychain = func(string) ([]byte, error) { return nil, errors.New("no keychain") }
	t.Cleanup(func() { readKeychain = old })
	cred := func(access string, exp time.Time) {
		b := fmt.Sprintf(`{"claudeAiOauth":{"accessToken":%q,"expiresAt":%d}}`, access, exp.UnixMilli())
		if err := os.WriteFile(filepath.Join(dir, ".credentials.json"), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cred("old", time.Now().Add(-time.Hour))
	if _, err := Token(dir); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired: %v", err)
	}
	cred("new", time.Now().Add(time.Hour))
	if tok, err := Token(dir); err != nil || tok != "new" {
		t.Fatalf("Token = %q, %v", tok, err)
	}
}
