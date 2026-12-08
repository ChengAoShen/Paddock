package main

import (
	"os"
	"path/filepath"
	"testing"

	"paddock/internal/pairing"
)

// release makes this test a release build (mygo build) on a desktop or a
// phone, with link.dir (where paired Hubs are kept) in a temp dir.
func release(t *testing.T, phone bool) string {
	t.Helper()
	t.Setenv("MYGO_ENV", "production")
	dir := t.TempDir()
	oldPhone, oldDir := phoneOS, link.dir
	phoneOS, link.dir = phone, dir
	t.Cleanup(func() { phoneOS, link.dir = oldPhone, oldDir })
	return dir
}

func loadSettings(t *testing.T, dir, saved string) Settings {
	t.Helper()
	if saved != "" {
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(saved), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	st := &settingsStore{s: Settings{Source: "mock"}}
	st.load(dir)
	return st.get()
}

// A desktop release build offers no sample workspace: a saved choice of
// it opens this machine instead, and it cannot be chosen again.
func TestReleaseHasNoSample(t *testing.T) {
	dir := release(t, false)
	if sampleAllowed() {
		t.Fatal("a desktop production build offers the sample")
	}
	if got := loadSettings(t, dir, `{"source":"mock","onboarded":true}`).Source; got != "live" {
		t.Fatalf("source = %q, want live", got)
	}
	if err := (&Paddock{}).SetSource("mock"); err == nil {
		t.Fatal("chose the sample in a release build")
	}
	if (nuiBackend{}).Platform().Sample {
		t.Fatal("the native UI is told the sample exists")
	}
}

// A phone in a release build that has not paired with a Hub offers the
// sample ("Look around first", for App Review too) but does not open on
// it: a first launch shows the empty workspace that asks to pair.
func TestReleasePhoneUnpairedOffersSample(t *testing.T) {
	dir := release(t, true)
	if !sampleAllowed() {
		t.Fatal("an unpaired phone does not offer the sample")
	}
	if !(nuiBackend{}).Platform().Sample {
		t.Fatal("the native UI is not told the sample exists")
	}
	if got := loadSettings(t, dir, "").Source; got != "hub" {
		t.Fatalf("first launch source = %q, want hub (the empty workspace)", got)
	}
	if got := loadSettings(t, dir, `{"source":"mock","onboarded":true}`).Source; got != "mock" {
		t.Fatalf("a chosen sample was not kept: source = %q", got)
	}
}

// Once a Hub is paired the sample is gone and its choice opens the Hub;
// forgetting the last Hub offers it again.
func TestReleasePhonePairedHasNoSample(t *testing.T) {
	dir := release(t, true)
	hubs := pairing.OpenHubs(dir)
	if err := hubs.Put(pairing.HubRecord{ID: "hub1", Name: "Studio", Perm: pairing.PermApprove}); err != nil {
		t.Fatal(err)
	}
	if sampleAllowed() {
		t.Fatal("a paired phone offers the sample")
	}
	if (nuiBackend{}).Platform().Sample {
		t.Fatal("the native UI is told the sample exists on a paired phone")
	}
	if got := loadSettings(t, dir, `{"source":"mock","hub":"hub1","onboarded":true}`).Source; got != "hub" {
		t.Fatalf("source = %q, want hub", got)
	}
	if err := (&Paddock{}).SetSource("mock"); err == nil {
		t.Fatal("chose the sample on a paired phone")
	}
	if err := hubs.Remove("hub1"); err != nil {
		t.Fatal(err)
	}
	if !sampleAllowed() {
		t.Fatal("forgetting the last Hub did not bring the sample back")
	}
}
