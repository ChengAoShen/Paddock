package checkout

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"paddock/internal/team"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// A worktree's life (docs/WORKTREES.md): each conversation that edits a
// repository has its own worktree and branch. The person archives one
// (the folder goes, branch and conversation stay; opening it again makes
// the folder again from the branch: agentd.CheckSessionDir), deletes one
// (folder and branch; refused without confirm while the branch holds
// commits on no base), or pins one (no condition ever takes it). Auto-clean is
// a set of conditions (CleanupConditions), each waiting QuietFor after the last
// activity; a blocker (WorktreeBlocker) keeps a worktree whatever condition
// matches, and says why.

const (
	// QuietFor is how long after its last activity any condition may take a
	// worktree.
	QuietFor     = time.Hour
	UnchangedFor = 24 * time.Hour
	InactiveFor  = 30 * 24 * time.Hour
	// ManySleeping is how many sleeping worktrees a repository may have
	// before the Hub logs a warning (nothing is removed for it).
	ManySleeping = 12
	// historyMax is how many runs the history keeps.
	historyMax = 50
)

// The blockers: any one keeps a worktree.
const (
	BlockRunning      = "agent_running"        // its agent process is up (running, starting, waiting, idle)
	BlockTerminal     = "terminal_open"        // a terminal of its session still runs
	BlockChanges      = "uncommitted"          // uncommitted or untracked files
	BlockUnmerged     = "unmerged"             // commits on no base
	BlockIgnored      = "ignored_files"        // git-ignored files only it has (Files)
	BlockInUse        = "in_use"               // another session works in it
	BlockDeliverables = "unsaved_deliverables" // a deliverable in it changed since it was saved
	BlockPinned       = "pinned"
	BlockUnknown      = "unknown_state" // git could not tell (Detail)
	BlockLocked       = "locked"        // git lock, or a live process inside (Claude Code's worktrees)
	BlockTeam         = "team_worktrees"
)

// WorktreeBlocker is why a worktree is kept.
type WorktreeBlocker struct {
	Code   string   `json:"code"`
	Detail string   `json:"detail,omitempty"`
	Files  []string `json:"files,omitempty"`
}

// WorktreeCheck is one worktree as the conditions see it.
type WorktreeCheck struct {
	Session string `json:"session,omitempty"`
	Name    string `json:"name"`
	// Kind is "paddock" (a session's) or "claude" (Claude Code's own).
	Kind       string    `json:"kind"`
	Repo       string    `json:"repo"`
	Path       string    `json:"path"`
	Branch     string    `json:"branch,omitempty"`
	LastActive time.Time `json:"last_active,omitzero"`
	// Matches are the conditions it meets, on or off; Rule the first that is on.
	Matches   []string          `json:"matches,omitempty"`
	Condition string            `json:"rule,omitempty"`
	Blockers  []WorktreeBlocker `json:"blockers,omitempty"`
	Removed   bool              `json:"removed,omitempty"`
	Error     string            `json:"error,omitempty"`
}

// Removable: a condition that is on takes it and nothing keeps it.
func (c WorktreeCheck) Removable() bool { return c.Condition != "" && len(c.Blockers) == 0 }

func (c *WorktreeCheck) block(code, detail string, files ...string) {
	c.Blockers = append(c.Blockers, WorktreeBlocker{Code: code, Detail: detail, Files: files})
}

func (c WorktreeCheck) blocked(code string) bool {
	return slices.ContainsFunc(c.Blockers, func(b WorktreeBlocker) bool { return b.Code == code })
}

// wtItem is a check with what the run needs to act on it.
type wtItem struct {
	WorktreeCheck
	x    store.Session
	meta agentd.Meta
	lead bool
	// bases are what a Claude Code worktree's commits are compared with.
	bases []string
}

// WorktreeRun is one auto-clean run in the history.
type WorktreeRun struct {
	Time time.Time `json:"time"`
	// Trigger: "auto" (the Hub's loop) or "manual" (Clean up now).
	Trigger string          `json:"trigger"`
	Removed []WorktreeCheck `json:"removed"`
	Blocked []WorktreeCheck `json:"blocked"`
}

const (
	historyKey  = "worktree/history"
	pinKey      = "worktree/pin/"      // + session
	pinPathKey  = "worktree/pin-path/" // + path of a worktree with no session
	setupKeyPre = "project/setup/"     // + project id
)

// pinned says whether the person pinned the worktree of session, or the
// one at path.
func (svc *Svc) pinned(session, path string) bool {
	h := svc.h
	if session != "" {
		if v, err := h.Store().GetKV(pinKey + session); err == nil && v == "1" {
			return true
		}
	}
	if path != "" {
		if v, err := h.Store().GetKV(pinPathKey + realDir(path)); err == nil && v == "1" {
			return true
		}
	}
	return false
}

