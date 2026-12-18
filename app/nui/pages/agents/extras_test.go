package agents

import (
	"reflect"
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// The extra fields become the defaults for the programs that take them,
// are left out for the ones that do not, and read back as written.
func TestDraftApplyExtras(t *testing.T) {
	nui.SetLang("en")
	claude := client.AgentCaps{OutputStyle: true, Tools: true, HooksOff: true}
	d := newDraft(client.AgentDefault{}, claude)
	// A rule still in its box is not one yet (Add makes it one): not saved.
	d.style, d.allow, d.allowIn, d.deny, d.hooksOff = "Concise", []string{"WebSearch", "Bash(git diff:*)"}, "Read", []string{"Edit"}, true
	got, err := d.apply(client.AgentDefault{}, claude, false, false)
	if err != nil || got.OutputStyle != "Concise" || !reflect.DeepEqual(got.AllowedTools, []string{"WebSearch", "Bash(git diff:*)"}) ||
		!reflect.DeepEqual(got.DisallowedTools, []string{"Edit"}) || !got.HooksOff {
		t.Fatalf("claude = %+v %v", got, err)
	}
	if back := newDraft(got, claude); back.style != "Concise" || !back.hooksOff || len(back.allow) != 2 {
		t.Fatalf("read back = %+v", back)
	}
	// A style of the user's own.
	d.style, d.styleText = styleCustom, " my-style "
	if got, err = d.apply(client.AgentDefault{}, claude, false, false); err != nil || got.OutputStyle != "my-style" {
		t.Fatalf("custom style = %q %v", got.OutputStyle, err)
	}
	if back := newDraft(got, claude); back.style != styleCustom || back.styleText != "my-style" {
		t.Fatalf("custom style read back = %+v", back)
	}
	// A program without the fields keeps none of them.
	if got, _ = d.apply(client.AgentDefault{OutputStyle: "x", HooksOff: true}, client.AgentCaps{}, false, false); got.OutputStyle != "" || got.HooksOff || got.AllowedTools != nil {
		t.Fatalf("no caps = %+v", got)
	}

	codex := client.AgentCaps{NetworkAccess: true, ApprovalsReviewer: true}
	d = newDraft(client.AgentDefault{}, codex)
	d.network, d.reviewer = "off", "auto_review"
	got, err = d.apply(client.AgentDefault{}, codex, false, false)
	if err != nil || got.NetworkAccess == nil || *got.NetworkAccess || got.ApprovalsReviewer != "auto_review" {
		t.Fatalf("codex = %+v %v", got, err)
	}
	if back := newDraft(got, codex); back.network != "off" || back.reviewer != "auto_review" {
		t.Fatalf("codex read back = %+v", back)
	}

	copilot := client.AgentCaps{Tools: true, Sandbox: true, MaxAICredits: true}
	d = newDraft(client.AgentDefault{}, copilot)
	d.sandbox, d.credits = true, "2.5"
	if got, err = d.apply(client.AgentDefault{}, copilot, false, false); err != nil || !got.Sandbox || got.MaxAICredits != 2.5 {
		t.Fatalf("copilot = %+v %v", got, err)
	}
	d.credits = "lots"
	if _, err = d.apply(client.AgentDefault{}, copilot, false, false); err == nil {
		t.Error("a bad credit limit was taken")
	}
}
