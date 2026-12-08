package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/selfupdate"
)

func TestSign(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	dir := t.TempDir()
	sums := filepath.Join(dir, "SHA256SUMS")
	body := "0123  paddock-cli-0.0.6-linux-amd64\n4567  paddock-0.0.6-mac-arm64.dmg\n"
	os.WriteFile(sums, []byte(body), 0o644)
	key := base64.StdEncoding.EncodeToString(priv)

	if err := sign(sums, key+"\n", pub); err != nil {
		t.Fatal(err)
	}
	sig, err := os.ReadFile(sums + ".sig")
	if err != nil {
		t.Fatal(err)
	}
	// what a Hub checks
	if err := selfupdate.VerifySums(pub, []byte(body), string(sig)); err != nil {
		t.Fatal(err)
	}
	if err := selfupdate.VerifySums(pub, []byte(body+"x"), string(sig)); err == nil {
		t.Fatal("a changed SHA256SUMS passed")
	}
}

func TestSignRefuses(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	dir := t.TempDir()
	sums := filepath.Join(dir, "SHA256SUMS")
	os.WriteFile(sums, []byte("0123  x\n"), 0o644)
	key := base64.StdEncoding.EncodeToString(priv)
	for name, err := range map[string]error{
		"no key":    sign(sums, "", pub),
		"short key": sign(sums, base64.StdEncoding.EncodeToString(priv[:32]), pub),
		"wrong key": sign(sums, key, other),
		"no file":   sign(filepath.Join(dir, "missing"), key, pub),
		"empty file": func() error {
			os.WriteFile(filepath.Join(dir, "empty"), nil, 0o644)
			return sign(filepath.Join(dir, "empty"), key, pub)
		}(),
	} {
		if err == nil {
			t.Errorf("%s: signed", name)
		}
	}
	if _, err := os.Stat(sums + ".sig"); err == nil {
		t.Fatal("a signature was written by a refused key")
	}
	// the release key is the one main checks against
	if !strings.HasPrefix(base64.StdEncoding.EncodeToString(selfupdate.Key()), "yGYt") {
		t.Fatal("main does not check against the release key")
	}
}