// PinWorktree pins (on) or unpins the worktree of session, or else the
// one at path.
func (svc *Svc) PinWorktree(session, path string, on bool) error {
	h := svc.h
	key := pinKey + session
	if session == "" {
		if path == "" {
			return team.BadRequest(errors.New("name a session or a path"))
		}
		key = pinPathKey + realDir(path)
	} else if _, err := h.Manager().Session(session); err != nil {
		return team.NotFound(err)
	}
	if !on {
		return h.Store().DeleteKV(key)
	}
	return h.Store().PutKV(key, "1")
}

// WorktreeHistory is the last runs, newest first.
func (svc *Svc) WorktreeHistory() []WorktreeRun {
	h := svc.h
	var runs []WorktreeRun
	if v, err := h.Store().GetKV(historyKey); err == nil {
		_ = json.Unmarshal([]byte(v), &runs)
	}
	if runs == nil {
		runs = []WorktreeRun{}
	}
	return runs
}

// record adds a run to the history: a manual run always, the loop's when
// it removed something or what it was kept from changed since the last.
func (svc *Svc) record(run WorktreeRun) {
	h := svc.h
	runs := svc.WorktreeHistory()
	if run.Trigger != "manual" && len(run.Removed) == 0 {
		if len(run.Blocked) == 0 {
			return
		}
		for _, r := range runs {
			if r.Trigger == "manual" && len(r.Removed) == 0 {
				continue
			}
			if blockSig(r.Blocked) == blockSig(run.Blocked) {
				return
			}
			break
		}
	}
	runs = append([]WorktreeRun{run}, runs...)
	if len(runs) > historyMax {
		runs = runs[:historyMax]
	}
	b, _ := json.Marshal(runs)
	_ = h.Store().PutKV(historyKey, string(b))
}

