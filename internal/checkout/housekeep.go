package checkout

import (
	"context"
	"net/http"
	"os"
	"paddock/internal/team"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"paddock/internal/browser"
	"paddock/internal/providers"
	"paddock/internal/store"
	"paddock/internal/tempfiles"
	"paddock/internal/worktree"
)

// Housekeeping: what the Hub tidies by itself, or at once when the person
// asks ("Clean up now", POST /v1/housekeeping/clean). docs/WORKTREES.md
// has the whole of a worktree's life.
//
// Worktrees go by cleanup conditions (wtlife.go), not by timers. ReclaimSettings.AutoClean
// off turns all of them off; each is its own switch (ReclaimSettings.Cleanup):
//
//   - CleanupMemberMerged, on by default: a teammate reported done and
//     auto-merge merged its branch cleanly (automerge.go);
//   - CleanupMerged, off by default: every commit of it is on a base;
//   - CleanupUnchanged, off by default: no commit and no edit of its own,
//     for UnchangedFor (a day);
//   - CleanupInactive, off by default: no activity for InactiveFor (30 days).
//
// No condition takes a worktree within QuietFor (an hour) of its last activity
// (its session's last change, its last commit, an auto-merge of it). A
// blocker keeps it whatever condition matches, and the reason is recorded: its
// agent process up, a terminal of it open, uncommitted or untracked files,
// commits on no base, git-ignored files only it has (.env and the like,
// not the copies .worktreeinclude made, nor what a build makes again),
// another session working in it, a deliverable in it changed since it was
// saved, pinned by the person, a git lock, or a state git could not tell.
// A lead's worktree waits until none of its team's others is left.
//
// Claude Code's own worktrees (<repo>/.claude/worktrees/*, branches
// worktree-*) of the repositories Paddock works in are looked at too, but
// only under the opt-in conditions, never while git holds a lock on one or a
// process works inside it.
//
// The conditions are checked every convergeEvery (convergeLoop) and in the daily run;
// GET /v1/housekeeping/worktrees/preview says what they would do now, and
// /history keeps the last runs. Many sleeping worktrees in a repository
// (ManySleeping) are only logged, never removed for being many.
//
// The daily run also deletes orphan folders in Paddock's worktrees folder
// (OrphanAfter old, unknown to git) and sweeps Paddock's leftovers in the
// temporary folder older than a week (tempfiles.Sweep, the Claude bridge's too),
// tidies the accounts' sign-in homes (providers.TidyHomes: what they
// kept twice merged into the program's own home, long prompt histories
// compressed) and gives the free pages of Paddock's database back to the
// disk (store.Reclaim, after the cache cleanup purged what it purges).
//
// Read-only roles (an advisor, a researcher, a plain chat: readOnlyRole)
// work in plan mode, and get a worktree of their own like every member
// (team_spawn.go), never the main checkout.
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
	Worktrees []team.MemberWorktree `json:"worktrees"`
	// Blocked are the worktrees a condition that is on matched but something
	// kept, with why.
	Blocked []WorktreeCheck `json:"blocked,omitempty"`
	// Orphans are the orphan folders removed.
	Orphans   []string `json:"orphans,omitempty"`
	TempFiles int      `json:"temp_files"`
	TempBytes int64    `json:"temp_bytes"`
	// Caches is what the limits on logs and attachments took (cachegc.go).
	Caches CacheResult `json:"caches"`
	// Homes is what tidying the accounts' sign-in homes did
	// (providers.TidyHomes: shared, merged, prompt histories compacted).
	Homes providers.TidyResult `json:"homes"`
	// Browser is what emptying the browser profile's rebuilt caches freed.
	Browser int64 `json:"browser,omitempty"`
}

// housekeepMu keeps two runs (the loops', the person's) apart.
var housekeepMu sync.Mutex

// Housekeep runs the whole housekeeping at now (the daily run).
func (svc *Svc) Housekeep(ctx context.Context, now time.Time) HousekeepResult {
	return svc.housekeep(ctx, now, "auto")
}

