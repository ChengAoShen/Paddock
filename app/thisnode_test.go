package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The choice to run agents for a Hub is saved and read back, and only
// for that Hub does the node run (nodeWanted): any other source stops it
// first (thisNodeLeave), a phone never runs one.
func TestThisNodeSetting(t *testing.T) {
	dir := t.TempDir()
	st := &settingsStore{s: Settings{Source: "hub", Hub: "hub-a"}}
	st.load(dir)
	st.update(func(s *Settings) { s.Source, s.Hub, s.NodeOf = "hub", "hub-a", "hub-a" })
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil || !strings.Contains(string(b), `"node_of": "hub-a"`) {
		t.Fatalf("settings.json %s %v", b, err)
	}
	again := &settingsStore{}
	again.load(dir)
	if got := again.get(); got.NodeOf != "hub-a" || got.Hub != "hub-a" {
		t.Fatalf("read back %+v", got)
	}
	for _, tc := range []struct {
		kind, hub string
		phone     bool
		want      bool
	}{{"hub", "hub-a", false, true}, {"hub", "hub-b", false, false}, {"live", "hub-a", false, false}, {"mock", "hub-a", false, false}, {"hub", "hub-a", true, false}} {
		old := phoneOS
		phoneOS = tc.phone
		s := again.get()
		s.Hub = tc.hub
		if got := nodeWanted(tc.kind, s); got != tc.want {
			t.Errorf("%s %s phone=%v: runs %v, want %v", tc.kind, tc.hub, tc.phone, got, tc.want)
		}
		phoneOS = old
	}
	// Off: nothing saved for it.
	again.update(func(s *Settings) { s.NodeOf = "" })
	if b, _ := os.ReadFile(filepath.Join(dir, "settings.json")); strings.Contains(string(b), "node_of") {
		t.Fatalf("settings.json after off: %s", b)
	}
}
