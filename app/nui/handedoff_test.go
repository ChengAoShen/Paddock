package nui_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// handedOffApp is the sample with a-docs (Codex) handed off to Claude
// Code; nid is the conversation that took it over.
func handedOffApp(t *testing.T, start string) (a *nui.App, m *sample.Mock, nid string) {
	t.Helper()
	nui.SetLang("en")
	m = sample.New(false)
	b := nui.NewSourceBackend(m, nui.Platform{Sample: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a = nui.New(b, nui.Options{Start: start, Sync: true})
	t.Cleanup(a.Close)
	nid, err := m.Handoff(context.Background(), "a-docs", client.HandoffInput{Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	return a, m, nid
}

// After a hand-off the board's columns show the conversation that goes
// on, once: the one handed off is its history, not a card beside it, and
// not counted as a conversation or as needing the person.
func TestHandedOffIsNoConversationOfItsOwn(t *testing.T) {
	a, _, nid := handedOffApp(t, "/board?view=columns")
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	if tt.HasText("Resume") || tt.HasText("Handed off to Claude Code") {
		t.Errorf("the handed-off conversation has a card: %q", tt.Texts())
	}
	if !tt.HasText("Document the pool's quota windows") {
		t.Fatalf("the conversation that took over has no card: %q", tt.Texts())
	}
	w := a.Workspace()
	for _, it := range a.Inbox() {
		if it.SessionID == "a-docs" {
			t.Errorf("the handed-off conversation is in the inbox: %+v", it)
		}
	}
	rows := client.RowsFromWorkspace(w, client.ConvFilter{}, "")
	if slices.ContainsFunc(rows, func(r client.ConversationRow) bool { return r.ID == "a-docs" }) ||
		!slices.ContainsFunc(rows, func(r client.ConversationRow) bool { return r.ID == nid }) {
		t.Errorf("conversation rows: %v", rowIDs(rows))
	}
	if len(rows) != len(w.Agents)-1 {
		t.Errorf("%d rows for %d sessions, one of them history", len(rows), len(w.Agents))
	}
}

func rowIDs(rows []client.ConversationRow) []string {
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids
}

// The conversation handed off reads as history: no composer, no Resume;
// one line says where the work went and opens it.
func TestHandedOffConversationOpensItsSuccessor(t *testing.T) {
	a, _, nid := handedOffApp(t, "/session/a-docs")
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	for _, s := range []string{"Resume", "Send a message", "Send"} {
		if tt.HasText(s) {
			t.Errorf("%q in a handed-off conversation: %q", s, tt.Texts())
		}
	}
	if err := tt.Click("Handed off to Claude Code: continue there"); err != nil {
		t.Fatalf("%v; %q", err, tt.Texts())
	}
	tt.Frame()
	if got := a.Router.Path(); got != "/session/"+nid {
		t.Errorf("path %q, want the successor %q", got, nid)
	}
}

// The conversation that took over opens the earlier one beside it, as a
// column: both are in view.
func TestHandedOverFromOpensBeside(t *testing.T) {
	a, _, nid := handedOffApp(t, "/session/a-docs")
	a.Router.Replace("/session/" + nid)
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	var line string
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Handed over from ") {
			line = s
		}
	}
	if line == "" {
		t.Fatalf("no line to the earlier conversation: %q", tt.Texts())
	}
	if err := tt.Click(line); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	if got := a.Router.Path(); got != "/session/a-docs" {
		t.Fatalf("path %q, want the earlier conversation", got)
	}
	if !nui.SessionColumns(a) || !tt.HasText("Handed off to Claude Code: continue there") {
		t.Fatalf("the earlier conversation did not open beside: %q", tt.Texts())
	}
}
