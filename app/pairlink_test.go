package main

import (
	"context"
	"testing"
	"time"
)

// A paddock://pair link the system opens the phone app with pairs: one that
// comes before the tabs are up waits for them; other URLs are left alone.
func TestOpenPairLink(t *testing.T) {
	saved, savedPhone := pairWithCode, phone
	defer func() { pairWithCode, phone, pendingPair = saved, savedPhone, "" }()
	got := make(chan string, 1)
	pairWithCode = func(_ context.Context, code string) (string, error) {
		got <- code
		return "Studio", nil
	}

	phone = nil
	openPairLink("https://paddock.ing/")
	if pendingPair != "" {
		t.Fatalf("a web link was kept: %q", pendingPair)
	}
	openPairLink("paddock://pair?o=early")
	if pendingPair != "paddock://pair?o=early" {
		t.Fatalf("a link before the tabs was not kept: %q", pendingPair)
	}

	phone = &phoneShell{}
	openPairLink("paddock://pair?o=now")
	select {
	case code := <-got:
		if code != "paddock://pair?o=now" {
			t.Fatalf("paired with %q", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the link did not pair")
	}
}
