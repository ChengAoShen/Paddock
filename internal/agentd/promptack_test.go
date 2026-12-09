package agentd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The answer to a message says which it was and what became of it: sent
// to an idle agent, queued behind a running turn, not taken twice when
// sent again with the same id, refused with an error.
func TestPromptAck(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventReady))
	srv := httptest.NewServer(m.Handler())
	defer srv.Close()
	post := func(req PromptRequest) (int, PromptAck, string) {
		b, _ := json.Marshal(req)
		resp, err := http.Post(srv.URL+"/v1/sessions/"+meta.ID+"/prompt", "application/json", bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var raw bytes.Buffer
		raw.ReadFrom(resp.Body)
		var ack PromptAck
		_ = json.Unmarshal(raw.Bytes(), &ack)
		return resp.StatusCode, ack, raw.String()
	}
	code, ack, body := post(PromptRequest{Text: "wait", ID: "c1"}) // runs until stopped
	if code != 200 || !ack.OK || ack.ID != "c1" || ack.State != PromptSent {
		t.Fatalf("first: %d %s", code, body)
	}
	until(t, m, ch, "", isKind(EventPrompt))
	code, ack, body = post(PromptRequest{Text: "second", ID: "c2"})
	if code != 200 || ack.ID != "c2" || ack.State != PromptQueued {
		t.Fatalf("behind a running turn: %d %s", code, body)
	}
	code, ack, body = post(PromptRequest{Text: "second", ID: "c2"})
	if code != 200 || ack.State != PromptDuplicate {
		t.Fatalf("sent again: %d %s", code, body)
	}
	if q := m.get(meta.ID).Meta().Queue; len(q) != 1 || q[0].ID != "c2" {
		t.Fatalf("queue %+v, want c2 once", q)
	}
	code, _, body = post(PromptRequest{Text: "  ", ID: "c3"})
	if code < 400 || !strings.Contains(body, "empty prompt") {
		t.Fatalf("refused: %d %s", code, body)
	}
	code, ack, body = post(PromptRequest{Text: "third", ID: "c3"}) // a refused id can be tried again
	if code != 200 || ack.State != PromptQueued {
		t.Fatalf("after a refusal: %d %s", code, body)
	}
	code, ack, _ = post(PromptRequest{Text: "fourth"})
	if code != 200 || ack.ID == "" || ack.State != PromptQueued {
		t.Fatalf("no id given: %+v", ack)
	}
	if code, _, _ = post(PromptRequest{Text: "x", ID: "../bad"}); code < 400 {
		t.Fatalf("a bad id was taken")
	}
	// The prompt event carries the client's id.
	if err := m.StopTurn(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	// The stopped turn pauses the queue when it ends: a resume before that
	// finds nothing paused and the queue then waits for ever (a slow CI
	// runner got there first).
	for end := time.Now().Add(15 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if mt, _ := m.Session(meta.ID); mt.QueuePaused {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the stop did not pause the queue")
		}
	}
	if err := m.ResumeQueue(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	var saw bool
	until(t, m, ch, "", func(e Event) bool {
		if e.Kind == EventPrompt && strings.Contains(string(e.Data), `"id":"c2"`) {
			saw = true
		}
		return saw
	})
}

// A permission request the agent sends after the turn was stopped (it was
// already on its way) is answered cancelled at once: the turn ends. It
// used to wait for a person, and the stopped session stayed "waiting".
func TestPermissionAfterStopIsCancelled(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, meta.ID, StatusIdle)
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "latewait"}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, meta.ID, StatusRunning)
	if err := m.StopTurn(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, meta.ID, StatusIdle)
	if n := len(m.Approvals()); n != 0 {
		t.Fatalf("%d approvals left waiting after the stop", n)
	}
}
