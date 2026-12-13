package claudebridge

import (
	"testing"

	"paddock/internal/translate"
)

func TestClientWorkDirKeepsFirstDirectory(t *testing.T) {
	first, later := t.TempDir(), t.TempDir()
	req := translate.MsgRequest{Messages: []translate.Message{
		{Role: "system", Content: text("Primary working directory: " + first + "\nWorking directory: " + later)},
		{Role: "system", Content: text("# Environment update\nPrimary working directory: " + later + " (was " + first + ")")},
	}}
	if got := clientWorkDir(req); got != first {
		t.Fatalf("working directory = %q, want %q", got, first)
	}
}
