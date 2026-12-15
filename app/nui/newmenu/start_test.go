package newmenu

import (
	"context"
	"testing"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// emptyAdd is a Hub whose AddAgent answers with no id and no error.
type emptyAdd struct{ *sample.Mock }

func (emptyAdd) AddAgent(context.Context, string, client.AddAgentInput) (string, error) {
	return "", nil
}

// An agent added with no id answered is an error, not a conversation to
// open at "/session/".
func TestAddUnderEmptyIDIsError(t *testing.T) {
	nui.SetLang("en")
	b := nui.NewSourceBackend(emptyAdd{sample.New(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/settings", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	called := false
	var gotErr error
	AddUnder(a, "a-backend", client.Member{Program: "codex"}, "write tests", func(id string, err error) {
		called, gotErr = true, err
		if id != "" {
			t.Errorf("id %q", id)
		}
	})
	if !called || gotErr == nil {
		t.Fatalf("called %v err %v", called, gotErr)
	}

	// The menu's form keeps it as an error and goes nowhere.
	s := &Menu{open: true}
	s.done(&nui.Page{App: a, Router: a.Router}, "", gotErr)
	if s.err == "" || !s.open || a.Router.Path() != "/settings" {
		t.Fatalf("err %q open %v path %q", s.err, s.open, a.Router.Path())
	}
}

// noLead is a Hub whose CreateTask answers with a task and no lead.
type noLead struct{ *sample.Mock }

func (noLead) CreateTask(context.Context, client.NewTask) (*client.Task, error) {
	return &client.Task{ID: "t-x"}, nil
}

// A conversation started with no lead answered is an error (the
// overview's line keeps what was typed), not a silent nothing or a jump
// to "/session/".
func TestStartConversationNoLeadIsError(t *testing.T) {
	nui.SetLang("en")
	b := nui.NewSourceBackend(noLead{sample.New(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/home", Sync: true})
	t.Cleanup(func() { a.Close(); b.Close() })
	called := false
	var gotErr error
	StartConversation(a, DefaultProject(a.Workspace()), "", "hi", func(id string, err error) {
		called, gotErr = true, err
	})
	if !called || gotErr == nil {
		t.Fatalf("called %v err %v", called, gotErr)
	}
}

// With no program given, a new agent gets Claude Code when installed,
// not whichever program the Hub lists first.
func TestDefaultMemberPrefersClaude(t *testing.T) {
	w := &client.Workspace{Programs: []client.Program{
		{ID: "antigravity", Name: "Antigravity CLI", Installed: true},
		{ID: "claude", Name: "Claude Code", Installed: true},
		{ID: "codex", Name: "Codex", Installed: true},
	}}
	if got := DefaultMember(w, "").Program; got != "claude" {
		t.Fatalf("DefaultMember(\"\") = %q", got)
	}
	if got := DefaultMember(w, "codex").Program; got != "codex" {
		t.Fatalf("DefaultMember(codex) = %q", got)
	}
}
