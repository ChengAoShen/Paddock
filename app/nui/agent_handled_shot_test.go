package nui_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// TestAgentHandledShots renders the approvals queue with only what agents
// handle left (「Agent 正在处理的审批」): NUI_SHOTS=<dir>.
func TestAgentHandledShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, lang := range []string{"zh", "en"} {
		t.Run(lang, func(t *testing.T) {
			a, b := newApp(t, "/board?view=columns")
			a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			m := mockOf(t, b)
			w, err := m.Workspace(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, ap := range w.Approvals {
				if ap.Kind != "mode" {
					ids = append(ids, ap.ID)
				}
			}
			_ = m.AnswerBatch(context.Background(), ids, "reject_once")
			if w, _ = m.Workspace(context.Background()); len(w.Routed) == 0 {
				t.Fatal("the sample has no request an agent handles")
			}
			tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{})
			tt.SetScale(2)
			tt.Frame()
			tt.Frame()
			tt.Frame()
			nuitest.SavePNG(t, filepath.Join(dir, "agent-handled-"+lang+".png"), tt.Image())
		})
	}
}

// A teammate's request its lead handles shows in the teammate's
// conversation as such, with Allow and Deny to step in: not "Answered".
func TestRoutedRequestInConversation(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/session/a-review")
	tt := ui.NewTester(a.View, 1440, 2400)
	for range 3 {
		tt.Frame()
	}
	if !tt.HasText("Coordinator is handling it") { // the lead, by its name
		t.Fatalf("no handling line in %q", tt.Texts())
	}
	if tt.HasText("Answered") {
		t.Fatal("a request the lead still handles reads as answered")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Allow"); !ok {
		t.Fatal("no Allow to step in")
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		tt.SetScale(2)
		tt.Frame()
		nuitest.SavePNG(t, filepath.Join(dir, "routed-in-conversation-en.png"), tt.Image())
	}
}