func (svc *Svc) housekeep(ctx context.Context, now time.Time, trigger string) HousekeepResult {
	h := svc.h
	housekeepMu.Lock()
	defer housekeepMu.Unlock()
	out := HousekeepResult{Worktrees: []team.MemberWorktree{}}
	if h.ReclaimSettingsNow().AutoCleanOn() {
		out = svc.convergeWorktrees(ctx, now, true, trigger)
	}
	out.Caches = svc.cleanCaches(ctx, now)
	res, err := providers.TidyHomes(h.Options().Home)
	if err != nil {
		h.Log().Warn("housekeeping: tidying the accounts' sign-in homes", "err", err)
	}
	out.Homes = res
	// the browser's profile: caches Chrome makes again, unless it runs
	out.Browser = browser.TidyProfile(browser.New(h.Options().Home).Profile())
	if out.Homes.Freed > 0 {
		h.Log().Info("housekeeping: accounts' sign-in homes tidied", "homes", out.Homes.Homes,
			"busy", out.Homes.Busy, "compacted", out.Homes.Compacted, "freed", out.Homes.Freed)
	}
	t := tempfiles.Sweep(now)
	out.TempFiles, out.TempBytes = t.Removed, t.Bytes
	if len(out.Worktrees) > 0 || len(out.Orphans) > 0 || out.TempFiles > 0 || out.Caches.Conversations > 0 || out.Caches.Attachments > 0 {
		h.Log().Info("housekeeping", "worktrees_removed", len(out.Worktrees), "orphans_removed", len(out.Orphans),
			"temp_removed", out.TempFiles, "temp_bytes", out.TempBytes)
	}
	return out
}

// converge checks the worktree conditions alone (no orphans).
func (svc *Svc) converge(ctx context.Context, now time.Time) []team.MemberWorktree {
	h := svc.h
	housekeepMu.Lock()
	defer housekeepMu.Unlock()
	if !h.ReclaimSettingsNow().AutoCleanOn() {
		return nil
	}
	return svc.convergeWorktrees(ctx, now, false, "auto").Worktrees
}

