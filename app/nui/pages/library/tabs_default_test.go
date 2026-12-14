package library

import "testing"

// 官方扩展 is the first tab and the one the page opens on; a ?tab= link
// still lands on its tab.
func TestExtensionsDefaultsToOfficial(t *testing.T) {
	_, tt := extApp(t, "/library", nil)
	if !tt.HasText("Browser") || tt.HasText("Search skills and MCP servers") {
		t.Errorf("not on Official extensions: %q", tt.Texts())
	}
	order := []string{"Official extensions", "Skills", "MCP", "Installed"}
	last := -1
	for _, want := range order {
		at := -1
		for i, s := range tt.Texts() {
			if s == want {
				at = i
				break
			}
		}
		if at <= last {
			t.Errorf("tab %q out of order (at %d after %d)", want, at, last)
		}
		last = at
	}
	_, tt = extApp(t, "/library?tab=skill", nil)
	if !tt.HasText("Search skills and MCP servers") {
		t.Errorf("?tab=skill did not open Skills")
	}
}
