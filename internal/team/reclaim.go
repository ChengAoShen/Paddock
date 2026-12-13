package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// Reclaiming what finished team members hold.
//
// A member a lead delegated to is a session of its own: an agent process
// and, in a repository, a worktree. When it has finished nothing else
// ends them, so a lead that delegated to ten leaves ten idle processes and
// ten checkouts. Two things reclaim them:
//
//   - the idle stop: a member (not a lead, not the secretary or an
//     advisor, not a conversation the person made) that has been idle for
//     the configured time (ReclaimSettings, default 30 minutes) with
//     nothing pending is stopped with agentd's reason "idle": its process
//     ends, its conversation stays, and the next message to it (from its
//     lead, a teammate, a review or the person) resumes it;
//   - the clean action (CleanWorktrees): worktrees are never removed on
//     their own. The person is shown each finished member's worktree with
//     what removing it would lose, and removes those they tick; only a
//     clean and fully merged one is ticked by default. Purging a deleted
//     conversation removes its worktree only when it is clean and merged.

const reclaimKey = "reclaim/settings"

// DefaultIdleStop is how long a finished member stays up idle.
const DefaultIdleStop = 30 * time.Minute

const defaultMaxIdleAlive = 4

// ReclaimSettings are the Hub's settings for idle members
// (GET/PUT /v1/reclaim).
type ReclaimSettings struct {
	// IdleMinutes: a member idle this long is stopped; 0 never. Nil (not
	// set) is the default, 30.
	IdleMinutes *int `json:"idle_minutes,omitempty"`
	// MaxIdleAlive caps idle reclaimable agents across the Hub. Nil is 4.
	// Zero disables the cap.
	MaxIdleAlive *int `json:"max_idle_alive,omitempty"`
	// AutoMerge: a delegated member's branch is merged into its lead's
	// when it reports done (automerge.go); nil (not set) is on. A team's
	// own setting wins.
	AutoMerge *bool `json:"auto_merge,omitempty"`
	// AutoClean: the worktree auto-clean rules run (housekeep.go,
	// wtlife.go); nil is on. Off, no rule runs.
	AutoClean *bool `json:"auto_clean,omitempty"`
	// Rules are the auto-clean rules (wtlife.go); one not set is its
	// default (only RuleMemberMerged on).
	Rules *WorktreeRules `json:"rules,omitempty"`
}

func (s ReclaimSettings) autoMerge() bool { return s.AutoMerge == nil || *s.AutoMerge }
func (s ReclaimSettings) autoClean() bool { return s.AutoClean == nil || *s.AutoClean }

// idle is the idle time after which a member stops; 0 for never.
func (s ReclaimSettings) idle() time.Duration {
	if s.IdleMinutes == nil {
		return DefaultIdleStop
	}
	return time.Duration(max(*s.IdleMinutes, 0)) * time.Minute
}

func (s ReclaimSettings) maxIdleAlive() int {
	if s.MaxIdleAlive == nil {
		return defaultMaxIdleAlive
	}
	return *s.MaxIdleAlive
}

func (h *Hub) reclaimSettings() ReclaimSettings {
	var s ReclaimSettings
	if v, err := h.db.GetKV(reclaimKey); err == nil {
		_ = json.Unmarshal([]byte(v), &s)
	}
	return s
}

// SetReclaimSettings saves the settings; what s leaves out stays as it was.
func (h *Hub) SetReclaimSettings(s ReclaimSettings) (ReclaimSettings, error) {
	old := h.reclaimSettings()
	if s.IdleMinutes == nil {
		s.IdleMinutes = old.IdleMinutes
	}
	if s.MaxIdleAlive == nil {
		s.MaxIdleAlive = old.MaxIdleAlive
	}
	if s.AutoMerge == nil {
		s.AutoMerge = old.AutoMerge
	}
	if s.AutoClean == nil {
		s.AutoClean = old.AutoClean
	}
	s.Rules = old.Rules.over(s.Rules)
	if s.IdleMinutes != nil && (*s.IdleMinutes < 0 || *s.IdleMinutes > 7*24*60) {
		return s, badRequest(errors.New("idle_minutes: 0 (never) to 10080 (a week)"))
	}
	if s.MaxIdleAlive != nil && (*s.MaxIdleAlive < 0 || *s.MaxIdleAlive > 100) {
		return s, badRequest(errors.New("max_idle_alive must be between 0 and 100"))
	}
	b, _ := json.Marshal(s)
	return s, h.db.PutKV(reclaimKey, string(b))
}

