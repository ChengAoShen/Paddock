package agentd

import (
	"context"
	"testing"
)

// Resume asked while the stopped turn is still ending takes effect when
// it ends: the queue goes on, it is not left paused.
func TestResumeWhileStoppedTurnEnds(t *testing.T) {
	m := newSteerManager(t)
	ctx := context.Background()
	meta, ch := working(t, m, "fake")
	if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: "next"}); err != nil {
		t.Fatal(err)
	}
	if err := m.StopTurn(ctx, meta.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.ResumeQueue(ctx, meta.ID); err != nil { // before the turn's end
		t.Fatal(err)
	}
	until(t, m, ch, "", promptEvent("next"))
	if got, _ := m.Session(meta.ID); got.QueuePaused {
		t.Error("still paused after Resume")
	}
}
