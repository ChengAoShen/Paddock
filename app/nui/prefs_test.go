package nui_test

import (
	"encoding/json"
	"testing"

	"paddock/app/client/sample"
	"paddock/app/nui"
)

// Preferences outlive the App, and the sidebar's share the blob with them.
func TestPrefsPersist(t *testing.T) {
	b := &memState{SourceBackend: nui.NewSourceBackend(sample.New(false), nui.Platform{Sample: true, ShellVersion: "test"})}
	defer b.Close()
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	a.SavePref("x", map[string]int{"w": 320})
	a.ToggleNav()
	a.SavePref("y", "keep")
	a.Close()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b.b, &m); err != nil || m["x"] == nil || m["y"] == nil {
		t.Fatalf("blob %s: %v", b.b, err)
	}
	a2 := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	defer a2.Close()
	var x map[string]int
	if !a2.LoadPref("x", &x) || x["w"] != 320 {
		t.Errorf("x = %v", x)
	}
	var y string
	if !a2.LoadPref("y", &y) || y != "keep" {
		t.Errorf("y = %q", y)
	}
}