// reclaimable reports whether x is a member the idle stop may end: one a
// team started for a part of its work.
func (h *Hub) reclaimable(x store.Session, meta agentd.Meta) bool {
	if x.Kind != store.KindAgent || x.Team == "" || x.Status == "handed_off" || meta.Role != "" || meta.SideOf != "" {
		return false
	}
	switch x.Origin {
	case "delegate", originDelegateOnce, "versions", "review", "merge":
	default:
		return false // a lead, a fork, a split line, a conversation the person made
	}
	if t, err := h.db.Team(x.Team); err != nil || t.Lead == x.ID {
		return false
	}
	return true
}

// keepAwake is why an idle member is kept running at now ("" when it may
// be stopped), idle being the configured time.
func (h *Hub) keepAwake(ctx context.Context, x store.Session, meta agentd.Meta, now time.Time, idle time.Duration) string {
	switch {
	case idle > 0 && h.rulesOf(x.ID).Reclaim == ReclaimKeep:
		return "kept running"
	case meta.Status != agentd.StatusIdle:
		return "status " + meta.Status // running, waiting for an approval or an answer, starting, stopped
	case meta.Offline:
		return "offline"
	case meta.Goal != nil && (meta.Goal.State == agentd.GoalRunning || meta.Goal.State == agentd.GoalPaused):
		return "goal " + meta.Goal.State
	case meta.Allowance != nil:
		return "waiting for allowance"
	case len(meta.Queue) > 0 || meta.QueuePaused:
		return "queued prompts"
	case meta.View == "terminal":
		return "terminal mode"
	case now.Sub(meta.Updated) < idle:
		return "active recently"
	}
	for _, a := range h.m.Approvals() {
		if a.Session == x.ID {
			return "approval"
		}
	}
	h.mu.Lock()
	waiting := len(h.waiters[x.ID]) > 0
	h.mu.Unlock()
	if waiting {
		return "waiting for a message"
	}
	if in, err := h.db.Inbox(x.ID, true); err == nil && len(in) > 0 {
		return "unread messages"
	}
	if open, last := h.m.Viewed(x.ID); idle > 0 && (open || now.Sub(last) < idle) {
		return "opened"
	}
	if ts, err := h.m.Tasks(ctx, x.ID); err == nil {
		for _, t := range ts {
			if t.Status == agentd.TaskRunning || t.Status == agentd.TaskPaused {
				// a sub-agent or command it sent to the background still
				// runs: stopping it now would end that work too
				return "background task"
			}
		}
	}
	if ts, err := h.m.Terminals(ctx, x.ID); err == nil {
		for _, t := range ts {
			if t.Running {
				return "open terminal"
			}
		}
	}
	return ""
}

// A distinct origin persists the policy and keeps earlier delegates reusable.
const originDelegateOnce = "delegate_once"

func (h *Hub) closeCompletedMember(id string) bool {
	h.memberMu.Lock()
	defer h.memberMu.Unlock()
	x, err := h.db.Session(id)
	if err != nil || !h.sleepsWhenDone(x) || x.ReportStatus != "done" { // its policy, else its origin (drafts.go)
		return false
	}
	meta, err := h.m.Session(id)
	if err != nil || !h.reclaimable(x, meta) ||
		h.keepAwake(h.ctx, x, meta, time.Now(), 0) != "" {
		return false
	}
	if err := h.m.StopIdleSession(h.ctx, id); err != nil {
		return false
	}
	h.teamEvent(x.Team, "member_idle", map[string]string{"session": id, "name": x.Name})
	return true
}

type dismissResult struct {
	Closed    []string         `json:"closed"`
	Unmerged  []MemberWorktree `json:"unmerged"`
	Worktrees []MemberWorktree `json:"forced_worktrees,omitempty"`
	Errors    []string         `json:"errors,omitempty"`
}

