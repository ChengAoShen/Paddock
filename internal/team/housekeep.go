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
// asks ("Clean up now", POST /v1/housekeeping/clean).
//
// Worktrees converge on their own (ReclaimSettings.AutoClean turns this
// off). Every convergeEvery (convergeLoop) and in the daily run, a
// worktree Paddock made on this machine goes, with its branch, once its
// session's agent process has exited (stopped, asleep, ended), it holds
// nothing uncommitted, every commit of it is on a base (inspectWorktree's
// Safe), no other session works in it and no deliverable in it changed
// since it was last saved, and it has slept for:
//
//   - nothing: a member whose branch auto-merge merged (automerge.go);
//     one with a conflict is never touched here, its lead was told;
//   - EmptyAfter: a branch with no commit of its own (worktree.Commits);
//   - CleanAfter: anything else, a lead's or a conversation's own
//     worktree whose commits are all on the project's branch included (a
//     lead's waits until none of its team's worktrees is left).
//
// The daily run also deletes orphan folders in Paddock's worktrees folder
// (OrphanAfter old, unknown to git) and keeps each repository under
// InactiveCap sleeping worktrees, removing the oldest safe ones first
// (only teammates' asleep for CapAfter or more, never a conversation
// the person started), and sweeps Paddock's leftovers in the temporary folder older than a
// week (tempfiles.Sweep, claudebridge.Sweep).
//
// Read-only roles (an advisor, a researcher, a plain chat: readOnlyRole)
// get no worktree at all: they work in the repository in plan mode.
//
// GET /v1/housekeeping/storage says how much each kind of thing holds.

const (
	// EmptyAfter is how long a session with a branch it never committed
	// to sleeps before its worktree goes.
	EmptyAfter = time.Hour
	// CleanAfter is how long a session whose work is all merged sleeps
	// before its worktree goes.
	CleanAfter = 24 * time.Hour
	// OrphanAfter is how old an orphan folder must be before it goes (one
	// being made right now is not an orphan).
	OrphanAfter = 24 * time.Hour
	// InactiveCap is the soft limit of sleeping worktrees per repository.
	InactiveCap = 12
	// CapAfter is how long a teammate sleeps before the soft cap may take
	// its (safe) worktree: hours, never minutes. Shorter than CleanAfter,
	// or the cap could only ever land on what the normal pass already took.
	CapAfter = 6 * time.Hour
)

var (
	housekeepEvery = 24 * time.Hour
	convergeEvery  = 5 * time.Minute
	inactiveCap    = InactiveCap
)

// HousekeepResult is what a housekeeping run removed.
type HousekeepResult struct {
	Worktrees []MemberWorktree `json:"worktrees"`
	// Orphans are the orphan folders removed.
	Orphans []string `json:"orphans,omitempty"`
	// OverCap are the repositories still over InactiveCap: their sleeping
	// worktrees hold work, so none could go.
	OverCap   []string `json:"over_cap,omitempty"`
	TempFiles int      `json:"temp_files"`
	TempBytes int64    `json:"temp_bytes"`
}

// housekeepMu keeps two runs (the loops', the person's) apart.
var housekeepMu sync.Mutex

// Housekeep runs the whole housekeeping at now.
func (h *Hub) Housekeep(ctx context.Context, now time.Time) HousekeepResult {
	housekeepMu.Lock()
	defer housekeepMu.Unlock()
	out := HousekeepResult{Worktrees: []MemberWorktree{}}
	if h.reclaimSettings().autoClean() {
		c := h.convergeWorktrees(ctx, now, true)
		out.Worktrees, out.Orphans, out.OverCap = c.Worktrees, c.Orphans, c.OverCap
	}
	t := tempfiles.Sweep(now)
	out.TempFiles, out.TempBytes = t.Removed+claudebridge.Sweep(), t.Bytes
	if len(out.Worktrees) > 0 || len(out.Orphans) > 0 || out.TempFiles > 0 {
		h.log.Info("housekeeping", "worktrees_removed", len(out.Worktrees), "orphans_removed", len(out.Orphans),
			"temp_removed", out.TempFiles, "temp_bytes", out.TempBytes)
	}
	return out
}

