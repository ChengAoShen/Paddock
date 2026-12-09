package client

import "testing"

// A machine is named to the pages as the device list shows it; the Hub
// gets its nodes by their own names and itself as none.
func TestNodeNameFromShownName(t *testing.T) {
	l := &Live{name: "hubhost"}
	l.seen = &Workspace{Devices: []Device{
		{ID: "node:local", Name: "ChengAo's Mac Mini", Kind: "hub"},
		{ID: "node:mbp", Name: "My laptop", Kind: "node"},
		{ID: "phone:1", Name: "My laptop", Kind: "phone"},
	}}
	for in, want := range map[string]string{
		"ChengAo's Mac Mini": "",    // the Hub's label: was sent as a node and refused
		"node:local":         "",    // its id
		"My laptop":          "mbp", // a node's label: the Hub knows "mbp"
		"mbp":                "mbp", // already the node's own name
		"hubhost":            "",
		"elsewhere":          "elsewhere",
	} {
		if got := l.nodeName(in); got != want {
			t.Errorf("nodeName(%q) = %q, want %q", in, got, want)
		}
	}
}
