package checkout

import (
	"context"
	"os"
	"paddock/internal/team"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
)

func hexName(c byte) string { return strings.Repeat(string(c), 64) }

// The attachment cleanup removes what nothing names once it is a week old,
// keeps what an event log or a message names, and the cap takes the
// oldest unnamed ones first.
func TestCleanAttachments(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.h.Options().Home, "attachments")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	put := func(name string, size int, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
		return p
	}
	loose := put(hexName('a')+".png", 10, 8*24*time.Hour)
	young := put(hexName('b')+".png", 10, time.Hour)
	inLog := put(hexName('c')+".png", 10, 30*24*time.Hour)
	stray := put("notes.txt", 10, 30*24*time.Hour) // not named as an attachment: never touched
	sdir := filepath.Join(e.h.Options().Home, "sessions", "s1")
	os.MkdirAll(sdir, 0o700)
	os.WriteFile(filepath.Join(sdir, "events.jsonl"), []byte(`{"hash":"`+hexName('c')+`"}`+"\n"), 0o600)

	n, _ := e.co.cleanAttachments(now, team.ReclaimSettings{})
	if n != 1 {
		t.Fatalf("removed %d, want 1", n)
	}
	for p, want := range map[string]bool{loose: false, young: true, inLog: true, stray: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Errorf("%s exists %v, want %v", filepath.Base(p), err == nil, want)
		}
	}
	// the cap: 1 MB total allowed, the files are bigger
	big1 := put(hexName('d')+".png", 700<<10, 3*24*time.Hour)
	big2 := put(hexName('e')+".png", 700<<10, 2*24*time.Hour)
	one := 1
	e.co.cleanAttachments(now, team.ReclaimSettings{AttachmentsMaxMB: &one})
	if _, err := os.Stat(big1); err == nil {
		t.Error("the oldest unnamed file stayed over the cap")
	}
	if _, err := os.Stat(big2); err != nil {
		t.Error("the cap took one too many")
	}
}

// An archived conversation no agent runs is purged past LogKeepDays, with
// its folder; a conversation that is not archived is never taken.
func TestCleanConversationLogs(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	archived, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	kept, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.h.Flush()
	if _, err := e.h.Store().Session(archived.ID); err != nil {
		e.h.EnsureRow(archived.ID)
	}
	if _, err := e.h.Store().Session(kept.ID); err != nil {
		e.h.EnsureRow(kept.ID)
	}
	if err := e.m.Stop(ctx, archived.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.h.Store().SetArchived([]string{archived.ID}, true); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(100 * 24 * time.Hour)
	n, _ := e.co.cleanConversationLogs(ctx, later, team.ReclaimSettings{})
	if n != 1 {
		t.Fatalf("purged %d, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(e.h.Options().Home, "sessions", archived.ID)); err == nil {
		t.Error("the purged conversation's folder is still there")
	}
	if _, err := os.Stat(filepath.Join(e.h.Options().Home, "sessions", kept.ID)); err != nil {
		t.Errorf("a conversation that is not archived lost its folder: %v", err)
	}
}

// Over the cap, past the archived ones, the oldest finished conversation
// goes (its sealed log weighs what it weighs on disk); one an agent runs
// stays whatever its size.
func TestCleanConversationLogsCapTakesFinished(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	done, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	running, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	e.h.Flush()
	for _, id := range []string{done.ID, running.ID} {
		if _, err := e.h.Store().Session(id); err != nil {
			e.h.EnsureRow(id)
		}
	}
	if err := e.m.Stop(ctx, done.ID); err != nil {
		t.Fatal(err)
	}
	home := e.h.Options().Home
	for _, id := range []string{done.ID, running.ID} {
		if err := os.WriteFile(filepath.Join(home, "sessions", id, "events.jsonl.zst"), make([]byte, 2<<20), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	one := 1
	n, freed := e.co.cleanConversationLogs(ctx, time.Now().Add(2*time.Hour), team.ReclaimSettings{LogMaxMB: &one})
	if n != 1 || freed < 2<<20 {
		t.Fatalf("purged %d (%d bytes), want the finished one", n, freed)
	}
	if _, err := os.Stat(filepath.Join(home, "sessions", done.ID)); err == nil {
		t.Error("the finished conversation stayed over the cap")
	}
	if _, err := os.Stat(filepath.Join(home, "sessions", running.ID)); err != nil {
		t.Errorf("the cap took a conversation an agent runs: %v", err)
	}
	if _, err := e.h.Store().Session(done.ID); err == nil {
		t.Error("the purged conversation's row is still in the database")
	}
}

// A hash named only in a sealed log (its compressed archive) keeps its
// attachment.
func TestNamedInSealedLog(t *testing.T) {
	sessions := t.TempDir()
	st, err := agentd.NewStore(sessions)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte(`{"hash":"` + hexName('f') + `"}`)
	st.Append("s1", agentd.Event{Seq: 1, Session: "s1", Kind: agentd.EventPrompt, Data: data})
	st.Save(agentd.Meta{ID: "s1", Status: agentd.StatusStopped})
	res, err := st.SealIdle(time.Now().Add(2*time.Hour), agentd.SealOptions{Floor: 1}, nil)
	if err != nil || res.Sessions != 1 {
		t.Fatalf("seal: %+v %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(sessions, "s1", "events.jsonl")); err == nil {
		t.Fatal("the tail is still there: the hash is not only in the archive")
	}
	named := map[string]bool{}
	if err := namedInLogs(sessions, named); err != nil {
		t.Fatal(err)
	}
	if !named[hexName('f')] {
		t.Fatal("a hash in the archive was not found")
	}
}
