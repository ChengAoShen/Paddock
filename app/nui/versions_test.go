package nui

import (
	"testing"

	"paddock/app/client"
)

// The app-wide word on an older Hub names both versions.
func TestOlderHubText(t *testing.T) {
	SetLang("en")
	w := &client.Workspace{Source: "hub", Hub: client.HubInfo{Name: "studio.local", Release: "0.0.5"}}
	noteVersions(w, "0.0.6")
	if got := ErrText(client.ErrOldHub); got != "studio runs 0.0.5; this machine runs 0.0.6. Update Paddock there to do this." {
		t.Fatal(got)
	}
	// its machine's own report comes first
	w.Devices = []client.Device{{Kind: "hub", Release: "0.0.4"}}
	if HubRelease(w) != "0.0.4" || HubOlder(w, "0.0.6") != -1 || HubOlder(w, "0.0.3") != 1 || HubOlder(w, "0.0.4") != 0 {
		t.Fatal("HubRelease / HubOlder")
	}
	// a Hub that does not say is older than 0.0.6; a development build is never compared
	w.Devices, w.Hub.Release = nil, ""
	if HubOlder(w, "0.0.6") != -1 || HubOlder(w, "dev") != 0 {
		t.Fatal("unknown or dev")
	}
	if got := OlderHubText("studio", "", "0.0.6"); got != "studio runs an older Paddock; this machine runs 0.0.6" {
		t.Fatal(got)
	}
	if got := OlderHubText("studio", "dev", "0.0.6"); got != "studio runs a development build; this machine runs 0.0.6" {
		t.Fatal(got)
	}
	if ReleaseText("") != "" || ReleaseText("dev") != "Development build" || ReleaseText("v0.0.6") != "Paddock 0.0.6" {
		t.Fatal("ReleaseText")
	}
	// this machine's own Hub: nothing to compare
	if HubOlder(&client.Workspace{Source: "live"}, "0.0.6") != 0 {
		t.Fatal("own Hub compared")
	}
}
