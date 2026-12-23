package home

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The Bot's answer in no parts is Markdown, drawn: a table's cells, not
// its pipes.
func TestBotReplyIsMarkdown(t *testing.T) {
	st := &state{}
	tt := ui.NewTester(func(c *ui.Context) {
		secReply(c, st, "| Place | Food |\n|---|---|\n| Little Dom's | pasta |\n\n**Pick** one.")
	}, 420, 300)
	tt.Frame()
	tt.Frame()
	for _, s := range tt.Texts() {
		if strings.Contains(s, "|") || strings.Contains(s, "**") {
			t.Fatalf("raw Markdown shown: %q", tt.Texts())
		}
	}
	if !tt.HasText("Little Dom's") || !tt.HasText("pasta") {
		t.Fatalf("no table cells: %q", tt.Texts())
	}
}
