package agentd

import (
	"context"
	"io/fs"
	"path/filepath"
	"testing"
)

// folderBytes is how much the files under dir hold.
func folderBytes(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// A conversation's disk budget: a reply streamed in many pieces is not
// one write each. Twenty turns (a reply in 200 pieces, then a turn with
// a permission, a file written and read, a terminal, a plan) stay within
// a few writes of the session's log per turn, and the bytes of what the
// turns said.
func TestQuietConversation(t *testing.T) {
	m := newManager(t)
	ctx := context.Background()
	meta, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), AutoApprove: true, Prompt: &PromptRequest{Text: "hello"}})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventTurnEnd))
	home := filepath.Dir(m.store.root)
	b0, w0 := folderBytes(home), logWrites.Load()
	const turns = 20
	for i := 0; i < turns; i++ {
		text := "stream 200"
		if i%2 == 1 {
			text = "work"
		}
		if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: text}); err != nil {
			t.Fatal(err)
		}
		until(t, m, ch, "", isKind(EventTurnEnd))
	}
	m.store.Flush(meta.ID)
	writes, grew := logWrites.Load()-w0, folderBytes(home)-b0
	t.Logf("%d turns: %d writes to the log (%.1f a turn), %d bytes (%d a turn)", turns, writes, float64(writes)/turns, grew, grew/turns)
	// Each turn's prompt, statuses, permission and end are written at
	// once (about 8 a turn); a reply's pieces wait for one of them or for
	// the second's timer. One write per event would be over 100 a turn.
	if writes > 12*turns {
		t.Errorf("%d writes to the session's log in %d turns: over the budget of 12 a turn", writes, turns)
	}
	// 200 pieces of about 230 bytes each, every second turn
	if grew > 40<<10*turns {
		t.Errorf("%d bytes in %d turns: over the budget of 40 KB a turn", grew, turns)
	}
	// what the turns said is all in the log, in order
	evs, err := m.store.ReadEvents(meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	ends := 0
	for i, e := range evs {
		if i > 0 && e.Seq != evs[i-1].Seq+1 {
			t.Fatalf("seq %d after %d", e.Seq, evs[i-1].Seq)
		}
		if e.Kind == EventTurnEnd {
			ends++
		}
	}
	if ends != turns+1 {
		t.Errorf("%d turn ends in the log, want %d", ends, turns+1)
	}
}
