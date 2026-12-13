package main

import (
	"os"
	"path/filepath"
	"testing"

	"paddock/app/nui"
	"paddock/app/nui/kit/grid"
)

// An older build drops the keys it does not know when it saves
// settings.json, or writes its own version 1 sidebar there (U2 review).
// This build takes its version 2 sidebar and its Overview grid back from
// layout.json on the next launch.
func TestDowngradeSaveKeepsV2Layout(t *testing.T) {
	dir := t.TempDir()
	v2 := `{"v":2,"desktop":{"work":["board","home"],"res":["quotas"]}}`
	ov := &nui.OverviewLayout{Desk: []grid.Placement{{ID: "w1", Kind: "bot", W: 2, H: 2}}}
	st := &settingsStore{}
	st.load(dir)
	st.update(func(s *Settings) { s.NavLayout, s.Overview = v2, ov })

	// the older build's save: its own sidebar, no Overview grid
	old := `{"source":"live","theme":"system","nav_layout":"{\"v\":1,\"desktop\":{\"pinned\":[\"home\"],\"more\":[]}}"}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	again := &settingsStore{}
	again.load(dir)
	got := again.get()
	if got.NavLayout != v2 {
		t.Fatalf("sidebar after a downgrade's save: %s", got.NavLayout)
	}
	if got.Overview == nil || len(got.Overview.Desk) != 1 || got.Overview.Desk[0].Kind != "bot" {
		t.Fatalf("overview after a downgrade's save: %+v", got.Overview)
	}

	// what this build changes itself stands: resetting the sidebar stays reset
	again.update(func(s *Settings) { s.NavLayout = "" })
	third := &settingsStore{}
	third.load(dir)
	if third.get().NavLayout != "" {
		t.Fatalf("a reset sidebar came back: %s", third.get().NavLayout)
	}
}
