package agentd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// Droid without a Factory account asks "Sign in to Factory" as a question
// with nothing to pick. Nobody can answer that from Paddock: the session
// says what the program needs and ends; nothing waits.
func TestSignInQuestionEnds(t *testing.T) {
	m := fakeWith(t, nil)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, meta.ID, StatusIdle)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "signin"}); err != nil {
		t.Fatal(err)
	}
	e := waitEvent(t, m, meta.ID, 0, EventError)
	var d struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(e.Data, &d)
	if !strings.Contains(d.Message, "asked to sign in") || !strings.Contains(d.Message, "Sign in to Factory") || !strings.Contains(d.Message, "its own account") {
		t.Errorf("error = %q", d.Message)
	}
	got := waitStatus(t, m, meta.ID, StatusError)
	if !strings.Contains(got.Error, "asked to sign in") {
		t.Errorf("status error = %q", got.Error)
	}
	if list := m.Approvals(); len(list) != 0 {
		t.Errorf("the question waits: %+v", list)
	}
}

func TestAsksSignIn(t *testing.T) {
	for text, want := range map[string]bool{
		"Sign in to Factory": true, "Please log in": true, "Login required": true,
		"Write hello.txt": false, "": false,
	} {
		if got := asksSignIn(text); got != want {
			t.Errorf("asksSignIn(%q) = %v", text, got)
		}
	}
}
