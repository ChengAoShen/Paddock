//go:build !ios && !android

package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

func keptTestWorkspace() *client.Workspace {
	return &client.Workspace{Source: "hub", Hub: client.HubInfo{Name: "Studio Mac", Online: true},
		Updated:  time.Date(2026, 12, 14, 9, 30, 0, 0, time.UTC),
		Projects: []client.Project{{ID: "p:/src/paddock", Name: "paddock", Path: "/src/paddock"}},
		Tasks:    []client.Task{{ID: "s1", ProjectID: "p:/src/paddock", Title: "Phone opens at once"}},
		RouteLog: []client.RouteEntry{{}}, Flow: &client.Flow{Now: time.Now()}}
}

// The kept workspace is this user's only, in the cache folder, named by a
// hash (not the Hub's id); it holds what the pages show, not the routing
// log; another Hub's is not taken for it; forgetting the Hub deletes it,
// and a read still under way does not write it again.
func TestWorkspaceCacheFile(t *testing.T) {
	old := wsCacheDir
	wsCacheDir = t.TempDir()
	t.Cleanup(func() { wsCacheDir = old })
	const id = "hub-files-test"
	saveWorkspaceCache(id, keptTestWorkspace())
	f := wsCacheFile(id)
	st, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 || !strings.HasPrefix(f, wsCacheDir) || strings.Contains(f, id) {
		t.Fatalf("file %s, mode %v", f, st.Mode().Perm())
	}
	w := loadWorkspaceCache(id)
	if w == nil || !w.Cached || len(w.Tasks) != 1 || w.RouteLog != nil || w.Flow != nil {
		t.Fatalf("loaded %+v", w)
	}
	if loadWorkspaceCache("another-hub") != nil {
		t.Fatal("another Hub's kept workspace was given")
	}
	// Not written again within wsCacheEvery, nor a cached one at all.
	before, _ := os.ReadFile(f)
	next := keptTestWorkspace()
	next.Tasks = nil
	saveWorkspaceCache(id, next)
	if after, _ := os.ReadFile(f); string(after) != string(before) {
		t.Fatal("written again within wsCacheEvery")
	}
	dropWorkspaceCache(id)
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatal("forgetting the Hub left its workspace")
	}
	wsCacheMu.Lock()
	delete(wsCacheSaved, id)
	wsCacheMu.Unlock()
	saveWorkspaceCache(id, keptTestWorkspace())
	if _, err := os.Stat(f); !os.IsNotExist(err) {
		t.Fatal("a read after the Hub was forgotten wrote it again")
	}
}

// A phone opening on its paired Hub shows the workspace it kept at once,
// marked as updating, without waiting for the Hub; and it stays shown, not
// an empty workspace, while the Hub does not answer.
func TestColdStartShowsKeptWorkspace(t *testing.T) {
	appTestHome(t)
	phoneOS = true // appTestHome puts it back
	oldDir, oldLink := wsCacheDir, link.dir
	wsCacheDir = t.TempDir()
	dir, err := os.MkdirTemp("", "paddock-wscache-") // not removed: the source's last dials may still read it
	if err != nil {
		t.Fatal(err)
	}
	link.dir = dir
	t.Cleanup(func() { wsCacheDir, link.dir = oldDir, oldLink })
	const id = "hub-cold-start-test" // paired with no Hub this test can reach
	saveWorkspaceCache(id, keptTestWorkspace())

	oldSettings := settings.get()
	// Cleanups run last first: back to the sample while the language is
	// still set (unset, it asks the system, which needs the app's loop),
	// then the settings as they were.
	t.Cleanup(func() { settings.update(func(s *Settings) { *s = oldSettings }) })
	t.Cleanup(func() { settings.update(func(s *Settings) { s.Source = "mock" }); data.use("mock") })
	settings.update(func(s *Settings) { s.Source, s.Hub, s.Language = "hub", id, "en" })

	start := time.Now()
	data.use("hub")
	if d := time.Since(start); d > time.Second {
		t.Fatalf("opening waited %v for the Hub", d)
	}
	w := (nuiBackend{}).CachedWorkspace()
	if w == nil || !w.Cached || len(w.Tasks) != 1 {
		t.Fatalf("the kept workspace was not shown at once: %+v", w)
	}
	a := nui.New(nuiBackend{}, nui.Options{Start: "/board"})
	t.Cleanup(a.Close)
	queue := make(chan func(), 1024)
	a.Attach(func(fn func()) { queue <- fn })
	for len(queue) > 0 {
		(<-queue)()
	}
	if got := a.Workspace(); got == nil || len(got.Tasks) != 1 {
		t.Fatalf("the first frame has no workspace: %+v", got)
	}

	// The Hub does not answer: what was kept stays, marked offline.
	deadline := time.Now().Add(5 * time.Second)
	for {
		w := data.cached()
		if w != nil && !w.Hub.Online {
			if len(w.Tasks) != 1 {
				t.Fatalf("the Hub not answering emptied the workspace: %+v", w.Tasks)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no read of the Hub came back: %+v", w)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Forgetting a Hub deletes what this device kept of it.
func TestForgetHubDropsKeptWorkspace(t *testing.T) {
	appTestHome(t)
	oldDir, oldLink := wsCacheDir, link.dir
	wsCacheDir = t.TempDir()
	link.dir = t.TempDir()
	t.Cleanup(func() { wsCacheDir, link.dir = oldDir, oldLink })
	const id = "hub-forget-test"
	saveWorkspaceCache(id, keptTestWorkspace())
	if loadWorkspaceCache(id) == nil {
		t.Fatal("not kept")
	}
	_ = (&Shell{}).ForgetHub(id) // not in the paired list here: removing it fails, the kept copy goes anyway
	if _, err := os.Stat(wsCacheFile(id)); !os.IsNotExist(err) {
		t.Fatal("forgetting the Hub left its kept workspace")
	}
}

// As the app starts, the kept workspaces of Hubs that are not paired, and
// those not written for 30 days, are deleted; the paired fresh one stays.
func TestPruneWorkspaceCache(t *testing.T) {
	old := wsCacheDir
	wsCacheDir = t.TempDir()
	t.Cleanup(func() { wsCacheDir = old })
	saveWorkspaceCache("hub-fresh", keptTestWorkspace())
	saveWorkspaceCache("hub-forgotten", keptTestWorkspace())
	saveWorkspaceCache("hub-stale", keptTestWorkspace())
	stale := time.Now().Add(-31 * 24 * time.Hour)
	if err := os.Chtimes(wsCacheFile("hub-stale"), stale, stale); err != nil {
		t.Fatal(err)
	}
	if n := pruneWorkspaceCache([]string{"hub-fresh", "hub-stale"}, time.Now()); n != 2 {
		t.Fatalf("removed %d, want 2", n)
	}
	for id, want := range map[string]bool{"hub-fresh": true, "hub-forgotten": false, "hub-stale": false} {
		if _, err := os.Stat(wsCacheFile(id)); (err == nil) != want {
			t.Errorf("%s kept %v, want %v", id, err == nil, want)
		}
	}
	if b, n := workspaceCacheUse(); n != 1 || b == 0 {
		t.Fatalf("use: %d bytes, %d hubs", b, n)
	}
	clearWorkspaceCache()
	if _, n := workspaceCacheUse(); n != 0 {
		t.Fatalf("%d left after clearing", n)
	}
}
