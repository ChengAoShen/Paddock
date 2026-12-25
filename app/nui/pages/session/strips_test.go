package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// refusing is the sample whose Prompt fails while fail is set.
type refusing struct {
	*sample.Mock
	fail  *bool
	tries *int
}

func (r refusing) Prompt(ctx context.Context, id string, in client.PromptInput) error {
	*r.tries++
	if *r.fail {
		return errors.New("the Hub is not reachable")
	}
	return r.Mock.Prompt(ctx, id, in)
}

// A message that did not go stays in the conversation as not sent, with
// why and Retry; sent again, it goes.
func TestNotSentRetry(t *testing.T) {
	fail, tries := true, 0
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source { return refusing{m, &fail, &tries} }, "/session/a-backend", false)
	tt := window(t, a.View, 1440, 900)
	tt.Frame()
	if err := tt.Click("Send a message"); err != nil {
		t.Fatal(err)
	}
	tt.Type("hello there")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Not sent: the Hub is not reachable") || !tt.HasText("hello there") {
		t.Fatalf("no not-sent message: %q", tt.Texts())
	}
	fail = false
	if err := tt.Click("Retry"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if tries != 2 || tt.HasText("Not sent") || pageStateOf(a).states["a-backend"].comp.sent.Peek() != nil {
		t.Fatalf("after Retry: %d tries, %q", tries, tt.Texts())
	}
}

// The working line says for how long the turn runs and what it does now,
// or why it waits and for how long.
func TestWorkText(t *testing.T) {
	nui.SetLang("en")
	now := time.Now()
	items := []client.Item{
		{Kind: "user", Time: now.Add(-72 * time.Second), Text: "run the tests"},
		{Kind: "tool", Tool: &client.ToolCall{Kind: "execute", Status: "in_progress", Title: "cd /w && go test ./..."}},
	}
	if got := workText("/w", "", items, now); got != "Working for 1 min 12 s · Running go test ./..." {
		t.Errorf("workText = %q", got)
	}
	items = append(items, client.Item{Kind: "notice", Time: now.Add(-3 * time.Second),
		Note: &client.Note{Kind: "notice", Title: "Retrying the request", Detail: "attempt 2 of 10 · in 15s · rate limited"}})
	if got := workText("/w", "", items, now); got != "Working for 1 min 12 s · rate limited · retrying in 12 s (2/10)" {
		t.Errorf("retrying: %q", got)
	}
	if got := workText("", "", nil, now); got != "Working…" {
		t.Errorf("no turn: %q", got)
	}
	if got := spanText(4*time.Minute + 3*time.Second); got != "4 min 3 s" {
		t.Errorf("spanText = %q", got)
	}
	if got := spanText(42 * time.Minute); got != "42 min" {
		t.Errorf("spanText = %q", got)
	}
}
