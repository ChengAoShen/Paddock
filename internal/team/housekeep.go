package team

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/claudebridge"
	"paddock/internal/store"
	"paddock/internal/tempfiles"
	"paddock/internal/worktree"
)

// Housekeeping: what the Hub tidies by itself, or at once when the person
// asks ("Clean up now", POST /v1/housekeeping/clean). docs/WORKTREES.md
// has the whole of a worktree's life.
//
// Worktrees go by rules (wtlife.go), not by timers. ReclaimSettings.AutoClean
// off turns all of them off; each is its own switch (ReclaimSettings.Rules):
//
//   - RuleMemberMerged, on by default: a teammate reported done and
//     auto-merge merged its branch cleanly (automerge.go);
//   - RuleMerged, off by default: every commit of it is on a base;
//   - RuleUnchanged, off by default: no commit and no edit of its own,
//     for UnchangedFor (a day);
//   - RuleInactive, off by default: no activity for InactiveFor (30 days).
//
// No rule takes a worktree within QuietFor (an hour) of its last activity
// (its session's last change, its last commit, an auto-merge of it). A
// blocker keeps it whatever rule matches, and the reason is recorded: its
// agent process up, a terminal of it open, uncommitted or untracked files,
// commits on no base, git-ignored files only it has (.env and the like,
// not the copies .worktreeinclude made, nor what a build makes again),
// another session working in it, a deliverable in it changed since it was
// saved, pinned by the person, a git lock, or a state git could not tell.
// A lead's worktree waits until none of its team's others is left.
//
// Claude Code's own worktrees (<repo>/.claude/worktrees/*, branches
// worktree-*) of the repositories Paddock works in are looked at too, but
// only under the opt-in rules, never while git holds a lock on one or a
// process works inside it.
//
// The rules run every convergeEvery (convergeLoop) and in the daily run;
// GET /v1/housekeeping/worktrees/preview says what they would do now, and
// /history keeps the last runs. Many sleeping worktrees in a repository
// (ManySleeping) are only logged, never removed for being many.
//
// The daily run also deletes orphan folders in Paddock's worktrees folder
// (OrphanAfter old, unknown to git) and sweeps Paddock's leftovers in the
// temporary folder older than a week (tempfiles.Sweep, claudebridge.Sweep).
//
// Read-only roles (an advisor, a researcher, a plain chat: readOnlyRole)
// get no worktree at all: they work in the repository in plan mode.
//
// GET /v1/housekeeping/storage says how much each kind of thing holds.

// OrphanAfter is how old an orphan folder must be before it goes (one
// being made right now is not an orphan).
const OrphanAfter = 24 * time.Hour

var (
	housekeepEvery = 24 * time.Hour
	convergeEvery  = 5 * time.Minute
)

// HousekeepResult is what a housekeeping run removed.
type HousekeepResult struct {
	Worktrees []MemberWorktree `json:"worktrees"`
	// Blocked are the worktrees a rule that is on matched but something
	// kept, with why.
	Blocked []WorktreeCheck `json:"blocked,omitempty"`
	// Orphans are the orphan folders removed.
	Orphans   []string `json:"orphans,omitempty"`
	TempFiles int      `json:"temp_files"`
	TempBytes int64    `json:"temp_bytes"`
}

// housekeepMu keeps two runs (the loops', the person's) apart.
var housekeepMu sync.Mutex

// Housekeep runs the whole housekeeping at now (the daily run).
func (h *Hub) Housekeep(ctx context.Context, now time.Time) HousekeepResult {
	return h.housekeep(ctx, now, "auto")
}

func (h *Hub) housekeep(ctx context.Context, now time.Time, trigger string) HousekeepResult {
	housekeepMu.Lock()
	defer housekeepMu.Unlock()
	out := HousekeepResult{Worktrees: []MemberWorktree{}}
	if h.reclaimSettings().autoClean() {
		out = h.convergeWorktrees(ctx, now, true, trigger)
	}
	t := tempfiles.Sweep(now)
	out.TempFiles, out.TempBytes = t.Removed+claudebridge.Sweep(), t.Bytes
	if len(out.Worktrees) > 0 || len(out.Orphans) > 0 || out.TempFiles > 0 {
		h.log.Info("housekeeping", "worktrees_removed", len(out.Worktrees), "orphans_removed", len(out.Orphans),
			"temp_removed", out.TempFiles, "temp_bytes", out.TempBytes)
	}
	return out
}

// converge runs the worktree rules alone (no orphans).
func (h *Hub) converge(ctx context.Context, now time.Time) []MemberWorktree {
	housekeepMu.Lock()
	defer housekeepMu.Unlock()
	if !h.reclaimSettings().autoClean() {
		return nil
	}
	return h.convergeWorktrees(ctx, now, false, "auto").Worktrees
}

