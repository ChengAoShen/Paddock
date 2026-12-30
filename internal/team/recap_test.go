package team

import (
	"net/http"
	"testing"
	"time"

	"paddock/internal/store"
)

// An agent that is stuck leaves Needs you once its conversation was opened,
// on any device, and comes back when it says something new; what waits on an
// answer stays. The item says what the agent does, how far it is and what it
// asks, from words that are there.
func TestAttentionSeenAndRecap(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	if _, err := e.h.db.CreateTeam(store.Team{ID: "team1", Title: "Auth", Name: "Auth", Lead: "s_lead", Status: "active"}); err != nil {
		t.Fatal(err)
	}
	put := func(summary string) {
		t.Helper()
		if err := putLive(e.h, store.Session{ID: "s_b", Team: "team1", Kind: store.KindAgent, Name: "Backend", Status: "idle",
			TaskText: "## Task\n**Add** the handlers\nand tests", ReportStatus: "blocked", ReportSummary: summary, Updated: now}); err != nil {
			t.Fatal(err)
		}
	}
	item := func() *AttentionItem {
		for _, it := range e.h.Attention() {
			if it.SessionID == "s_b" {
				return &it
			}
		}
		return nil
	}
	see := func() {
		t.Helper()
		var ok map[string]bool
		e.post(t, "/v1/attention/seen", map[string]string{"session": "s_b"}, &ok)
	}
	put("Need the production key")
	e.h.recapPrompt("s_b", "", now.Add(-time.Minute))
	e.h.recapSaid("s_b", &store.Message{Content: []store.Block{{Type: "text", Text: "Reading."}, {Type: "tool_use", Name: "Bash"}, {Type: "text", Text: "The handlers are in; "}, {Type: "text", Text: "the store is left."}}})
	it := item()
	if it == nil || it.Doing != "Add the handlers" || it.Progress != "The handlers are in; the store is left." || it.Ask != "" {
		t.Fatalf("recap %+v", it)
	}
	if _, err := e.h.takeBrief(store.Session{ID: "s_b"}, Brief{Asked: "Add login handlers", Result: "Handlers done", Next: "Send the key"}); err != nil {
		t.Fatal(err)
	}
	if it = item(); it.Doing != "Add login handlers" || it.Progress != "Handlers done" || it.Ask != "Send the key" {
		t.Fatalf("with a brief: %+v", it)
	}
	see()
	if it = item(); it != nil {
		t.Fatalf("seen, still there: %+v", it)
	}
	put("Need the staging key too")
	if item() == nil {
		t.Fatal("something new does not bring it back")
	}
	see()
	if item() != nil {
		t.Fatal("seen again, still there")
	}
	if (AttentionItem{Kind: AttentionApproval}).mark != "" || e.h.seen(AttentionItem{SessionID: "s_b", Kind: AttentionApproval}) {
		t.Error("an approval goes by being looked at")
	}
	if code, _ := e.postStatus(t, "/v1/attention/seen", map[string]string{"session": "none"}); code != http.StatusOK {
		t.Errorf("a conversation with nothing: %d", code)
	}
}

func TestPlainLine(t *testing.T) {
	for in, want := range map[string]string{"": "", "```\n## Fix **it**\nmore": "more", "## Fix **it**": "Fix it", "| a | b |\n---\n- `go vet` passes": "go vet passes", "<system>\nhello": "hello"} {
		if got := plainLine(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
