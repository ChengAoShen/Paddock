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

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
		ok   bool
	}{
		{"0.0.5", "0.0.6", -1, true},
		{"0.0.6", "0.0.5", 1, true},
		{"v0.0.6", "0.0.6", 0, true},
		{"0.0.10", "0.0.9", 1, true},
		{"0.1.0", "0.0.99", 1, true},
		{"1.0", "1.0.0", 0, true},
		{"0.0.6-beta.1", "0.0.6", -1, true},
		{"0.0.6", "0.0.6-beta.1", 1, true},
		{"0.0.6-beta.2", "0.0.6-beta.10", -1, true},
		{"0.0.6-alpha", "0.0.6-beta", -1, true},
		{"0.0.6-beta", "0.0.6-beta.1", -1, true},
		// development builds are never older or newer
		{"dev", "0.0.6", 0, false},
		{"0.0.6", "", 0, false},
		{"0.0.0", "0.0.6", 0, false},
		{"abc", "0.0.6", 0, false},
	} {
		got, ok := Compare(c.a, c.b)
		if got != c.want || ok != c.ok {
			t.Errorf("Compare(%q, %q) = %d, %v; want %d, %v", c.a, c.b, got, ok, c.want, c.ok)
		}
	}
	if Older("dev", "0.0.6") || Older("0.0.6", "dev") || !Older("0.0.5", "0.0.6") || Older("0.0.6", "0.0.6") {
		t.Fatal("Older")
	}
	if Shown("dev") != "development build" || Shown("") != "development build" || Shown("v0.0.6") != "0.0.6" {
		t.Fatal("Shown")
	}
}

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
