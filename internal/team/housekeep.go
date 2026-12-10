package team

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/claudebridge"
	"paddock/internal/tempfiles"
	"paddock/internal/worktree"
)

// Housekeeping: what the Hub tidies by itself, once shortly after it
// starts and then daily (housekeepLoop), or at once when the person asks
// ("Clean up now", POST /v1/housekeeping/clean):
//
//   - a member's worktree that is clean, whose every commit is on its
//     lead's branch or the repository's (inspectWorktree's Safe), and whose
//     session has been stopped or asleep for CleanAfter is removed; its
//     branch is kept. A lead's worktree, a running session's, one another
//     session works in, or one not in Paddock's worktrees folder never is
//     (ReclaimSettings.AutoClean turns this off);
//   - Paddock's leftovers in the temporary folder older than a week
//     (tempfiles.Sweep, claudebridge.Sweep).
//
// GET /v1/housekeeping/storage says how much each kind of thing holds.

// CleanAfter is how long a member's session must have been stopped before
// its worktree may go by itself.
const CleanAfter = 7 * 24 * time.Hour

var housekeepEvery = 24 * time.Hour

// HousekeepResult is what a housekeeping run removed.
type HousekeepResult struct {
	Worktrees []MemberWorktree `json:"worktrees"`
	TempFiles int              `json:"temp_files"`
	TempBytes int64            `json:"temp_bytes"`
}

// housekeepMu keeps two runs (the loop's, the person's) apart.
var housekeepMu sync.Mutex

// Housekeep runs the housekeeping at now.
func (h *Hub) Housekeep(ctx context.Context, now time.Time) HousekeepResult {
	housekeepMu.Lock()
	defer housekeepMu.Unlock()
	out := HousekeepResult{Worktrees: []MemberWorktree{}}
	if h.reclaimSettings().autoClean() {
		out.Worktrees = h.cleanOldWorktrees(ctx, now)
	}
	t := tempfiles.Sweep(now)
	out.TempFiles, out.TempBytes = t.Removed+claudebridge.Sweep(), t.Bytes
	if len(out.Worktrees) > 0 || out.TempFiles > 0 {
		h.log.Info("housekeeping", "worktrees_removed", len(out.Worktrees), "temp_removed", out.TempFiles, "temp_bytes", out.TempBytes)
	}
	return out
}

// asleepSince says whether a session is stopped (asleep, stopped by the
// person, ended) and has been since before cutoff.
func asleepSince(meta agentd.Meta, cutoff time.Time) bool {
	switch meta.Status {
	case agentd.StatusStopped, agentd.StatusExited, agentd.StatusError:
	default:
		return false
	}
	return !meta.Updated.IsZero() && meta.Updated.Before(cutoff)
}

// cleanOldWorktrees removes the member worktrees that may go by themselves
// at now (see above) and returns them.
func (h *Hub) cleanOldWorktrees(ctx context.Context, now time.Time) []MemberWorktree {
	removed := []MemberWorktree{}
	teams, err := h.db.Teams()
	if err != nil {
		return removed
	}
	inUse := map[string][]string{} // worktree -> sessions that work in it
	if all, err := h.m.Sessions(); err == nil {
		for _, s := range all {
			if s.Worktree != "" {
				inUse[s.Worktree] = append(inUse[s.Worktree], s.ID)
			}
		}
	}
	cutoff := now.Add(-CleanAfter)
	for _, t := range teams {
		xs, metas, err := h.memberWorktrees(t.ID)
		if err != nil {
			continue
		}
		for i, x := range xs {
			meta := metas[i]
			if x.ID == t.Lead || !asleepSince(meta, cutoff) || slices.ContainsFunc(inUse[meta.Worktree], func(id string) bool { return id != x.ID }) {
				continue
			}
			if _, err := worktree.Owned(meta.Repo, meta.Worktree, h.m.WorktreeDir()); err != nil {
				continue
			}
			w := h.inspectWorktree(ctx, x, meta)
			if !w.Safe || w.Blocked != "" {
				continue
			}
			if err := worktree.Remove(meta.Repo, meta.Worktree, false); err != nil {
				h.log.Warn("housekeeping: remove a worktree", "session", x.ID, "path", w.Path, "err", err)
				continue
			}
			w.Removed = true
			h.log.Info("housekeeping: removed a finished member's worktree (its branch stays)",
				"session", x.ID, "name", x.Name, "path", w.Path, "branch", w.Branch, "stopped", meta.Updated)
			h.teamEvent(t.ID, "worktree_removed", map[string]string{"session": x.ID, "path": w.Path})
			removed = append(removed, w)
		}
	}
	return removed
}

// housekeepLoop runs Housekeep a minute after the start and then every
// housekeepEvery until the Hub closes.
func (h *Hub) housekeepLoop() {
	defer close(h.housekept)
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case now := <-t.C:
			h.Housekeep(h.ctx, now)
			t.Reset(housekeepEvery)
		}
	}
}

// Storage is the disk Paddock's things use, in bytes.
type Storage struct {
	// Worktrees: the worktrees of this machine's sessions that still exist.
	Worktrees     int64 `json:"worktrees"`
	WorktreeCount int   `json:"worktree_count"`
	// Sessions: the sessions' event logs and agent logs.
	Sessions int64 `json:"sessions"`
	// Deliverables: deliverables' versions and attachments, kept by hash.
	Deliverables int64 `json:"deliverables"`
	// Temp: Paddock's copies in the temporary folder.
	Temp int64 `json:"temp"`
}

// StorageUse measures the storage.
func (h *Hub) StorageUse() Storage {
	var s Storage
	seen := map[string]bool{}
	if all, err := h.m.Sessions(); err == nil {
		for _, m := range all {
			if m.Node != "" || m.Worktree == "" || m.Repo == "" || seen[m.Worktree] {
				continue
			}
			seen[m.Worktree] = true
			if _, err := os.Stat(m.Worktree); err == nil {
				s.Worktrees += tempfiles.Size(m.Worktree)
				s.WorktreeCount++
			}
		}
	}
	s.Sessions = tempfiles.Size(filepath.Join(h.opts.Home, "sessions"))
	s.Deliverables = tempfiles.Size(filepath.Join(h.opts.Home, "attachments"))
	s.Temp = tempfiles.Bytes()
	return s
}

// housekeepRoutes:
//
//	GET  /v1/housekeeping/storage   Storage
//	POST /v1/housekeeping/clean     HousekeepResult: run the housekeeping now
func (h *Hub) housekeepRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/housekeeping/storage", func(w http.ResponseWriter, r *http.Request) {
		reply(w, h.StorageUse(), nil)
	})
	mux.HandleFunc("POST /v1/housekeeping/clean", func(w http.ResponseWriter, r *http.Request) {
		reply(w, h.Housekeep(context.WithoutCancel(r.Context()), time.Now()), nil)
	})
}

// forgetSession drops what the Hub keeps in memory for a session removed
// for good (records.go purge).
func (h *Hub) forgetSession(id string) {
	h.mu.Lock()
	delete(h.state, id)
	delete(h.prefix, id)
	delete(h.caps, id)
	h.mu.Unlock()
	suggestCache.Delete(id)
	soloBus.Delete(busKey{h, id})
	stepNow.Delete(busKey{h, id})
	_ = h.db.DeleteKV(mergeKey + id)
}