func blockSig(cs []WorktreeCheck) string {
	var b strings.Builder
	for _, c := range cs {
		b.WriteString(c.Path)
		for _, x := range c.Blockers {
			b.WriteString("|" + x.Code)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// lastActive is a session's worktree's last activity: its session's
// last change, its HEAD's commit, an auto-merge of it.
func (svc *Svc) lastActive(x store.Session, meta agentd.Meta) time.Time {
	h := svc.h
	t := meta.Updated
	if ht := worktree.HeadTime(meta.Worktree); ht.After(t) {
		t = ht
	}
	if rec := h.MergeRecordOf(x.ID); rec != nil && rec.Time.After(t) {
		t = rec.Time
	}
	return t
}

// matchCleanup fills c.Matches and c.Rule: unmerged and changes from its
// inspection (unmerged < 0: not known), member for CleanupMemberMerged,
// commits its own commit count (-1: not known).
func matchCleanup(c *WorktreeCheck, rules *team.CleanupConditions, now time.Time, member bool, unmerged, changes, commits int) {
	idle := now.Sub(c.LastActive)
	if c.LastActive.IsZero() || idle < QuietFor {
		return
	}
	add := func(rule string) {
		c.Matches = append(c.Matches, rule)
		if c.Condition == "" && rules.On(rule) {
			c.Condition = rule
		}
	}
	if member {
		add(team.CleanupMemberMerged)
	}
	if unmerged == 0 {
		add(team.CleanupMerged)
	}
	if commits == 0 && changes == 0 && idle >= UnchangedFor {
		add(team.CleanupUnchanged)
	}
	if idle >= InactiveFor {
		add(team.CleanupInactive)
	}
}

// lostIgnored blocks c on the git-ignored files only its folder has.
func lostIgnored(c *WorktreeCheck) {
	lost, err := worktree.LostIgnored(c.Path)
	switch {
	case err != nil:
		c.block(BlockUnknown, err.Error())
	case len(lost) > 0:
		c.block(BlockIgnored, fmt.Sprintf("%d git-ignored files only it has", len(lost)), team.ClipList(lost, 20)...)
	}
}

// scanWorktrees checks every worktree on this machine that a condition could
// take at now: sessions' worktrees Paddock made, and Claude Code's own
// worktrees of the same repositories. live counts the existing worktrees
// of each team (teamKey); referenced says whether a session other than id
// works at or under path.
func (svc *Svc) scanWorktrees(ctx context.Context, now time.Time, rules *team.CleanupConditions) (items []*wtItem, repos map[string]bool, live map[string]int, referenced func(id, path string) bool, sleeping map[string]int) {
	h := svc.h
	repos, live, sleeping = map[string]bool{}, map[string]int{}, map[string]int{}
	type place struct{ id, path string }
	var places []place
	metas := map[string]agentd.Meta{}
	worktrees := map[string]bool{}
	if ms, err := h.Manager().Sessions(); err == nil {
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
			if m.Worktree != "" {
				worktrees[realDir(m.Worktree)] = true
			}
			if m.Repo != "" {
				repos[m.Repo] = true
			}
		}
	}
	referenced = func(id, path string) bool {
		for _, p := range places {
			if p.id != id && team.Inside(path, p.path) {
				return true
			}
		}
		return false
	}
	all, err := h.Store().AllSessions()
	if err != nil {
		return nil, repos, live, referenced, sleeping
	}
	leads := map[string]string{} // team -> lead
	if teams, err := h.Store().Teams(); err == nil {
		for _, t := range teams {
			leads[t.ID] = t.Lead
		}
	}
	for _, x := range all {
		if m, ok := metas[x.ID]; ok && m.Node == "" && m.Worktree != "" && x.Status != "handed_off" {
			if _, err := os.Stat(m.Worktree); err == nil {
				live[teamKey(x)]++
				if team.Exited(m) {
					sleeping[m.Repo]++
				}
			}
		}
	}
	for _, x := range all {
		meta, ok := metas[x.ID]
		if !ok || x.Kind != store.KindAgent || x.Role == team.RoleHistory || x.Status == "handed_off" ||
			meta.Node != "" || meta.Worktree == "" || meta.Repo == "" || !worktree.IsRepo(meta.Worktree) {
			continue
		}
		wt, err := worktree.Owned(meta.Repo, meta.Worktree, h.Manager().WorktreeDir())
		if err != nil {
			continue
		}
		it := &wtItem{x: x, meta: meta}
		it.WorktreeCheck = WorktreeCheck{Session: x.ID, Name: team.FirstNonEmpty(x.Name, x.Title, x.ID), Kind: "paddock",
			Repo: meta.Repo, Path: meta.Worktree, Branch: meta.Branch, LastActive: svc.lastActive(x, meta)}
		if now.Sub(it.LastActive) < QuietFor {
			continue // no rule may take it yet: not worth a look
		}
		it.lead = x.Team == "" || leads[x.Team] == x.ID || x.Parent == ""
		w := h.InspectWorktree(ctx, x, meta)
		it.Branch = team.FirstNonEmpty(w.Branch, it.Branch)
		unmerged, commits := -1, -1
		if w.Error == "" {
			unmerged = w.Unmerged
			if n, ok := worktree.Commits(meta.Repo, it.Branch); ok {
				commits = n
			}
		}
		member := false
		if !it.lead {
			if rec := h.MergeRecordOf(x.ID); rec != nil && rec.State == team.MergeMerged && (rec.Branch == "" || rec.Branch == it.Branch) {
				member = true
			}
		}
		matchCleanup(&it.WorktreeCheck, rules, now, member, unmerged, w.Changes, commits)
		if len(it.Matches) == 0 {
			continue
		}
		// The blockers.
		if !team.Exited(meta) {
			it.block(BlockRunning, meta.Status)
		} else if ts, err := h.Manager().Terminals(ctx, x.ID); err == nil && slices.ContainsFunc(ts, func(t agentd.TermInfo) bool { return t.Running }) {
			it.block(BlockTerminal, "")
		}
		if w.Error != "" {
			it.block(BlockUnknown, w.Error)
		} else {
			if w.Changes > 0 {
				it.block(BlockChanges, fmt.Sprintf("%d files", w.Changes))
			}
			if w.Unmerged > 0 {
				it.block(BlockUnmerged, fmt.Sprintf("%d commits", w.Unmerged))
			}
			lostIgnored(&it.WorktreeCheck)
		}
		if wt.Locked {
			it.block(BlockLocked, wt.LockReason)
		}
		if referenced(x.ID, meta.Worktree) {
			it.block(BlockInUse, "")
		}
		if svc.unsavedDeliverables(x.ID, meta.Worktree) {
			it.block(BlockDeliverables, "")
		}
		if svc.pinned(x.ID, meta.Worktree) {
			it.block(BlockPinned, "")
		}
		items = append(items, it)
	}
	// Claude Code's own worktrees: only the opt-in conditions.
	optIn := &team.CleanupConditions{}
	for _, rule := range team.CleanupOrder[1:] {
		on := rules.On(rule)
		p, _ := optIn.Field(rule)
		*p = &on
	}
	f := false
	optIn.MemberMerged = &f
	for repo := range repos {
		list, err := worktree.ClaudeWorktrees(repo)
		if err != nil {
			continue
		}
		top := repo
		if l, err := worktree.List(repo); err == nil && len(l) > 0 {
			top = l[0].Path
		}
		bases := []string{}
		for _, b := range []string{worktree.DefaultBranch(top), worktree.CurrentBranch(top)} {
			if b != "" && !slices.Contains(bases, b) {
				bases = append(bases, b)
			}
		}
		for _, wt := range list {
			if worktrees[realDir(wt.Path)] {
				continue // a session's: checked above
			}
			it := &wtItem{bases: bases}
			it.WorktreeCheck = WorktreeCheck{Name: team.FirstNonEmpty(strings.TrimPrefix(wt.Branch, worktree.ClaudeBranch), wt.Path), Kind: "claude",
				Repo: top, Path: wt.Path, Branch: wt.Branch, LastActive: worktree.HeadTime(wt.Path)}
			if fi, err := os.Stat(wt.Path); err == nil && fi.ModTime().After(it.LastActive) {
				it.LastActive = fi.ModTime()
			}
			if now.Sub(it.LastActive) < QuietFor {
				continue
			}
			in, ierr := worktree.Inspect(wt.Path, bases, nil)
			unmerged, commits := -1, -1
			if ierr == nil {
				unmerged = in.Unmerged
				if n, ok := worktree.Commits(top, wt.Branch); ok {
					commits = n
				}
			}
			matchCleanup(&it.WorktreeCheck, optIn, now, false, unmerged, in.Changes, commits)
			if len(it.Matches) == 0 {
				continue
			}
			if wt.Locked {
				it.block(BlockLocked, team.FirstNonEmpty(wt.LockReason, "locked by git"))
			}
			switch pids, err := worktree.ProcessesIn(wt.Path); {
			case err != nil:
				it.block(BlockLocked, err.Error())
			case len(pids) > 0:
				it.block(BlockLocked, fmt.Sprintf("%d processes work in it", len(pids)))
			}
			if ierr != nil {
				it.block(BlockUnknown, ierr.Error())
			} else {
				if in.Changes > 0 {
					it.block(BlockChanges, fmt.Sprintf("%d files", in.Changes))
				}
				if in.Unmerged > 0 {
					it.block(BlockUnmerged, fmt.Sprintf("%d commits", in.Unmerged))
				}
				lostIgnored(&it.WorktreeCheck)
			}
			if referenced("", wt.Path) {
				it.block(BlockInUse, "")
			}
			if svc.pinned("", wt.Path) {
				it.block(BlockPinned, "")
			}
			items = append(items, it)
		}
	}
	// Members first, so a lead's turn sees them gone.
	slices.SortStableFunc(items, func(a, b *wtItem) int {
		switch {
		case a.lead == b.lead:
			return 0
		case a.lead:
			return 1
		}
		return -1
	})
	return items, repos, live, referenced, sleeping
}

func realDir(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// applyCleanup runs the conditions at now: removes what they take (dry:
// only says so) and returns every worktree they looked at.
func (svc *Svc) applyCleanup(ctx context.Context, now time.Time, dry bool) (checks []WorktreeCheck, repos map[string]bool, referenced func(id, path string) bool) {
	h := svc.h
	rules := h.ReclaimSettingsNow().Cleanup
	items, repos, live, referenced, sleeping := svc.scanWorktrees(ctx, now, rules)
	for repo, n := range sleeping {
		if n > ManySleeping && !dry {
			h.Log().Warn("housekeeping: many sleeping worktrees", "repo", repo, "count", n)
		}
	}
	for _, it := range items {
		// A lead's branch is its members' base: it goes after theirs.
		if it.Kind == "paddock" && it.lead && it.x.Team != "" && live[teamKey(it.x)] > 1 {
			it.block(BlockTeam, fmt.Sprintf("%d other worktrees of its team", live[teamKey(it.x)]-1))
		}
		if !it.Removable() {
			checks = append(checks, it.WorktreeCheck)
			continue
		}
		if dry {
			live[teamKey(it.x)]--
			checks = append(checks, it.WorktreeCheck)
			continue
		}
		if err := svc.removeChecked(it); err != nil {
			it.Error = err.Error()
			h.Log().Warn("housekeeping: remove a worktree", "session", it.Session, "path", it.Path, "err", err)
		} else {
			it.Removed = true
			if it.Kind == "paddock" {
				live[teamKey(it.x)]--
			}
			h.Log().Info("housekeeping: removed a worktree and its branch", "rule", it.Condition, "kind", it.Kind,
				"session", it.Session, "name", it.Name, "path", it.Path, "branch", it.Branch, "last_active", it.LastActive)
			if it.x.Team != "" {
				h.TeamEvent(it.x.Team, "worktree_removed", map[string]string{"session": it.Session, "path": it.Path, "branch": it.Branch, "why": it.Condition})
			}
		}
		checks = append(checks, it.WorktreeCheck)
	}
	return checks, repos, referenced
}

// removeChecked removes a worktree the conditions took, after checking once
// more that it is one Paddock may remove and, for a session's, that its
// agent has not come back meanwhile. All its commits are on a base (a
// blocker otherwise), so its branch goes too.
func (svc *Svc) removeChecked(it *wtItem) error {
	h := svc.h
	if it.Kind == "claude" {
		if _, err := worktree.ClaudeOwned(it.Repo, it.Path); err != nil {
			return err
		}
		if pids, err := worktree.ProcessesIn(it.Path); err != nil || len(pids) > 0 {
			return errors.New("a process works in it")
		}
		in, err := worktree.Inspect(it.Path, it.bases, nil)
		if err := stillClean(it.Path, in.Changes, in.Unmerged, err); err != nil {
			return err
		}
		return worktree.Remove(it.Repo, it.Path, true)
	}
	if _, err := worktree.Owned(it.Repo, it.Path, h.Manager().WorktreeDir()); err != nil {
		return err
	}
	m, err := h.Manager().Session(it.Session)
	if err != nil || !team.Exited(m) {
		return errors.New("its agent is up again")
	}
	w := h.InspectWorktree(context.Background(), it.x, m)
	var werr error
	if w.Error != "" {
		werr = errors.New(w.Error)
	}
	if err := stillClean(it.Path, w.Changes, w.Unmerged, werr); err != nil {
		return err
	}
	return worktree.Remove(it.Repo, it.Path, true)
}

// stillClean checks, right before a condition removes the worktree at path
// with --force and deletes its branch, that nothing in it changed since
// the scan: no uncommitted file, no commit on no base, no git-ignored file
// only it has.
func stillClean(path string, changes, unmerged int, err error) error {
	switch {
	case err != nil:
		return fmt.Errorf("its state is unknown now: %w", err)
	case changes > 0:
		return fmt.Errorf("it has %d uncommitted files now", changes)
	case unmerged > 0:
		return fmt.Errorf("it has %d commits on no base now", unmerged)
	}
	lost, err := worktree.LostIgnored(path)
	if err != nil {
		return fmt.Errorf("its state is unknown now: %w", err)
	}
	if len(lost) > 0 {
		return fmt.Errorf("it has git-ignored files only it has now: %s", strings.Join(team.ClipList(lost, 8), ", "))
	}
	return nil
}

// WorktreePreview is GET /v1/housekeeping/worktrees/preview: what the
// conditions would do now.
type WorktreePreview struct {
	AutoClean bool                    `json:"auto_clean"`
	Cleanup   *team.CleanupConditions `json:"rules"`
	// Worktrees are those a condition (on or off) meets: Removable ones would
	// go now, the others say what keeps them.
	Worktrees []WorktreeCheck `json:"worktrees"`
}

// PreviewWorktrees says what the conditions would remove now and what keeps
// the rest, removing nothing.
func (svc *Svc) PreviewWorktrees(ctx context.Context, now time.Time) WorktreePreview {
	h := svc.h
	housekeepMu.Lock()
	defer housekeepMu.Unlock()
	s := h.ReclaimSettingsNow()
	checks, _, _ := svc.applyCleanup(ctx, now, true)
	if checks == nil {
		checks = []WorktreeCheck{}
	}
	return WorktreePreview{AutoClean: s.AutoCleanOn(), Cleanup: s.Cleanup.Resolved(), Worktrees: checks}
}

// ---- the person's own actions on a conversation's worktree ----

// WorktreeState is a session's worktree as GET /v1/sessions/{id}/worktree
// says.
type WorktreeState struct {
	Session string `json:"session"`
	Path    string `json:"path"`
	Branch  string `json:"branch,omitempty"`
	// Exists: the folder is there (false: archived or deleted);
	// BranchExists: its branch is.
	Exists       bool `json:"exists"`
	BranchExists bool `json:"branch_exists"`
	Pinned       bool `json:"pinned"`
	// What removing the folder would lose: uncommitted files, commits on
	// no base, git-ignored files only it has.
	Changes  int      `json:"changes"`
	Unmerged int      `json:"unmerged"`
	Lost     []string `json:"lost,omitempty"`
	// Others are the other conversations that work in it (a hand-off's
	// history left out): removing it takes their folder too.
	Others []string `json:"others,omitempty"`
	Error  string   `json:"error,omitempty"`
}

// sessionWorktree is a session's worktree on this machine, or why there
// is none.
func (svc *Svc) sessionWorktree(id string) (store.Session, agentd.Meta, error) {
	h := svc.h
	meta, err := h.Manager().Session(id)
	if err != nil {
		return store.Session{}, meta, team.NotFound(err)
	}
	x, err := h.Store().Session(id)
	if err != nil {
		x = store.Session{ID: id}
	}
	switch {
	case meta.Worktree == "" || meta.Repo == "":
		return x, meta, team.BadRequest(errors.New("this conversation has no worktree of its own"))
	case meta.Node != "":
		return x, meta, team.BadRequest(fmt.Errorf("its worktree is on %s", meta.Node))
	}
	return x, meta, nil
}

// WorktreeStateOf is a session's worktree's state.
func (svc *Svc) WorktreeStateOf(ctx context.Context, id string) (WorktreeState, error) {
	x, meta, err := svc.sessionWorktree(id)
	if err != nil {
		return WorktreeState{}, err
	}
	return svc.worktreeState(ctx, x, meta), nil
}

func (svc *Svc) worktreeState(ctx context.Context, x store.Session, meta agentd.Meta) WorktreeState {
	h := svc.h
	st := WorktreeState{Session: x.ID, Path: meta.Worktree, Branch: meta.Branch, Pinned: svc.pinned(x.ID, meta.Worktree)}
	if _, err := os.Stat(meta.Worktree); err == nil {
		st.Exists = true
		w := h.InspectWorktree(ctx, x, meta)
		st.Branch = team.FirstNonEmpty(w.Branch, st.Branch)
		st.Changes, st.Unmerged, st.Error = w.Changes, w.Unmerged, w.Error
		if lost, err := worktree.LostIgnored(meta.Worktree); err == nil {
			st.Lost = lost
		} else if st.Error == "" {
			st.Error = err.Error()
		}
	} else {
		bases, cps := h.Bases(x, meta)
		if n, ok := worktree.BranchUnmerged(meta.Repo, st.Branch, bases, cps); ok {
			st.Unmerged = n
		} else if worktree.BranchExists(meta.Repo, st.Branch) {
			st.Error = "no branch to compare it with"
		}
	}
	st.BranchExists = worktree.BranchExists(meta.Repo, st.Branch)
	st.Others, _ = svc.othersIn(x.ID, meta.Worktree)
	return st
}

// othersIn lists the sessions other than id on this machine whose folder
// is path or inside it, but for the hand-off history of a conversation
// (it is only read); busy is set when one of them is not stopped.
func (svc *Svc) othersIn(id, path string) (others []string, busy bool) {
	h := svc.h
	ms, err := h.Manager().Sessions()
	if err != nil {
		return nil, false
	}
	for _, m := range ms {
		if m.ID == id || m.Node != "" || !team.Inside(path, m.Worktree) && !team.Inside(path, m.Dir) {
			continue
		}
		if !team.Exited(m) {
			busy = true
		}
		if x, err := h.Store().Session(m.ID); err == nil && (x.Status == "handed_off" || x.Role == team.RoleHistory) && team.Exited(m) {
			continue
		}
		others = append(others, m.ID)
	}
	return others, busy
}

// readyToRemove checks that a session's worktree folder may go now: one
// Paddock made, its agent not at work (an idle one is stopped first) and
// no terminal of it running.
func (svc *Svc) readyToRemove(ctx context.Context, x store.Session, meta agentd.Meta) error {
	h := svc.h
	if _, err := worktree.Owned(meta.Repo, meta.Worktree, h.Manager().WorktreeDir()); err != nil {
		return err
	}
	switch meta.Status {
	case agentd.StatusRunning, agentd.StatusWaiting, agentd.StatusStarting, agentd.StatusTerminal:
		return team.Conflict(errors.New("its agent is at work: stop it first"))
	}
	if ts, err := h.Manager().Terminals(ctx, x.ID); err == nil && slices.ContainsFunc(ts, func(t agentd.TermInfo) bool { return t.Running }) {
		return team.Conflict(errors.New("a terminal of it is open: close it first"))
	}
	if _, busy := svc.othersIn(x.ID, meta.Worktree); busy {
		return team.Conflict(errors.New("another conversation is at work in it: stop it first"))
	}
	if meta.Status == agentd.StatusIdle {
		if err := h.Manager().StopIdleSession(ctx, x.ID); err != nil {
			return err
		}
	}
	return nil
}

// loses says what removing the folder of st loses, "" for nothing.
func (st WorktreeState) loses(withBranch bool) string {
	var parts []string
	if st.Error != "" {
		parts = append(parts, "an unknown state ("+st.Error+")")
	}
	if st.Changes > 0 {
		parts = append(parts, fmt.Sprintf("%d uncommitted files", st.Changes))
	}
	if len(st.Lost) > 0 {
		parts = append(parts, "git-ignored files only it has: "+strings.Join(team.ClipList(st.Lost, 8), ", "))
	}
	if withBranch && st.Unmerged > 0 {
		parts = append(parts, fmt.Sprintf("%d commits on no other branch", st.Unmerged))
	}
	if len(st.Others) > 0 {
		parts = append(parts, fmt.Sprintf("the folder of %d other conversations", len(st.Others)))
	}
	return strings.Join(parts, "; ")
}

// ArchiveWorktree removes a conversation's worktree folder and keeps its
// branch and the conversation: opening it again makes the folder again
// from the branch. It is refused, unless confirm, when the folder holds
// what the branch does not (uncommitted files, git-ignored files only it
// has).
func (svc *Svc) ArchiveWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error) {
	h := svc.h
	housekeepMu.Lock()
	defer housekeepMu.Unlock()
	x, meta, err := svc.sessionWorktree(id)
	if err != nil {
		return WorktreeState{}, err
	}
	if _, err := os.Stat(meta.Worktree); err != nil {
		return svc.worktreeState(ctx, x, meta), team.Conflict(errors.New("its worktree is already archived"))
	}
	st := svc.worktreeState(ctx, x, meta)
	if why := st.loses(false); why != "" && !confirm {
		return st, team.Conflict(fmt.Errorf("archiving it would lose %s: confirm to archive anyway", why))
	}
	if err := svc.readyToRemove(ctx, x, meta); err != nil {
		return st, err
	}
	if err := worktree.Remove(meta.Repo, meta.Worktree, false); err != nil {
		return st, err
	}
	h.Log().Info("archived a worktree", "session", id, "path", meta.Worktree, "branch", st.Branch)
	if x.Team != "" {
		h.TeamEvent(x.Team, "worktree_removed", map[string]string{"session": id, "path": meta.Worktree, "branch": st.Branch, "why": "archived"})
	}
	return svc.worktreeState(ctx, x, meta), nil
}

// DeleteWorktree removes a conversation's worktree folder and its branch;
// the conversation stays. It is refused, unless confirm, when the branch
// has commits on no base or the folder holds what the branch does not.
func (svc *Svc) DeleteWorktree(ctx context.Context, id string, confirm bool) (WorktreeState, error) {
	h := svc.h
	housekeepMu.Lock()
	defer housekeepMu.Unlock()
	x, meta, err := svc.sessionWorktree(id)
	if err != nil {
		return WorktreeState{}, err
	}
	st := svc.worktreeState(ctx, x, meta)
	if !st.Exists && !st.BranchExists {
		return st, team.Conflict(errors.New("its worktree and branch are already gone"))
	}
	if st.BranchExists && svc.baseBranch(x, meta, st.Branch) {
		return st, team.Conflict(fmt.Errorf("%s is a branch other work is based on: it is not deleted", st.Branch))
	}
	if why := st.loses(true); why != "" && !confirm {
		return st, team.Conflict(fmt.Errorf("deleting it would lose %s: confirm to delete anyway", why))
	}
	if st.Exists {
		if err := svc.readyToRemove(ctx, x, meta); err != nil {
			return st, err
		}
		if err := worktree.Remove(meta.Repo, meta.Worktree, false); err != nil {
			return st, err
		}
	}
	if st.BranchExists {
		if err := worktree.DeleteBranch(meta.Repo, st.Branch); err != nil {
			return svc.worktreeState(ctx, x, meta), err
		}
	}
	h.Log().Info("deleted a worktree and its branch", "session", id, "path", meta.Worktree, "branch", st.Branch, "unmerged", st.Unmerged)
	if x.Team != "" {
		h.TeamEvent(x.Team, "worktree_removed", map[string]string{"session": id, "path": meta.Worktree, "branch": st.Branch, "why": "deleted"})
	}
	return svc.worktreeState(ctx, x, meta), nil
}

// baseBranch says whether branch is one a conversation's worktree must
// never take with it: the repository's default branch, the branch its main
// checkout is on, or one of the session's bases.
func (svc *Svc) baseBranch(x store.Session, meta agentd.Meta, branch string) bool {
	h := svc.h
	top := meta.Repo
	if l, err := worktree.List(meta.Repo); err == nil && len(l) > 0 {
		top = l[0].Path
	}
	bases, _ := h.Bases(x, meta)
	bases = append(bases, worktree.DefaultBranch(top), worktree.CurrentBranch(top), meta.RepoBranch)
	return slices.Contains(bases, branch)
}

// ---- a project's setup ----

// ProjectSetup is a project's worktree setup: Command runs once in each
// new worktree of it (its output goes to the Hub's log).
type ProjectSetup struct {
	Command string `json:"command"`
}

func (svc *Svc) projectSetup(id string) ProjectSetup {
	h := svc.h
	v, _ := h.Store().GetKV(setupKeyPre + id)
	return ProjectSetup{Command: v}
}

// SetProjectSetup saves a project's setup command ("" none).
func (svc *Svc) SetProjectSetup(id string, s ProjectSetup) (ProjectSetup, error) {
	h := svc.h
	if _, err := h.Store().Project(id); err != nil {
		return ProjectSetup{}, team.NotFound(err)
	}
	s.Command = strings.TrimSpace(s.Command)
	if len(s.Command) > 4096 {
		return s, team.BadRequest(errors.New("the setup command is too long"))
	}
	if s.Command == "" {
		return s, h.Store().DeleteKV(setupKeyPre + id)
	}
	return s, h.Store().PutKV(setupKeyPre+id, s.Command)
}

// setupCommandFor is the setup command of the project whose repository's
// main checkout is repo ("" when none): agentd runs it in a new worktree.
func (svc *Svc) setupCommandFor(repo string) string {
	h := svc.h
	ps, err := h.Store().Projects()
	if err != nil {
		return ""
	}
	want := realDir(repo)
	for _, p := range ps {
		if p.Repo != "" && realDir(p.Repo) == want {
			if s := svc.projectSetup(p.ID); s.Command != "" {
				return s.Command
			}
		}
	}
	return ""
}

// worktreeRoutes:
//
//	GET  /v1/housekeeping/worktrees/preview   WorktreePreview: what the conditions would do now
//	GET  /v1/housekeeping/worktrees/history   {runs: [WorktreeRun]}: the last runs
//	PUT  /v1/housekeeping/worktrees/pin       {path, pinned}: pin a worktree with no session
//	GET  /v1/sessions/{id}/worktree           WorktreeState
//	POST /v1/sessions/{id}/worktree/archive   {confirm} → WorktreeState
//	POST /v1/sessions/{id}/worktree/delete    {confirm} → WorktreeState
//	PUT  /v1/sessions/{id}/worktree/pin       {pinned} → WorktreeState
//	GET|PUT /v1/projects/{id}/setup           ProjectSetup (GET: with its last run)
//	GET  /v1/projects/{id}/worktrees          ProjectWorktrees (projwt.go)
//	GET|PUT /v1/projects/{id}/settings        ProjectSettings (xteam.go)
func (svc *Svc) worktreeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/housekeeping/worktrees/preview", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, svc.PreviewWorktrees(context.WithoutCancel(r.Context()), time.Now()), nil)
	})
	mux.HandleFunc("GET /v1/housekeeping/worktrees/history", func(w http.ResponseWriter, r *http.Request) {
		team.Reply(w, map[string][]WorktreeRun{"runs": svc.WorktreeHistory()}, nil)
	})
	mux.HandleFunc("PUT /v1/housekeeping/worktrees/pin", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path   string `json:"path"`
			Pinned bool   `json:"pinned"`
		}
		if !team.Decode(w, r, &req) {
			return
		}
		team.Reply(w, map[string]bool{"pinned": req.Pinned}, svc.PinWorktree("", req.Path, req.Pinned))
	})
	mux.HandleFunc("GET /v1/sessions/{id}/worktree", func(w http.ResponseWriter, r *http.Request) {
		v, err := svc.WorktreeStateOf(r.Context(), r.PathValue("id"))
		team.Reply(w, v, err)
	})
	confirmed := func(w http.ResponseWriter, r *http.Request) (bool, bool) {
		var req struct {
			Confirm bool `json:"confirm"`
		}
		if r.Body != nil && r.ContentLength != 0 && !team.Decode(w, r, &req) {
			return false, false
		}
		return req.Confirm, true
	}
	mux.HandleFunc("POST /v1/sessions/{id}/worktree/archive", func(w http.ResponseWriter, r *http.Request) {
		c, ok := confirmed(w, r)
		if !ok {
			return
		}
		v, err := svc.ArchiveWorktree(context.WithoutCancel(r.Context()), r.PathValue("id"), c)
		team.Reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/worktree/delete", func(w http.ResponseWriter, r *http.Request) {
		c, ok := confirmed(w, r)
		if !ok {
			return
		}
		v, err := svc.DeleteWorktree(context.WithoutCancel(r.Context()), r.PathValue("id"), c)
		team.Reply(w, v, err)
	})
	mux.HandleFunc("PUT /v1/sessions/{id}/worktree/pin", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Pinned bool `json:"pinned"`
		}
		if !team.Decode(w, r, &req) {
			return
		}
		id := r.PathValue("id")
		if err := svc.PinWorktree(id, "", req.Pinned); err != nil {
			team.Reply(w, nil, err)
			return
		}
		v, err := svc.WorktreeStateOf(r.Context(), id)
		team.Reply(w, v, err)
	})
	mux.HandleFunc("GET /v1/projects/{id}/setup", func(w http.ResponseWriter, r *http.Request) {
		v, err := svc.projectSetupState(r.PathValue("id")) // projwt.go: with its last run
		team.Reply(w, v, err)
	})
	svc.projectWorktreeRoutes(mux) // projwt.go: GET /v1/projects/{id}/worktrees
	mux.HandleFunc("PUT /v1/projects/{id}/setup", func(w http.ResponseWriter, r *http.Request) {
		var s ProjectSetup
		if !team.Decode(w, r, &s) {
			return
		}
		v, err := svc.SetProjectSetup(r.PathValue("id"), s)
		team.Reply(w, v, err)
	})
}
