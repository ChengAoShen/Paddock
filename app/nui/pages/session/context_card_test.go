package session

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

func TestContextCardToggle(t *testing.T) {
	nui.SetLang("en")
	d := &client.SessionDetail{
		Agent: client.Agent{TokensIn: 100, TokensCached: 74, TokensOut: 25, ContextUsed: 62, ContextSize: 100},
		Items: []client.Item{
			{Kind: "user", Text: "Check the logs"},
			{Kind: "tool", Tool: &client.ToolCall{Output: strings.Repeat("Routine log entry. ", 20)}},
		},
	}
	tt := ui.NewTester(func(c *ui.Context) { contextCard(c, d) }, 340, 420)
	tt.Frame()
	summary := "Context 62% · Cache hit 74%"
	if !tt.HasText(summary) || tt.HasText("Fresh input") {
		t.Fatalf("unexpected collapsed card: %q", tt.Texts())
	}
	if err := tt.Click("Context & cache"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, label := range []string{"Context window", "74%", "Fresh input", "26", "Tools", "Replies", "Prompts", "Thinking", "Compacting can free room."} {
		if !tt.HasText(label) {
			t.Errorf("missing %q in expanded card: %q", label, tt.Texts())
		}
	}
	if err := tt.Click("Context & cache"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(summary) || tt.HasText("Fresh input") {
		t.Fatalf("card did not collapse: %q", tt.Texts())
	}
	d = &client.SessionDetail{}
	tt.Frame()
	if tt.HasText(summary) || tt.HasText("Context & cache") {
		t.Fatalf("empty detail rendered a card: %q", tt.Texts())
	}
}

func TestChangesShowsContextCard(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1600, 900)
	tt.Frame()
	openChanges(a, t, tt)
	if _, ok := tt.Find("Context & cache"); !ok {
		t.Fatalf("missing context card in Changes: %q", tt.Texts())
	}
}
