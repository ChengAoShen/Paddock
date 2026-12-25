package nui

import "testing"

func TestCtrlText(t *testing.T) {
	for in, want := range map[string]string{
		"Zoom out (⌘−)":                 "Zoom out (Ctrl+−)",
		"Side chat · ⌘⇧B":               "Side chat · Ctrl+Shift+B",
		"Drag to pan · ⌘ + wheel":       "Drag to pan · Ctrl + wheel",
		"A column of its own · ⌘-click": "A column of its own · Ctrl-click",
		"⏎ allow · ⌘⏎ always allow":     "Enter allow · Ctrl+Enter always allow",
		"Previous match (⇧⏎)":           "Previous match (Shift+Enter)",
		"no keys":                       "no keys",
	} {
		if got := ctrlText(in); got != want {
			t.Errorf("ctrlText(%q) = %q, want %q", in, got, want)
		}
	}
}
