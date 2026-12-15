package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/app/client"
	"paddock/internal/tempfiles"
)

// The last workspace of a paired Hub, kept on this device: opening the app
// shows it at once, marked as updating, while the Hub is reached and read
// (through the relay that took seconds, with nothing on the screen).
//
// It is kept only here, in the app's own cache folder (on iOS the
// container's Library/Caches, which no backup takes, iCloud's included;
// ~/Library/Caches/Paddock on a Mac), readable by this user only, one file
// per Hub, and deleted when the Hub is forgotten. It holds what the board,
// the conversation list and the Overview show; no conversation's messages.

// wsCacheDir is the folder of the kept workspaces ("" keeps none); main
// sets it when the app starts.
var wsCacheDir string

// wsCacheEvery is how often a Hub's workspace is written at most.
const wsCacheEvery = 10 * time.Second

var (
	wsCacheMu    sync.Mutex
	wsCacheSaved = map[string]time.Time{}
	// wsCacheGone is the Hubs forgotten: a read still under way when one
	// was does not write it again.
	wsCacheGone = map[string]bool{}
)

// wsCacheFile is the Hub's file: named by a hash of its id, never the id.
func wsCacheFile(hubID string) string {
	if wsCacheDir == "" || hubID == "" {
		return ""
	}
	h := sha256.Sum256([]byte(hubID))
	return filepath.Join(wsCacheDir, "workspace", hex.EncodeToString(h[:12])+".json")
}

// keptWorkspace is the file's content.
type keptWorkspace struct {
	Hub       string            `json:"hub"`
	Workspace *client.Workspace `json:"workspace"`
}

// loadWorkspaceCache is the Hub's kept workspace, marked Cached; nil when
// there is none (or it is another Hub's, or unreadable).
func loadWorkspaceCache(hubID string) *client.Workspace {
	f := wsCacheFile(hubID)
	if f == "" {
		return nil
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return nil
	}
	var k keptWorkspace
	if json.Unmarshal(b, &k) != nil || k.Hub != hubID || k.Workspace == nil || k.Workspace.Source != "hub" {
		return nil
	}
	k.Workspace.Cached = true
	return k.Workspace
}

// saveWorkspaceCache keeps the Hub's workspace, read just now while it
// answered, at most every wsCacheEvery.
func saveWorkspaceCache(hubID string, w *client.Workspace) {
	f := wsCacheFile(hubID)
	if f == "" || w == nil || w.Cached || !w.Hub.Online || w.Source != "hub" {
		return
	}
	wsCacheMu.Lock()
	defer wsCacheMu.Unlock()
	if wsCacheGone[hubID] || time.Since(wsCacheSaved[hubID]) < wsCacheEvery {
		return
	}
	k := *w
	// What changes by the second and no page shows from a cold start.
	k.RouteLog, k.Flow = nil, nil
	b, err := json.Marshal(keptWorkspace{Hub: hubID, Workspace: &k})
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(f), ".ws-*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	// CreateTemp makes it 0600: this user's only.
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), f) != nil {
		os.Remove(tmp.Name())
		return
	}
	wsCacheSaved[hubID] = time.Now()
}

// dropWorkspaceCache deletes the Hub's kept workspace (it was forgotten).
func dropWorkspaceCache(hubID string) {
	f := wsCacheFile(hubID)
	if f == "" {
		return
	}
	wsCacheMu.Lock()
	defer wsCacheMu.Unlock()
	os.Remove(f)
	delete(wsCacheSaved, hubID)
	wsCacheGone[hubID] = true
}

// useWorkspaceCache is the Hub's kept workspace as the app switches to it
// (paired again after it was forgotten: kept again from now).
func useWorkspaceCache(hubID string) *client.Workspace {
	wsCacheMu.Lock()
	delete(wsCacheGone, hubID)
	wsCacheMu.Unlock()
	return loadWorkspaceCache(hubID)
}

// wsCacheKeep is how long a kept workspace stays without being written: a
// Hub not reached for this long is not shown at once any more.
const wsCacheKeep = 30 * 24 * time.Hour

// pruneWorkspaceCache deletes the kept workspaces of Hubs that are not
// paired any more and those not written for wsCacheKeep; it returns how
// many it removed. It runs as the app starts.
func pruneWorkspaceCache(paired []string, now time.Time) int {
	if wsCacheDir == "" {
		return 0
	}
	keep := map[string]bool{}
	for _, id := range paired {
		keep[filepath.Base(wsCacheFile(id))] = true
	}
	dir := filepath.Join(wsCacheDir, "workspace")
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range ents {
		if !e.Type().IsRegular() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if !keep[e.Name()] || now.Sub(fi.ModTime()) > wsCacheKeep || strings.HasPrefix(e.Name(), ".ws-") && now.Sub(fi.ModTime()) > time.Hour {
			if os.Remove(filepath.Join(dir, e.Name())) == nil {
				n++
			}
		}
	}
	return n
}

// workspaceCacheUse is what this device keeps of Hubs' workspaces.
func workspaceCacheUse() (bytes int64, hubs int) {
	if wsCacheDir == "" {
		return 0, 0
	}
	dir := filepath.Join(wsCacheDir, "workspace")
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if fi, err := e.Info(); err == nil && e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".json") {
			bytes += fi.Size()
			hubs++
		}
	}
	return bytes, hubs
}

// clearWorkspaceCache deletes every kept workspace (the Hubs stay paired;
// the next read keeps them again).
func clearWorkspaceCache() {
	if wsCacheDir == "" {
		return
	}
	wsCacheMu.Lock()
	defer wsCacheMu.Unlock()
	dir := filepath.Join(wsCacheDir, "workspace")
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		os.Remove(filepath.Join(dir, e.Name()))
	}
	clear(wsCacheSaved)
}

// startupHousekeeping is what a device does for its own disk as the app
// starts, a pure client included (it hosts no Hub that would): the kept
// workspaces of forgotten or long unused Hubs go, and Paddock's leftovers
// in the temporary folder older than a week (tempfiles.Sweep).
func startupHousekeeping() {
	var paired []string
	if recs, err := link.hubs().List(); err == nil {
		for _, r := range recs {
			paired = append(paired, r.ID)
		}
	}
	now := time.Now()
	w := pruneWorkspaceCache(paired, now)
	t := tempfiles.Sweep(now)
	if w > 0 || t.Removed > 0 {
		slog.Info("device housekeeping", "workspaces_removed", w, "temp_removed", t.Removed, "temp_bytes", t.Bytes)
	}
}
