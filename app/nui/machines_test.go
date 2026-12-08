package nui

import (
	"testing"
	"time"

	"paddock/app/client"
)

// One answer to "is it online" for both of Devices' areas: this machine,
// joined to a Hub, is online while its link is up, whatever the Hub's
// record of it says; any other device as the Hub says.
func TestDeviceOnline(t *testing.T) {
	SetLang("en")
	w := &client.Workspace{Source: "hub", Hub: client.HubInfo{Online: true, Link: "lan"}}
	me := client.Device{ID: "laptop", Name: "MacBook-Pro.local", Kind: "desktop", Perm: "full", This: true, OS: "macos",
		Route: "lan", LastSeen: time.Now().Add(-14 * time.Minute)}
	if !DeviceOnline(w, me) {
		t.Fatal("this machine, link up, offline")
	}
	if got := DeviceLine(w, me); got != "Mac · Online · local network" {
		t.Fatalf("%q", got)
	}
	w.Hub.Online, w.Hub.Link = false, "offline"
	if DeviceOnline(w, me) {
		t.Fatal("this machine online with the link down")
	}
	phone := client.Device{ID: "p", Kind: "phone", Perm: "approve", OS: "iOS 27.2", LastSeen: time.Now().Add(-14 * time.Minute)}
	if DeviceOnline(w, phone) || DeviceLine(w, phone) != "iPhone · Offline · seen 14m ago" {
		t.Fatalf("%q", DeviceLine(w, phone))
	}
	phone.Online, phone.Route = true, "private"
	if got := DeviceLine(w, phone); got != "iPhone · Online · Tailscale" {
		t.Fatalf("%q", got)
	}
	// The Hub's own machine, this app being the Hub.
	local := &client.Workspace{Source: "live", Hub: client.HubInfo{Name: "Mini"}}
	if !IsThisDevice(local, client.Device{Kind: "hub", This: true}) || IsThisDevice(w, client.Device{Kind: "hub", This: true}) {
		t.Fatal("which Hub is this machine")
	}
}
