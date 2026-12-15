package convfold

import "testing"

// A turn the person stopped ends with a quiet "Stopped" line; one that
// ended by itself has none.
func TestFoldStoppedTurn(t *testing.T) {
	f := newFolder()
	f.event("prompt", map[string]any{"text": "go"})
	f.event("turn_end", map[string]any{"stop_reason": "end_turn"})
	f.event("prompt", map[string]any{"text": "again"})
	f.event("turn_end", map[string]any{"stop_reason": "cancelled"})
	var notes []string
	for _, it := range f.c.items {
		if it.Note != nil {
			notes = append(notes, it.Note.Kind+": "+it.Note.Title)
		}
	}
	if len(notes) != 1 || notes[0] != "stopped: Stopped" {
		t.Fatalf("notes %q", notes)
	}
}
