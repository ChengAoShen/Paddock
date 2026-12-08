//go:build !ios && !android

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/pairing"
	"paddock/internal/relay"
)

// offerRelay opens a pairing offer and returns the relay it carries, as
// the shell reports it and as the code itself says.
func offerRelay(t *testing.T) string {
	t.Helper()
	o, err := (&Shell{}).CreatePairingOffer("approve")
	if err != nil {
		t.Fatal(err)
	}
	off, err := pairing.ParseOffer(o.URL)
	if err != nil && o.Relay == "" && strings.Contains(err.Error(), "no address or relay") {
		return "" // a machine with no LAN address: the offer has neither
	}
	if err != nil {
		t.Fatal(err)
	}
	if off.Relay != o.Relay {
		t.Fatalf("offer code relay %q, reported %q", off.Relay, o.Relay)
	}
	return o.Relay
}

// The relay is on by default (wss://relay.paddock.ing); Settings turns it
// off in remote.json, and then a pairing offer carries no relay.
func TestPairingOfferRelaySetting(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PADDOCK_HOME", home)
	t.Setenv("PADDOCK_RELAY", "")
	oldPhone := phoneOS
	phoneOS = false
	t.Cleanup(func() { phoneOS = oldPhone })
	hostHub(t, home, `{"listen":"127.0.0.1:0"}`, "127.0.0.1:1", true)
	sh := &Shell{}

	if got := offerRelay(t); got != "wss://relay.paddock.ing" {
		t.Fatalf("default relay %q", got)
	}
	if !sh.RelayEnabled() {
		t.Fatal("relay off by default")
	}

	if err := sh.SetRelayEnabled(false); err != nil {
		t.Fatal(err)
	}
	if sh.RelayEnabled() {
		t.Fatal("relay still on")
	}
	if got := offerRelay(t); got != "" {
		t.Fatalf("relay turned off, the offer carries %q", got)
	}
	b, _ := os.ReadFile(filepath.Join(home, "remote.json"))
	if !strings.Contains(string(b), `"off"`) {
		t.Fatalf("remote.json: %s", b)
	}

	if err := sh.SetRelayEnabled(true); err != nil {
		t.Fatal(err)
	}
	if got := offerRelay(t); got != relay.DefaultURL {
		t.Fatalf("relay back on, the offer carries %q", got)
	}

	// A relay of one's own stays, and the environment overrides the file.
	if err := os.WriteFile(filepath.Join(home, "remote.json"), []byte(`{"relay":"wss://relay.example.com","listen":"127.0.0.1:0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := sh.SetRelayEnabled(true); err != nil {
		t.Fatal(err)
	}
	if got := offerRelay(t); got != "wss://relay.example.com" {
		t.Fatalf("own relay: %q", got)
	}
	t.Setenv("PADDOCK_RELAY", "off")
	if got := offerRelay(t); got != "" {
		t.Fatalf("PADDOCK_RELAY=off, the offer carries %q", got)
	}
	t.Setenv("PADDOCK_RELAY", "ws://127.0.0.1:8787")
	if got := offerRelay(t); got != "ws://127.0.0.1:8787" {
		t.Fatalf("PADDOCK_RELAY: %q", got)
	}
}
