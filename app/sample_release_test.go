package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A release build (mygo build) offers no sample workspace: a saved choice
// of it opens this machine instead, and it cannot be chosen again.
func TestReleaseHasNoSample(t *testing.T) {
	t.Setenv("MYGO_ENV", "production")
	if sampleAllowed() {
		t.Fatal("a production build offers the sample")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"source":"mock","onboarded":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st := &settingsStore{s: Settings{Source: "mock"}}
	st.load(dir)
	if got := st.get().Source; got != "live" {
		t.Fatalf("source = %q, want live", got)
	}
	if err := (&Paddock{}).SetSource("mock"); err == nil {
		t.Fatal("chose the sample in a release build")
	}
	if (nuiBackend{}).Platform().Sample {
		t.Fatal("the native UI is told the sample exists")
	}
}