// readOnlyRoles are the roles that only read: they get no worktree.
var readOnlyRoles = []string{"advisor", "research", "researcher", "investigator", "chat", "顾问", "调研", "研究", "对话", "纯对话"}

// readOnlyRole says whether a member with role and mode only reads: plan
// mode, or a role of readOnlyRoles.
func readOnlyRole(role, mode string) bool {
	if mode == agentd.ModePlan {
		return true
	}
	r := strings.ToLower(strings.TrimSpace(role))
	return r != "" && slices.Contains(readOnlyRoles, r)
}

// readOnlyMode is the mode of a member with role and the asked mode, and
// whether it only reads (then plan, whatever was asked).
func readOnlyMode(role, mode string) (string, bool) {
	if readOnlyRole(role, mode) {
		return agentd.ModePlan, true
	}
	return mode, false
}

func exited(meta agentd.Meta) bool {
	switch meta.Status {
	case agentd.StatusStopped, agentd.StatusExited, agentd.StatusError:
		return true
	}
	return false
}

// convergeWorktrees runs the rules at now (see above) and records the run;
// with sweep it also removes orphan folders.
func (h *Hub) convergeWorktrees(ctx context.Context, now time.Time, sweep bool, trigger string) HousekeepResult {
	out := HousekeepResult{Worktrees: []MemberWorktree{}}
	checks, repos, referenced := h.applyWorktreeRules(ctx, now, false)
	run := WorktreeRun{Time: now.UTC(), Trigger: trigger, Removed: []WorktreeCheck{}, Blocked: []WorktreeCheck{}}
	for _, c := range checks {
		switch {
		case c.Removed:
			run.Removed = append(run.Removed, c)
			out.Worktrees = append(out.Worktrees, MemberWorktree{Session: c.Session, Name: c.Name, Path: c.Path, Branch: c.Branch, Safe: true, Removed: true})
		case c.Rule != "" && (len(c.Blockers) > 0 || c.Error != ""):
			if c.Error != "" && len(c.Blockers) == 0 {
				c.Blockers = []WorktreeBlocker{{Code: BlockUnknown, Detail: c.Error}}
			}
			run.Blocked = append(run.Blocked, c)
		}
	}
	out.Blocked = run.Blocked
	h.record(run)
	if !sweep {
		return out
	}
	// Orphan folders.
	for repo := range repos {
		if !worktree.IsRepo(repo) {
			continue
		}
		_ = worktree.Prune(repo)
		orphans, err := worktree.Orphans(repo, h.m.WorktreeDir())
		if err != nil {
			continue
		}
		for _, o := range orphans {
			if o.Modified.IsZero() || now.Sub(o.Modified) < OrphanAfter || referenced("", o.Path) {
				continue
			}
			if err := worktree.RemoveOrphan(repo, h.m.WorktreeDir(), o.Path); err != nil {
				h.log.Warn("housekeeping: remove an orphan worktree folder", "path", o.Path, "err", err)
				continue
			}
			h.log.Info("housekeeping: removed an orphan worktree folder", "path", o.Path)
			out.Orphans = append(out.Orphans, o.Path)
		}
	}
	slices.Sort(out.Orphans)
	return out
}

// teamKey groups a session with its team's (a conversation of its own
// is a group by itself).
func teamKey(x store.Session) string {
	if x.Team == "" {
		return "solo:" + x.ID
	}
	return x.Team
}

// unsavedDeliverables says whether a deliverable of the session's, or
// one in dir, is a file there changed since Paddock last saved it (or
// never saved): removing dir would lose it.
func (h *Hub) unsavedDeliverables(session, dir string) bool {
	list, err := h.db.ListDeliverables(store.DeliverableFilter{Session: session, Hidden: true})
	if err != nil {
		return true
	}
	for _, d := range list {
		if d.Path == "" || !inside(dir, d.Path) {
			continue
		}
		fi, err := os.Stat(d.Path)
		if err != nil {
			continue
		}
		if d.Latest == 0 || fi.ModTime().After(d.Updated) {
			return true
		}
	}
	return false
}

// housekeepLoop runs Housekeep a minute after the start and then every
// housekeepEvery, and the worktrees' convergence every convergeEvery,
// until the Hub closes.
func (h *Hub) housekeepLoop() {
	defer close(h.housekept)
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	c := time.NewTicker(convergeEvery)
	defer c.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case now := <-t.C:
			h.Housekeep(h.ctx, now)
			t.Reset(housekeepEvery)
		case now := <-c.C:
			h.converge(h.ctx, now)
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
		reply(w, h.housekeep(context.WithoutCancel(r.Context()), time.Now(), "manual"), nil)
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
