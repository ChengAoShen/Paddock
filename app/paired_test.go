package main

import (
	"testing"
	"time"

	"paddock/internal/pairing"
)

// A paired device is online when the Hub says it is connected, however
// long ago it connected; this device, asking, is online; a revoked one
// never is.
func TestPairedOnline(t *testing.T) {
	long := time.Now().Add(-14 * time.Minute)
	out := pairedDevices([]pairing.PairedDevice{
		{ID: "a", Name: "Desk", Platform: "macos", LastSeen: long, Online: true},
		{ID: "b", Name: "Phone", Platform: "ios", LastSeen: long},
		{ID: "me", Name: "MacBook", Platform: "macos", LastSeen: long},
		{ID: "c", Name: "Old", Platform: "ios", LastSeen: time.Now(), Revoked: true},
	})
	markThis(out, "me", "tailscale")
	want := map[string]bool{"dev:a": true, "dev:b": false, "dev:me": true, "dev:c": false}
	for _, d := range out {
		if d.Online != want[d.ID] {
			t.Errorf("%s online %v", d.ID, d.Online)
		}
		if d.ID == "dev:me" && (!d.This || d.Route != "tailscale" || time.Since(d.LastSeen) > time.Minute) {
			t.Errorf("this device: %+v", d)
		}
	}
}