func (h *Hub) dismiss(ctx context.Context, me store.Session, to string, force bool) (mcpbus.Result, error) {
	if me.Team == "" || strings.TrimSpace(to) == "" {
		return mcpbus.Errorf("name a teammate in your subtree, or use idle"), nil
	}
	to = strings.TrimSpace(to)
	all, err := h.db.TeamSessions(me.Team)
	if err != nil {
		return mcpbus.Result{}, err
	}
	rows := make(map[string]store.Session, len(all))
	for _, x := range all {
		rows[x.ID] = x
	}
	var matches []store.Session
	for _, x := range all {
		if x.ID == me.ID || x.Kind != store.KindAgent || x.Status == "handed_off" || x.Role == RoleHistory || x.Origin == "fork" {
			continue
		}
		if to != "idle" && to != x.ID && !strings.EqualFold(to, x.Name) {
			continue
		}
		for parent, remaining := x.Parent, len(all); parent != "" && remaining > 0; remaining-- {
			if parent == me.ID {
				matches = append(matches, x)
				break
			}
			parent = rows[parent].Parent
		}
	}
	if to != "idle" && len(matches) != 1 {
		return mcpbus.Errorf("expected one teammate %q in your subtree (use its session id)", to), nil
	}
	out := dismissResult{Closed: []string{}, Unmerged: []MemberWorktree{}}
	for _, x := range matches {
		meta, err := h.m.Session(x.ID)
		if err == nil && (!h.reclaimable(x, meta) || meta.Status == agentd.StatusStopped) {
			if to == "idle" || meta.Status == agentd.StatusStopped {
				continue
			}
			return mcpbus.Errorf("%s is unavailable for dismissal", x.Name), nil
		}
		if err == nil && to == "idle" && (meta.Offline || meta.Status != agentd.StatusIdle) {
			continue
		}
		forced := force && to != "idle"
		var before MemberWorktree
		if err == nil && forced && meta.Worktree != "" {
			before = h.inspectWorktree(ctx, x, meta)
		}
		if err == nil {
			err = h.m.StopMember(ctx, x.ID, forced)
		}
		if err != nil {
			if to != "idle" {
				return mcpbus.Errorf("cannot dismiss %s: %v", x.Name, err), nil
			}
			out.Errors = append(out.Errors, fmt.Sprintf("%s: %v", x.Name, err))
			continue
		}
		out.Closed = append(out.Closed, x.ID)
		h.teamEvent(x.Team, "member_idle", map[string]string{"session": x.ID, "name": x.Name})
		if meta.Worktree != "" {
			w := h.inspectWorktree(ctx, x, meta)
			if forced {
				out.Worktrees = append(out.Worktrees, before)
			}
			if w.Error != "" {
				out.Errors = append(out.Errors, fmt.Sprintf("%s (%s): %s", x.Name, w.Branch, w.Error))
			}
			if w.Unmerged > 0 {
				out.Unmerged = append(out.Unmerged, w)
			}
		}
	}
	return jsonResult(out), nil
}

// ReclaimIdle sleeps completed one-shot members, long-idle members and
// the oldest members over the Hub-wide idle cap. It returns their IDs.
func (h *Hub) ReclaimIdle(ctx context.Context, now time.Time) []string {
	settings := h.reclaimSettings()
	idle, idleCap := settings.idle(), settings.maxIdleAlive()
	teams, err := h.db.Teams()
	if err != nil {
		return nil
	}
	type candidate struct {
		id      string
		updated time.Time
	}
	var stopped []string
	var candidates []candidate
	for _, t := range teams {
		members, _ := h.db.TeamSessions(t.ID)
		for _, x := range members {
			if x.ReportStatus == "done" && h.sleepsWhenDone(x) && h.closeCompletedMember(x.ID) {
				stopped = append(stopped, x.ID)
			}
		}
		for _, x := range members {
			meta, err := h.m.Session(x.ID)
			if err != nil || !h.reclaimable(x, meta) {
				continue
			}
			if idle > 0 && h.keepAwake(ctx, x, meta, now, idle) == "" && h.stopIdleMember(ctx, x, idle) {
				stopped = append(stopped, x.ID)
				continue
			}
			if idleCap > 0 && h.canSleepUnderIdleCap(ctx, x, meta, now) {
				candidates = append(candidates, candidate{x.ID, meta.Updated})
			}
		}
	}
	if excess := len(candidates) - idleCap; idleCap > 0 && excess > 0 {
		slices.SortStableFunc(candidates, func(a, b candidate) int { return a.updated.Compare(b.updated) })
		for _, c := range candidates[:excess] {
			x, err := h.db.Session(c.id)
			if err != nil {
				continue
			}
			meta, err := h.m.Session(x.ID)
			if err == nil && meta.Updated.Equal(c.updated) && h.reclaimable(x, meta) &&
				h.canSleepUnderIdleCap(ctx, x, meta, now) && h.stopIdleMember(ctx, x, 0) {
				stopped = append(stopped, x.ID)
			}
		}
	}
	return stopped
}

