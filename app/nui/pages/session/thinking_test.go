package session

import (
	"testing"
	"time"

	"paddock/app/client"
)

// The message sent stays shown until the conversation has it; the
// thinking line shows while the turn runs and nothing of it shows yet.
func TestSentStaysAndThinking(t *testing.T) {
	items := []client.Item{{ID: "u1", Kind: "user", Text: "hi"}, {ID: "a1", Kind: "agent", Text: "hello"}}
	m := &sentMsg{text: "next", users: userItems(items)}
	if sentArrived(items, m) {
		t.Fatal("arrived before the Hub took it")
	}
	m.delivered, m.at = true, time.Now()
	if sentArrived(items, m) {
		t.Fatal("arrived before the conversation had it")
	}
	items = append(items, client.Item{ID: "u2", Kind: "user", Text: "next", Time: time.Now()})
	if !sentArrived(items, m) {
		t.Fatal("not arrived once the conversation has it")
	}
	st := &state{}
	d := &client.SessionDetail{Busy: true, Items: items}
	if !thinkingNow(d, st) {
		t.Error("no thinking line after the person's message")
	}
	d.Items = append(d.Items, client.Item{ID: "a2", Kind: "agent", Text: "ok"})
	if thinkingNow(d, st) {
		t.Error("thinking line under a reply being written")
	}
	d.Items = append(d.Items, client.Item{ID: "t1", Kind: "tool", Tool: &client.ToolCall{Status: "completed"}})
	if !thinkingNow(d, st) {
		t.Error("no thinking line after a finished step")
	}
	d.Busy = false
	if thinkingNow(d, st) {
		t.Error("thinking line while idle")
	}
}

// A message the Hub queued shows in the queue only: not as "Sending…"
// under the conversation too.
func TestSentGoesWhenQueued(t *testing.T) {
	m := &sentMsg{text: "then this"}
	q := []client.QueuedPrompt{{ID: "q1", Text: "then this", Time: time.Now()}}
	if sentQueued(q, m) {
		t.Fatal("queued before the Hub took it")
	}
	m.delivered, m.at = true, time.Now()
	if !sentQueued(q, m) {
		t.Fatal("still sending with its line in the queue")
	}
	if sentQueued([]client.QueuedPrompt{{ID: "q0", Text: "another", Time: time.Now()}}, m) {
		t.Fatal("another queued message took it for its own")
	}
	if sentQueued([]client.QueuedPrompt{{ID: "q0", Text: "then this", Time: time.Now().Add(-time.Hour)}}, m) {
		t.Fatal("an old queued message of the same words took it for its own")
	}
}