// converge runs the worktrees' convergence alone (no orphans, no cap).
func (h *Hub) converge(ctx context.Context, now time.Time) []MemberWorktree {
	housekeepMu.Lock()
	defer housekeepMu.Unlock()
	if !h.reclaimSettings().autoClean() {
		return nil
	}
	return h.convergeWorktrees(ctx, now, false).Worktrees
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

// asleepSince says whether a session's agent process has exited (asleep,
// stopped by the person, ended) and has been since before cutoff.
func asleepSince(meta agentd.Meta, cutoff time.Time) bool {
	if !exited(meta) {
		return false
	}
	return !meta.Updated.IsZero() && meta.Updated.Before(cutoff)
}

func exited(meta agentd.Meta) bool {
	switch meta.Status {
	case agentd.StatusStopped, agentd.StatusExited, agentd.StatusError:
		return true
	}
	return false
}

// candidate is a sleeping session's worktree the convergence looks at.
type candidate struct {
	x    store.Session
	meta agentd.Meta
	w    MemberWorktree
	wait time.Duration // how long it must sleep before it goes
	lead bool
}

// convergeWorktrees removes the worktrees that may go by themselves at
// now (see above); with sweep it also removes orphan folders and keeps
// repositories under InactiveCap.
func (h *Hub) convergeWorktrees(ctx context.Context, now time.Time, sweep bool) HousekeepResult {
	out := HousekeepResult{Worktrees: []MemberWorktree{}}
	all, err := h.db.AllSessions()
	if err != nil {
		return out
	}
	leads := map[string]string{} // team -> lead
	if teams, err := h.db.Teams(); err == nil {
		for _, t := range teams {
			leads[t.ID] = t.Lead
		}
	}
	// Where each session works: a worktree another session works in (its
	// Dir or Worktree inside it) is referenced and stays.
	type place struct{ id, path string }
	var places []place
	repos := map[string]bool{}
	live := map[string]int{} // team -> its sessions' existing worktrees
	metas := map[string]agentd.Meta{}
	if ms, err := h.m.Sessions(); err == nil {
		for _, m := range ms {
			metas[m.ID] = m
			if m.Node != "" {
				continue
			}
			for _, p := range []string{m.Worktree, m.Dir} {
				if p != "" {
					places = append(places, place{m.ID, p})
				}
			}
			if m.Repo != "" {
				repos[m.Repo] = true
			}
		}
	}
	referenced := func(id, path string) bool {
		for _, p := range places {
			if p.id != id && inside(path, p.path) {
				return true
			}
		}
		return false
	}
	for _, x := range all {
		if m, ok := metas[x.ID]; ok && m.Node == "" && m.Worktree != "" && x.Status != "handed_off" {
			if _, err := os.Stat(m.Worktree); err == nil {
				live[teamKey(x)]++
			}
		}
	}
	var sleeping []candidate
	for _, x := range all {
		meta, ok := metas[x.ID]
		if !ok || x.Kind != store.KindAgent || x.Role == RoleHistory || x.Status == "handed_off" ||
			meta.Node != "" || meta.Worktree == "" || meta.Repo == "" || !exited(meta) || !worktree.IsRepo(meta.Worktree) {
			continue
		}
		if _, err := worktree.Owned(meta.Repo, meta.Worktree, h.m.WorktreeDir()); err != nil {
			continue
		}
		c := candidate{x: x, meta: meta, wait: CleanAfter}
		c.lead = x.Team == "" || leads[x.Team] == x.ID || x.Parent == ""
		c.w = h.inspectWorktree(ctx, x, meta)
		if !c.lead {
			if rec := h.mergeRecord(x.ID); rec != nil && rec.State == MergeMerged && (rec.Branch == "" || rec.Branch == c.w.Branch) {
				c.wait = 0
			}
		}
		if c.wait > 0 && c.w.Changes == 0 {
			if n, ok := worktree.Commits(meta.Repo, c.w.Branch); ok && n == 0 {
				c.wait = EmptyAfter
			}
		}
		sleeping = append(sleeping, c)
	}
	// removable: nothing to lose and nothing pointing at it.
	removable := func(c candidate) bool {
		if !c.w.Safe || c.w.Blocked != "" || referenced(c.x.ID, c.meta.Worktree) || h.unsavedDeliverables(c.x.ID, c.meta.Worktree) {
			return false
		}
		// A lead's branch is its members' base: it goes after theirs.
		return !c.lead || live[teamKey(c.x)] <= 1
	}
	remove := func(c candidate, why string) bool {
		if err := worktree.Remove(c.meta.Repo, c.meta.Worktree, true); err != nil {
			h.log.Warn("housekeeping: remove a worktree", "session", c.x.ID, "path", c.w.Path, "err", err)
			return false
		}
		c.w.Removed = true
		live[teamKey(c.x)]--
		h.log.Info("housekeeping: removed a worktree and its branch", "why", why,
			"session", c.x.ID, "name", c.w.Name, "path", c.w.Path, "branch", c.w.Branch, "asleep_since", c.meta.Updated)
		if c.x.Team != "" {
			h.teamEvent(c.x.Team, "worktree_removed", map[string]string{"session": c.x.ID, "path": c.w.Path, "branch": c.w.Branch, "why": why})
		}
		out.Worktrees = append(out.Worktrees, c.w)
		return true
	}
	// Members first, so a lead's turn sees them gone.
	slices.SortStableFunc(sleeping, func(a, b candidate) int {
		switch {
		case a.lead == b.lead:
			return 0
		case a.lead:
			return 1
		}
		return -1
	})
	var kept []candidate
	for _, c := range sleeping {
		if asleepSince(c.meta, now.Add(-c.wait)) && removable(c) && remove(c, whyOf(c)) {
			continue
		}
		kept = append(kept, c)
	}
	if !sweep {
		return out
	}
	// The soft cap: the oldest safe sleeping worktrees go first. Only a
	// teammate's (one with a delegating parent, not a team's lead) asleep
	// for CapAfter or more: the walk passes over older worktrees that hold work, and must
	// not land on one that fell asleep a minute ago, nor on a conversation
	// the person started (they resume it; it goes only by the rules above).
	capRemovable := func(c candidate) bool {
		return !c.lead && c.x.Parent != "" && asleepSince(c.meta, now.Add(-CapAfter)) && removable(c)
	}
	byRepo := map[string][]candidate{}
	for _, c := range kept {
		byRepo[c.meta.Repo] = append(byRepo[c.meta.Repo], c)
	}
	for repo, cs := range byRepo {
		if len(cs) <= inactiveCap {
			continue
		}
		slices.SortFunc(cs, func(a, b candidate) int { return a.meta.Updated.Compare(b.meta.Updated) })
		n := len(cs)
		for _, c := range cs {
			if n <= inactiveCap {
				break
			}
			if capRemovable(c) && remove(c, "cap") {
				n--
			}
		}
		if n > inactiveCap {
			out.OverCap = append(out.OverCap, repo)
			h.log.Warn("housekeeping: too many sleeping worktrees hold work", "repo", repo, "count", n, "cap", inactiveCap)
		}
	}
	slices.Sort(out.OverCap)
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

func whyOf(c candidate) string {
	switch {
	case c.wait == 0:
		return "merged"
	case c.wait == EmptyAfter:
		return "empty"
	case c.lead:
		return "lead_merged"
	}
	return "merged_elsewhere"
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
	planNow.Delete(busKey{h, id})
	_ = h.db.DeleteKV(mergeKey + id)
}