func (h *Hub) canSleepUnderIdleCap(ctx context.Context, x store.Session, meta agentd.Meta, now time.Time) bool {
	return h.rulesOf(x.ID).Reclaim != ReclaimKeep && h.keepAwake(ctx, x, meta, now, 0) == ""
}

// sleepIdle stops a team's members that may sleep at now, idle being how
// long they must have been idle (0: any idle one); dryRun only lists them.
func (h *Hub) sleepIdle(ctx context.Context, team string, now time.Time, idle time.Duration, dryRun bool) []string {
	var out []string
	all, _ := h.db.TeamSessions(team)
	for _, x := range all {
		meta, err := h.m.Session(x.ID)
		if err != nil || !h.reclaimable(x, meta) {
			continue
		}
		if why := h.keepAwake(ctx, x, meta, now, idle); why != "" {
			continue
		}
		if dryRun || h.stopIdleMember(ctx, x, idle) {
			out = append(out, x.ID)
		}
	}
	return out
}

func (h *Hub) stopIdleMember(ctx context.Context, x store.Session, idle time.Duration) bool {
	if err := h.m.StopIdleSession(ctx, x.ID); err != nil {
		h.log.Info("idle stop", "session", x.ID, "err", err)
		return false
	}
	h.log.Info("stopped an idle team member", "session", x.ID, "name", x.Name, "idle", idle)
	h.teamEvent(x.Team, "member_idle", map[string]string{"session": x.ID, "name": x.Name})
	return true
}

// SleepIdleNow puts every member of a team that is idle with nothing
// pending to sleep at once, whatever the idle time (the person's "Stop
// idle agents"): as the idle stop does, its conversation, branch and
// worktree stay, and a message wakes it. dryRun lists them only.
func (h *Hub) SleepIdleNow(ctx context.Context, team string, dryRun bool) ([]string, error) {
	if _, err := h.db.Team(team); err != nil {
		return nil, notFound(err)
	}
	return h.sleepIdle(ctx, team, time.Now(), 0, dryRun), nil
}

// SleepAllIdleNow puts every idle reclaimable team member across all teams to
// sleep immediately, preserving conversations, branches, and worktrees while
// honoring every keepAwake guardrail (active work, approvals, background tasks,
// open terminals, unread inbox, etc.).
func (h *Hub) SleepAllIdleNow(ctx context.Context, dryRun bool) ([]string, error) {
	teams, err := h.db.Teams()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var out []string
	for _, t := range teams {
		out = append(out, h.sleepIdle(ctx, t.ID, now, 0, dryRun)...)
	}
	return out, nil
}

// reclaimLoop runs ReclaimIdle every minute until the Hub closes.
func (h *Hub) reclaimLoop() {
	defer close(h.reclaimed)
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case now := <-t.C:
			h.ReclaimIdle(h.ctx, now)
			h.reconcileBackground(h.ctx, now) // bgreconcile.go
		}
	}
}

// resuming holds the members being resumed (one resume each at a time).
var resuming sync.Map

type resumeKey struct {
	h  *Hub
	id string
}

