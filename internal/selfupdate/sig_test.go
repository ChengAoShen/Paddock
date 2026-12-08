package selfupdate

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The key compiled in is app/mygo.json's updates.publicKey: the one the
// release workflow's MYGO_UPDATER_PRIVATE_KEY signs with.
func TestReleaseKeyIsTheUpdaterKey(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	b, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "app", "mygo.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Updates struct {
			PublicKey string `json:"publicKey"`
		} `json:"updates"`
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Updates.PublicKey == "" || cfg.Updates.PublicKey != releaseKey {
		t.Fatalf("releaseKey %q, app/mygo.json %q", releaseKey, cfg.Updates.PublicKey)
	}
	if !TestBuild && publicKey != releaseKey {
		t.Fatal("a build without paddock_testkey uses another key")
	}
}

func TestVerifySums(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	sums := []byte("aaaa  paddock-cli-0.0.7-linux-amd64\n")
	sig := SignSums(priv, sums)
	if err := VerifySums(pub, sums, sig+"\n"); err != nil {
		t.Fatal(err)
	}
	if err := VerifySums(other, sums, sig); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("another key: %v", err)
	}
	if err := VerifySums(pub, append(sums, 'x'), sig); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("changed sums: %v", err)
	}
	if err := VerifySums(pub, sums, ""); !errors.Is(err, ErrUnsigned) {
		t.Fatalf("no signature: %v", err)
	}
	if err := VerifySums(pub, sums, "not base64!"); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("garbage: %v", err)
	}
}

func TestSumFor(t *testing.T) {
	h := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789ABCDEF"
	sums := []byte(h + "  paddock-cli-0.0.7-linux-amd64\n" + h[:10] + "  short\n" + h + " *paddock-cli-0.0.7-windows-amd64.exe\n")
	if s, ok := SumFor(sums, "paddock-cli-0.0.7-linux-amd64"); !ok || s != "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" {
		t.Fatal(s, ok)
	}
	if _, ok := SumFor(sums, "paddock-cli-0.0.7-windows-amd64.exe"); !ok {
		t.Fatal("binary-mode line")
	}
	if _, ok := SumFor(sums, "short"); ok {
		t.Fatal("a short sum")
	}
	if _, ok := SumFor(sums, "paddock-cli-0.0.7-linux"); ok {
		t.Fatal("a prefix")
	}
}
