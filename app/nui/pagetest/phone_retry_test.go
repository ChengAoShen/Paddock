//go:build !js

package pagetest

import (
	"errors"
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui"
)

// retryBackend cannot reach the Hub the first time it pairs.
type retryBackend struct {
	*scanBackend
	tries int
}

func (b *retryBackend) PairWith(o string) (string, error) {
	b.tries++
	if b.tries == 1 {
		return "", errors.New("relay: could not reach the hub: lan: timeout; relay: off")
	}
	return b.scanBackend.PairWith(o)
}

// A pasted link that could not reach the Hub is tried again with Retry.
func TestPhonePairPasteRetry(t *testing.T) {
	_, sb := pairPhone(t, sample.NewEmpty(), "/board")
	b := &retryBackend{scanBackend: sb}
	a := nui.New(b, nui.Options{Start: "/board", Sync: true})
	t.Cleanup(a.Close)
	tt := phoneTester(a, "/board")
	if err := tt.Click("Paste a link instead"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Click("paddock://pair?o=…")
	tt.Frame()
	tt.Type("paddock://pair?o=abc")
	tt.Frame()
	if err := tt.Click("Pair"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Could not reach the Hub. Is the phone on the same network, or is its relay on?") {
		t.Fatalf("no reason: %q", tt.Texts())
	}
	if err := tt.Click("Retry"); err != nil {
		t.Fatalf("no Retry: %v %q", err, tt.Texts())
	}
	tt.Frame()
	tt.Frame()
	if b.tries != 2 || b.joined != "paddock://pair?o=abc" || tt.HasText("Could not reach") {
		t.Fatalf("tries %d joined %q: %q", b.tries, b.joined, tt.Texts())
	}
}

// A scanned code that could not reach the Hub: the toast offers Retry;
// another failure is said without it.
func TestPairFailedOffersRetry(t *testing.T) {
	a, _ := pairPhone(t, sample.NewEmpty(), "/board")
	tt := phoneTester(a, "/board")
	retried := 0
	a.PairFailed(errors.New("relay: could not reach the hub: timeout"), "Studio Mac", func() { retried++ })
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Could not reach Studio Mac") {
		t.Fatalf("no toast: %q", tt.Texts())
	}
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if retried != 1 {
		t.Fatalf("retried %d", retried)
	}
	a.PairFailed(errors.New("pairing offer expired"), "Studio Mac", func() { retried++ })
	tt.Frame()
	tt.Frame()
	if !tt.HasText("pairing offer expired") || tt.HasText("Retry") {
		t.Fatalf("an expired code offered again: %q", tt.Texts())
	}
}