// convergeWorktrees applies the conditions at now (see above) and records the run;
// with sweep it also removes orphan folders.
func (svc *Svc) convergeWorktrees(ctx context.Context, now time.Time, sweep bool, trigger string) HousekeepResult {
	h := svc.h
	out := HousekeepResult{Worktrees: []team.MemberWorktree{}}
	checks, repos, referenced := svc.applyCleanup(ctx, now, false)
	run := WorktreeRun{Time: now.UTC(), Trigger: trigger, Removed: []WorktreeCheck{}, Blocked: []WorktreeCheck{}}
	for _, c := range checks {
		switch {
		case c.Removed:
			run.Removed = append(run.Removed, c)
			out.Worktrees = append(out.Worktrees, team.MemberWorktree{Session: c.Session, Name: c.Name, Path: c.Path, Branch: c.Branch, Safe: true, Removed: true})
		case c.Condition != "" && (len(c.Blockers) > 0 || c.Error != ""):
			if c.Error != "" && len(c.Blockers) == 0 {
				c.Blockers = []WorktreeBlocker{{Code: BlockUnknown, Detail: c.Error}}
			}
			run.Blocked = append(run.Blocked, c)
		}
	}
	out.Blocked = run.Blocked
	svc.record(run)
	if !sweep {
		return out
	}
	// Orphan folders.
	for repo := range repos {
		if !worktree.IsRepo(repo) {
			continue
		}
		_ = worktree.Prune(repo)
		orphans, err := worktree.Orphans(repo, h.Manager().WorktreeDir())
		if err != nil {
			continue
		}
		for _, o := range orphans {
			if o.Modified.IsZero() || now.Sub(o.Modified) < OrphanAfter || referenced("", o.Path) {
				continue
			}
			if err := worktree.RemoveOrphan(repo, h.Manager().WorktreeDir(), o.Path); err != nil {
				h.Log().Warn("housekeeping: remove an orphan worktree folder", "path", o.Path, "err", err)
				continue
			}
			h.Log().Info("housekeeping: removed an orphan worktree folder", "path", o.Path)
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
func (svc *Svc) unsavedDeliverables(session, dir string) bool {
	h := svc.h
	list, err := h.Store().ListDeliverables(store.DeliverableFilter{Session: session, Hidden: true})
	if err != nil {
		return true
	}
	for _, d := range list {
		if d.Path == "" || !team.Inside(dir, d.Path) {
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
// housekeepEvery, and the worktrees' convergence and the sealing of quiet
// session logs every convergeEvery (sealing also with the first run),
// until the Hub closes.
func (svc *Svc) housekeepLoop() {
	h := svc.h
	defer close(svc.housekept)
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	c := time.NewTicker(convergeEvery)
	defer c.Stop()
	for {
		select {
		case <-h.Context().Done():
			return
		case now := <-t.C:
			svc.Housekeep(h.Context(), now)
			svc.sealLogs(now)
			t.Reset(housekeepEvery)
		case now := <-c.C:
			svc.converge(h.Context(), now)
			svc.sealLogs(now)
		}
	}
}

// sealLogs compresses the event logs of sessions that have been quiet for
// an hour (agentd's Store.SealIdle; a pass takes a bounded amount).
func (svc *Svc) sealLogs(now time.Time) {
	h := svc.h
	res, err := h.Manager().SealLogs(now)
	if err != nil {
		h.Log().Warn("housekeeping: sealing session logs", "err", err)
	}
	if res.Sessions > 0 {
		h.Log().Info("housekeeping: sealed session logs", "sessions", res.Sessions, "raw_bytes", res.Raw, "saved_bytes", res.Saved)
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
	// Database: paddock.db and workflows.db, with their logs.
	Database int64 `json:"database"`
	// Accounts: the sign-in homes Paddock made for more accounts (not
	// what their shared folders lead to: the programs' own homes).
	Accounts int64 `json:"accounts"`
	// Browser: the browser tool's profile (sign-ins and caches).
	Browser int64 `json:"browser"`
	// The limits (ReclaimSettings), with their defaults filled in.
	LogKeepDays      int `json:"log_keep_days"`
	LogMaxMB         int `json:"log_max_mb"`
	AttachmentsMaxMB int `json:"attachments_max_mb"`
}

// StorageUse measures the storage.
func (svc *Svc) StorageUse() Storage {
	h := svc.h
	var s Storage
	seen := map[string]bool{}
	if all, err := h.Manager().Sessions(); err == nil {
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
	s.Sessions = tempfiles.Size(filepath.Join(h.Options().Home, "sessions"))
	s.Deliverables = tempfiles.Size(filepath.Join(h.Options().Home, "attachments"))
	s.Temp = tempfiles.Bytes()
	for _, db := range []string{"paddock.db", "workflows.db"} {
		for _, suf := range []string{"", "-wal", "-shm"} {
			if fi, err := os.Stat(filepath.Join(h.Options().Home, db+suf)); err == nil {
				s.Database += fi.Size()
			}
		}
	}
	s.Accounts = providers.HomesBytes(h.Options().Home)
	s.Browser = tempfiles.Size(browser.New(h.Options().Home).Profile())
	set := h.ReclaimSettingsNow()
	s.LogKeepDays, s.LogMaxMB, s.AttachmentsMaxMB = set.LogDays(), set.LogCapMB(), set.AttachmentsCapMB()
	return s
}

// housekeepRoutes:
//
//	GET  /v1/housekeeping/storage   Storage
//	POST /v1/housekeeping/clean     HousekeepResult: run the housekeeping now
func (svc *Svc) housekeepRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/housekeeping/storage", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, svc.StorageUse(), nil)
	})
	mux.HandleFunc("POST /v1/housekeeping/clean", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, svc.housekeep(context.WithoutCancel(r.Context()), time.Now(), "manual"), nil)
	})
}
