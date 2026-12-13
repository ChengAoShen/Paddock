package agentd

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The UI polls the session list and team status all the time; each poll
// used to read and parse the whole index.json (the Hub spent its time in
// GC). An unchanged index is now not read again, and a changed one is.
func TestIndexCachedUntilFileChanges(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads unreadable files")
	}
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for i := range 3 {
		if err := st.Save(Meta{ID: fmt.Sprintf("s%d", i), Status: StatusStopped, Created: now.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := st.Index()
	if err != nil || len(list) != 3 {
		t.Fatalf("Index = %d, %v", len(list), err)
	}
	list[0].Title = "changed by a caller" // the caller's own copy

	// An unchanged file is not read: made unreadable, the index still comes.
	p := filepath.Join(st.root, "index.json")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		list, err = st.Index()
		if err != nil || len(list) != 3 {
			t.Fatalf("unchanged index re-read: %d, %v", len(list), err)
		}
	}
	if list[0].Title != "" {
		t.Fatalf("a caller's change reached the cache: %q", list[0].Title)
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}

	// Another process (paddock run) replaces the index: it is read again.
	b, _ := json.Marshal([]Meta{{ID: "other", Status: StatusIdle, Created: now}})
	if err := writeAtomic(p, b); err != nil {
		t.Fatal(err)
	}
	list, err = st.Index()
	if err != nil || len(list) != 1 || list[0].ID != "other" {
		t.Fatalf("changed index not picked up: %+v, %v", list, err)
	}

	// The store's own writes show at once.
	if err := st.Save(Meta{ID: "s9", Status: StatusIdle, Created: now.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := st.Remove("other"); err != nil {
		t.Fatal(err)
	}
	list, err = st.Index()
	if err != nil || len(list) != 1 || list[0].ID != "s9" {
		t.Fatalf("after Save and Remove: %+v, %v", list, err)
	}

	// A deleted index is an empty one.
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if list, err = st.Index(); err != nil || len(list) != 0 {
		t.Fatalf("deleted index: %+v, %v", list, err)
	}
}

// BenchmarkStoreIndex lists an index of 300 sessions (about the size of a
// long-used Hub's) as the UI's polls do.
func BenchmarkStoreIndex(b *testing.B) {
	st, err := NewStore(b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	list := make([]Meta, 300)
	for i := range list {
		list[i] = Meta{ID: fmt.Sprintf("%012x", i), Agent: "claude", Dir: "/Users/someone/Projects/x/.paddock/worktrees/abc", Repo: "/Users/someone/Projects/x", Branch: "paddock/abc", Title: "a conversation title of some length", Status: StatusStopped, Created: now, Updated: now, History: []StatusMark{{T: now, S: StatusIdle}, {T: now, S: StatusStopped}}}
	}
	data, _ := json.MarshalIndent(list, "", "  ")
	if err := writeAtomic(filepath.Join(st.root, "index.json"), data); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	b.ReportAllocs()
	for b.Loop() {
		if l, err := st.Index(); err != nil || len(l) != 300 {
			b.Fatal(len(l), err)
		}
	}
}

// Another process may replace index.json right after the Store wrote it:
// the Store must not keep its own list cached as that file's contents.
func TestIndexCacheSeesReplaceRightAfterWrite(t *testing.T) {
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := st.Save(Meta{ID: "a", Status: StatusStopped, Created: now}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(st.root, "index.json")
	other, _ := json.Marshal([]Meta{{ID: "other", Status: StatusIdle, Created: now}})
	indexWritten = func() {
		if err := writeAtomic(p, other); err != nil {
			t.Error(err)
		}
	}
	defer func() { indexWritten = func() {} }()
	if err := st.Save(Meta{ID: "b", Status: StatusStopped, Created: now.Add(time.Second)}); err != nil {
		t.Fatal(err)
	}
	indexWritten = func() {}
	list, err := st.Index()
	if err != nil || len(list) != 1 || list[0].ID != "other" {
		t.Fatalf("index replaced after the Store's write not picked up: %+v, %v", list, err)
	}
}

// The Store's own write is cached: an unchanged index is not read after it.
func TestIndexCachedAfterOwnWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads unreadable files")
	}
	st, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Save(Meta{ID: "a", Status: StatusStopped, Created: time.Now()}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(st.root, "index.json")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(p, 0o600)
	if list, err := st.Index(); err != nil || len(list) != 1 {
		t.Fatalf("index re-read after the Store's own write: %d, %v", len(list), err)
	}
}
