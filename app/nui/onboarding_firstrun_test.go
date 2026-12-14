package nui_test

import (
	"strings"
	"testing"
)

// On this machine the welcome ends with "Start your first task": Start
// makes the task (the project and program already chosen, the prompt
// typed) and opens its conversation.
func TestOnboardingFirstTaskStarts(t *testing.T) {
	a, _, tt := onboardingApp(t)
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	for _, s := range []string{"Start your first task", "Agent program", "Project", "Prompt", "Skip"} {
		if !tt.HasText(s) {
			t.Fatalf("no %q: %q", s, tt.Texts())
		}
	}
	before := len(a.Workspace().Tasks)
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		tt.Frame()
	}
	if p := a.Router.Path(); !strings.HasPrefix(p, "/session/") || p == "/session/" {
		t.Fatalf("went to %q, want the new conversation", p)
	}
	if !a.Settings().Onboarded {
		t.Fatal("not onboarded")
	}
	if n := len(a.Workspace().Tasks); n != before+1 {
		t.Fatalf("tasks %d → %d", before, n)
	}
}

// The sample, and joining a network, have no first-task step: they end
// as they did.
func TestOnboardingSampleHasNoFirstTask(t *testing.T) {
	a, _, tt := onboardingApp(t)
	if err := tt.Click("Look around a sample workspace first"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		tt.Frame()
	}
	if tt.HasText("Start your first task") || a.Router.Path() != "/board" {
		t.Fatalf("path %q: %q", a.Router.Path(), tt.Texts())
	}
}
