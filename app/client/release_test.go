package client

import (
	"context"
	"errors"
	"testing"
)

// Each machine's Paddock release, as it reports it.
func TestNodeDevicesRelease(t *testing.T) {
	ds := nodeDevices([]NodeStatus{
		{Name: "local", Kind: "hub", Status: "online", Info: &NodeInfo{OS: "darwin", Arch: "arm64", Version: "abc", Release: "0.0.6"}},
		{Name: "old", Kind: "ssh", Status: "online", Info: &NodeInfo{OS: "linux", Arch: "amd64", Version: "def"}},
	})
	if ds[0].Release != "0.0.6" || ds[1].Release != "" || ds[0].Agentd != "abc" {
		t.Fatalf("%+v", ds)
	}
}

// The Hub's release, asked of it at most once a minute; a failed ask is
// tried again.
func TestHubRelease(t *testing.T) {
	asks := 0
	fail := true
	l := &Live{hubSelf: func(ctx context.Context) (string, string, error) {
		asks++
		if fail {
			return "", "", errors.New("not connected")
		}
		return "0.0.5", "cli", nil
	}}
	if r, _ := l.hubRelease(context.Background()); r != "" {
		t.Fatal(r)
	}
	fail = false
	if r, b := l.hubRelease(context.Background()); r != "0.0.5" || b != "cli" {
		t.Fatal(r, b)
	}
	l.hubRelease(context.Background())
	if asks != 2 {
		t.Fatalf("asked %d times", asks)
	}
	if r, _ := (&Live{}).hubRelease(context.Background()); r != "" {
		t.Fatal("a source without HubSelf")
	}
}