// resumeIdle resumes a member the idle stop ended, for a message that
// came for it (the sweep hands the message over once it is up). It
// reports whether it did; a session the person stopped stays stopped.
func (h *Hub) resumeIdle(id string) bool {
	meta, err := h.m.Session(id)
	if err != nil || meta.Status != agentd.StatusStopped || meta.StopReason != agentd.StopIdle {
		return false
	}
	key := resumeKey{h, id}
	if _, busy := resuming.LoadOrStore(key, true); busy {
		return true
	}
	h.bg.Add(1)
	go func() {
		defer h.bg.Done()
		defer resuming.Delete(key)
		h.memberMu.Lock()
		defer h.memberMu.Unlock()
		meta, err := h.m.Session(id)
		if err != nil || meta.Status != agentd.StatusStopped || meta.StopReason != agentd.StopIdle {
			return
		}
		if _, err := h.m.Resume(h.ctx, id); err != nil {
			h.log.Warn("resume an idle team member", "session", id, "err", err)
		}
	}()
	return true
}

// ---- worktrees ----

// MemberWorktree is one member's worktree in the clean action.
type MemberWorktree struct {
	Session string `json:"session"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Branch  string `json:"branch,omitempty"`
	// Changes are its files with uncommitted changes and Unmerged its
	// commits on none of the bases (Bases: the branches compared with).
	Changes  int      `json:"changes"`
	Unmerged int      `json:"unmerged"`
	Bases    []string `json:"bases,omitempty"`
	// Safe: clean and merged, offered ticked. Blocked says why it cannot
	// be removed at all now: "running" (its agent is at work), "error"
	// (it could not be checked: Error).
	Safe    bool   `json:"safe"`
	Blocked string `json:"blocked,omitempty"`
	Error   string `json:"error,omitempty"`
	// Removed is set in the answer of a clean that removed it.
	Removed bool `json:"removed,omitempty"`
}

// CleanRequest is POST /v1/teams/{id}/worktrees/clean's body.
type CleanRequest struct {
	// DryRun only lists the worktrees and what removing each would lose.
	DryRun bool `json:"dry_run,omitempty"`
	// Remove are the sessions whose worktrees to remove. Not given: the
	// safe ones. One that is not safe is removed only when named here.
	Remove []string `json:"remove,omitempty"`
}

// CleanResult is the clean action's answer.
type CleanResult struct {
	Worktrees []MemberWorktree `json:"worktrees"`
}

// bases are the branches a member's work is merged into when it is
// finished: the branch of whoever gave it the task, the lead's, and the
// repository's branch it started from.
func (h *Hub) bases(x store.Session, meta agentd.Meta) (branches, checkpoints []string) {
	add := func(b string) {
		if b != "" && b != meta.Branch && !slices.Contains(branches, b) {
			branches = append(branches, b)
		}
	}
	if x.Parent != "" && x.Parent != x.ID {
		if p, err := h.m.Session(x.Parent); err == nil {
			add(p.Branch)
			add(p.RepoBranch)
		}
		checkpoints = append(checkpoints, x.Parent) // it branched from a snapshot of its parent
	}
	if t, err := h.db.Team(x.Team); err == nil && t.Lead != "" && t.Lead != x.ID {
		if l, err := h.m.Session(t.Lead); err == nil {
			add(l.Branch)
			add(l.RepoBranch)
		}
	}
	add(meta.RepoBranch)
	return branches, checkpoints
}

// inspectWorktree checks a session's worktree on its machine: that it is
// one Paddock made, and what removing it would lose.
func (h *Hub) inspectWorktree(ctx context.Context, x store.Session, meta agentd.Meta) MemberWorktree {
	w := MemberWorktree{Session: x.ID, Name: firstNonEmpty(x.Name, x.Title, x.ID), Path: meta.Worktree, Branch: meta.Branch}
	branches, cps := h.bases(x, meta)
	w.Bases = branches
	var in worktree.Inspection
	var err error
	if meta.Node != "" {
		in, err = h.m.InspectWorktree(ctx, x.ID, agentd.InspectWorktreeRequest{Bases: branches, Checkpoints: cps})
	} else if _, err = worktree.Owned(meta.Repo, meta.Worktree, h.m.WorktreeDir()); err == nil {
		in, err = worktree.Inspect(meta.Worktree, branches, cps)
	}
	if err != nil {
		w.Blocked, w.Error = "error", err.Error()
		return w
	}
	w.Branch = firstNonEmpty(in.Branch, w.Branch)
	w.Changes, w.Unmerged, w.Safe = in.Changes, in.Unmerged, in.Safe()
	switch meta.Status {
	case agentd.StatusRunning, agentd.StatusWaiting, agentd.StatusStarting, agentd.StatusTerminal:
		w.Blocked = "running"
	}
	if w.Blocked != "" {
		w.Safe = false
	}
	return w
}

// memberWorktrees are the team's members (not its lead) with a worktree
// on this machine that still exists, with their sessions.
func (h *Hub) memberWorktrees(team string) ([]store.Session, []agentd.Meta, error) {
	t, err := h.db.Team(team)
	if err != nil {
		return nil, nil, notFound(fmt.Errorf("no team %s", team))
	}
	all, err := h.db.TeamSessions(team)
	if err != nil {
		return nil, nil, err
	}
	var xs []store.Session
	var metas []agentd.Meta
	for _, x := range all {
		if x.Kind != store.KindAgent || x.ID == t.Lead || x.Role == RoleHistory || x.Status == "handed_off" {
			continue // a handed-off session's worktree is its successor's
		}
		meta, err := h.m.Session(x.ID)
		if err != nil || meta.Node != "" || meta.Worktree == "" || meta.Repo == "" || !worktree.IsRepo(meta.Worktree) {
			continue // another machine's, none, or already gone
		}
		xs, metas = append(xs, x), append(metas, meta)
	}
	return xs, metas, nil
}

// CleanWorktrees lists the team's member worktrees (DryRun) or removes
// those asked for: the safe ones, and the others only when named. Each is
// checked again just before it goes; a running member's never goes.
func (h *Hub) CleanWorktrees(ctx context.Context, team string, req CleanRequest) (CleanResult, error) {
	xs, metas, err := h.memberWorktrees(team)
	if err != nil {
		return CleanResult{}, err
	}
	out := CleanResult{Worktrees: []MemberWorktree{}}
	for i, x := range xs {
		w := h.inspectWorktree(ctx, x, metas[i])
		named := slices.Contains(req.Remove, x.ID)
		if !req.DryRun && w.Blocked == "" && (named || (req.Remove == nil && w.Safe)) {
			if err := h.removeWorktree(ctx, x, metas[i], w); err != nil {
				w.Error = err.Error()
			} else {
				w.Removed = true
				h.teamEvent(team, "worktree_removed", map[string]string{"session": x.ID, "path": w.Path})
			}
		}
		out.Worktrees = append(out.Worktrees, w)
	}
	return out, nil
}

// removeWorktree removes a checked worktree: an idle member is stopped
// first (its agent works in it). The branch goes too only when nothing on
// it is unmerged, so a removed worktree with commits keeps them.
func (h *Hub) removeWorktree(ctx context.Context, x store.Session, meta agentd.Meta, w MemberWorktree) error {
	if _, err := worktree.Owned(meta.Repo, meta.Worktree, h.m.WorktreeDir()); err != nil {
		return err
	}
	if meta.Status == agentd.StatusIdle {
		if err := h.m.StopIdleSession(ctx, x.ID); err != nil {
			return err
		}
	}
	return worktree.Remove(meta.Repo, meta.Worktree, w.Unmerged == 0)
}

// purgeWorktrees removes the worktrees of conversations being purged
// that are clean and merged; the others are kept and returned (with why).
// All are checked before any is removed (a member is compared with its
// parent's branch, which may be in the same purge).
func (h *Hub) purgeWorktrees(ids []string) []MemberWorktree {
	type item struct {
		meta agentd.Meta
		w    MemberWorktree
	}
	var items []item
	// a worktree a session not purged works in stays (a hand-off's
	// successor carries on in its predecessor's)
	inUse := map[string]bool{}
	if all, err := h.m.Sessions(); err == nil {
		for _, s := range all {
			if s.Worktree != "" && !slices.Contains(ids, s.ID) {
				inUse[s.Worktree] = true
			}
		}
	}
	for _, id := range ids {
		meta, err := h.m.Session(id)
		if err != nil || meta.Node != "" || meta.Worktree == "" || meta.Repo == "" || inUse[meta.Worktree] || !worktree.IsRepo(meta.Worktree) {
			continue
		}
		x, _ := h.db.Session(id)
		x.ID = id
		items = append(items, item{meta, h.inspectWorktree(h.ctx, x, meta)})
	}
	var kept []MemberWorktree
	for _, it := range items {
		w := it.w
		if w.Safe {
			if _, err := worktree.Owned(it.meta.Repo, it.meta.Worktree, h.m.WorktreeDir()); err != nil {
				w.Error = err.Error()
			} else if err := worktree.Remove(it.meta.Repo, it.meta.Worktree, true); err != nil {
				w.Error = err.Error()
			} else {
				continue
			}
		}
		h.log.Info("kept the worktree of a purged conversation", "session", w.Session, "path", w.Path,
			"changes", w.Changes, "unmerged", w.Unmerged, "err", w.Error)
		kept = append(kept, w)
	}
	return kept
}

// reclaimRoutes:
//
//	GET  /v1/reclaim                      ReclaimSettings
//	PUT  /v1/reclaim                      ReclaimSettings: set them
//	POST /v1/teams/{id}/worktrees/clean   CleanRequest → CleanResult
//	POST /v1/teams/{id}/sleep-idle        {dry_run} → {sessions}: put idle members to sleep now
func (h *Hub) reclaimRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/reclaim", func(w http.ResponseWriter, r *http.Request) {
		s := h.reclaimSettings()
		if s.IdleMinutes == nil {
			n := int(DefaultIdleStop / time.Minute)
			s.IdleMinutes = &n
		}
		cap := s.maxIdleAlive()
		s.MaxIdleAlive = &cap
		am, ac := s.autoMerge(), s.autoClean()
		s.AutoMerge, s.AutoClean = &am, &ac
		s.Rules = s.Rules.resolved()
		reply(w, s, nil)
	})
	mux.HandleFunc("PUT /v1/reclaim", func(w http.ResponseWriter, r *http.Request) {
		var s ReclaimSettings
		if !decode(w, r, &s) {
			return
		}
		v, err := h.SetReclaimSettings(s)
		if err == nil {
			ac := v.autoClean()
			v.AutoClean, v.Rules = &ac, v.Rules.resolved()
		}
		reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/worktrees/clean", func(w http.ResponseWriter, r *http.Request) {
		var req CleanRequest
		if !decode(w, r, &req) {
			return
		}
		v, err := h.CleanWorktrees(context.WithoutCancel(r.Context()), r.PathValue("id"), req)
		reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/members/{session}/dismiss", func(w http.ResponseWriter, r *http.Request) {
		t, err := h.db.Team(r.PathValue("id"))
		if err != nil {
			reply(w, nil, notFound(err))
			return
		}
		id := r.PathValue("session")
		x, err := h.db.Session(id)
		if err != nil || x.Team != t.ID {
			reply(w, nil, notFound(fmt.Errorf("no member %s in this team", id)))
			return
		}
		res, err := h.dismiss(context.WithoutCancel(r.Context()), store.Session{ID: t.Lead, Team: t.ID}, id, false)
		if res.IsError {
			err = badRequest(errors.New(res.Joined()))
		}
		reply(w, json.RawMessage(res.Joined()), err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/sleep-idle", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DryRun bool `json:"dry_run"`
		}
		if !decode(w, r, &req) {
			return
		}
		ids, err := h.SleepIdleNow(context.WithoutCancel(r.Context()), r.PathValue("id"), req.DryRun)
		reply(w, map[string][]string{"sessions": append([]string{}, ids...)}, err)
	})
	mux.HandleFunc("POST /v1/reclaim/sleep-all", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			DryRun bool `json:"dry_run"`
		}
		if r.Body != nil && r.ContentLength != 0 {
			if !decode(w, r, &req) {
				return
			}
		}
		ids, err := h.SleepAllIdleNow(context.WithoutCancel(r.Context()), req.DryRun)
		reply(w, map[string][]string{"sessions": append([]string{}, ids...)}, err)
	})
}
