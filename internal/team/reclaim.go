package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// Reclaiming idle agents and what finished team members hold.
//
// Every conversation is an agent process and, in a repository, often a
// worktree. When it has nothing to do nothing else ends the process, so a
// lead that delegated to ten, or a person with ten old conversations,
// leaves ten idle processes. Two things reclaim them:
//
//   - the idle stop: any agent conversation (a member, a lead, a
//     conversation the person made, an advisor, a side thread; never the
//     secretary) that has been idle for the configured time
//     (ReclaimSettings, default 30 minutes) with nothing pending (keepAwake)
//     is stopped with agentd's reason "idle": its process ends, its
//     conversation stays, and the next message to it (from the person, a
//     teammate over the bus, a review or a report) resumes it. A
//     conversation the person stopped is never woken by a message: the
//     sender is told it reads it once restarted (stoppedNote). The
//     Hub-wide cap on idle agents (MaxIdleAlive) and the person's "Sleep
//     idle" actions only touch members (reclaimable);
//   - the clean action (CleanWorktrees): worktrees are never removed on
//     their own. The person is shown each finished member's worktree with
//     what removing it would lose, and removes those they tick; only a
//     clean and fully merged one is ticked by default. Purging a deleted
//     conversation removes its worktree only when it is clean and merged.

const reclaimKey = "reclaim/settings"

// DefaultIdleStop is how long an idle agent stays up.
const DefaultIdleStop = 30 * time.Minute

const defaultMaxIdleAlive = 4

// ReclaimSettings are the Hub's settings for idle members
// (GET/PUT /v1/reclaim).
type ReclaimSettings struct {
	// IdleMinutes: an agent idle this long is stopped (idleStoppable,
	// keepAwake); 0 never. Nil (not set) is the default, 30.
	IdleMinutes *int `json:"idle_minutes,omitempty"`
	// MaxIdleAlive caps idle team members (reclaimable) across the Hub.
	// Nil is 4. Zero disables the cap.
	MaxIdleAlive *int `json:"max_idle_alive,omitempty"`
	// AutoMerge: a delegated member's branch is merged into its lead's
	// when it reports done (automerge.go); nil (not set) is on. A team's
	// own setting wins.
	AutoMerge *bool `json:"auto_merge,omitempty"`
	// AutoClean: the worktree cleanup conditions apply (housekeep.go,
	// wtlife.go); nil is on. Off, none applies.
	AutoClean *bool `json:"auto_clean,omitempty"`
	// Cleanup are the cleanup conditions (wtlife.go); one not set is its
	// default (only CleanupMemberMerged on).
	Cleanup *CleanupConditions `json:"rules,omitempty"`
	// LogKeepDays: an archived conversation no agent runs is purged this
	// many days after it was archived; 0 never. Nil is 90 (cachegc.go).
	LogKeepDays *int `json:"log_keep_days,omitempty"`
	// LogMaxMB caps the conversation logs (sessions/) in MB: the oldest
	// archived ones, then the oldest finished ones, go past it; 0 no cap. Nil is 2048.
	LogMaxMB *int `json:"log_max_mb,omitempty"`
	// AttachmentsMaxMB caps the attachments folder in MB: unnamed files go
	// past it; 0 no cap. Nil is 4096.
	AttachmentsMaxMB *int `json:"attachments_max_mb,omitempty"`
}

func (s ReclaimSettings) autoMerge() bool   { return s.AutoMerge == nil || *s.AutoMerge }
func (s ReclaimSettings) AutoCleanOn() bool { return s.AutoClean == nil || *s.AutoClean }

// idle is the idle time after which an agent stops; 0 for never.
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

func (h *Hub) ReclaimSettingsNow() ReclaimSettings {
	var s ReclaimSettings
	if v, err := h.db.GetKV(reclaimKey); err == nil {
		_ = json.Unmarshal([]byte(v), &s)
	}
	return s
}

// SetReclaimSettings saves the settings; what s leaves out stays as it was.
func (h *Hub) SetReclaimSettings(s ReclaimSettings) (ReclaimSettings, error) {
	old := h.ReclaimSettingsNow()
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
	s.Cleanup = old.Cleanup.Over(s.Cleanup)
	if s.LogKeepDays == nil {
		s.LogKeepDays = old.LogKeepDays
	}
	if s.LogMaxMB == nil {
		s.LogMaxMB = old.LogMaxMB
	}
	if s.AttachmentsMaxMB == nil {
		s.AttachmentsMaxMB = old.AttachmentsMaxMB
	}
	for name, v := range map[string]*int{"log_keep_days": s.LogKeepDays, "log_max_mb": s.LogMaxMB, "attachments_max_mb": s.AttachmentsMaxMB} {
		if v != nil && (*v < 0 || *v > 1<<20) {
			return s, BadRequest(errors.New(name + " must be 0 (never) or more"))
		}
	}
	if s.IdleMinutes != nil && (*s.IdleMinutes < 0 || *s.IdleMinutes > 7*24*60) {
		return s, BadRequest(errors.New("idle_minutes: 0 (never) to 10080 (a week)"))
	}
	if s.MaxIdleAlive != nil && (*s.MaxIdleAlive < 0 || *s.MaxIdleAlive > 100) {
		return s, BadRequest(errors.New("max_idle_alive must be between 0 and 100"))
	}
	b, _ := json.Marshal(s)
	return s, h.db.PutKV(reclaimKey, string(b))
}

// reclaimable reports whether x is a member the idle stop may end: one a
// team started for a part of its work.
func (h *Hub) reclaimable(x store.Session, meta agentd.Meta) bool {
	if x.Kind != store.KindAgent || x.Team == "" || x.Status == "handed_off" || agentd.GrantsOf(meta).IsBot() {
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

// idleStoppable reports whether the timed idle stop may end x: any agent
// conversation (a member, a lead, one the person made, an advisor, a side
// thread) but the secretary (agentd's NoSleep: one per Hub, briefed all
// the time, and the person expects its answer at once), a sub-agent (it
// is its parent's process) and a seat handed off or kept as history.
func (h *Hub) idleStoppable(x store.Session, meta agentd.Meta) bool {
	switch {
	case x.Kind == store.KindSubagent || x.Kind == store.KindSecretary:
		return false
	case x.Status == "handed_off" || x.Role == RoleHistory || agentd.GrantsOf(meta).NoSleep:
		return false
	}
	return true
}

// keepAwake is why an idle agent is kept running at now ("" when it may
// be stopped), idle being the configured time. Never stopped: a running
// turn (its status), a pending approval or question of its own or one it
// must answer for a teammate, a background task or live sub-agent, a task
// it delegated that is not reported yet, and the rest below.
func (h *Hub) keepAwake(ctx context.Context, x store.Session, meta agentd.Meta, now time.Time, idle time.Duration) string {
	switch {
	case idle > 0 && h.seatSettingsOf(x.ID).Reclaim == ReclaimKeep:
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
		if h.approvalDelegator(a) == x.ID {
			return "a teammate's approval to answer" // delegated_approval.go
		}
	}
	if kids, err := h.db.Children(x.ID); err == nil {
		for _, k := range kids {
			if k.Kind == store.KindSubagent && k.Status == "running" {
				// a sub-agent it opened still works (bgreconcile.go ends
				// the rows of those whose task is gone)
				return "sub-agent"
			}
		}
	}
	if why := h.openDelegation(x.ID); why != "" {
		return why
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

// openDelegation says why a session that delegated work is kept up: a
// task it gave is not reported yet ("" when none). A doer that runs, is
// asleep (a message wakes it) or is on a machine that is away still
// counts; one the person stopped, one that ended and one that is gone do
// not: they report nothing until restarted, and that report wakes this
// one like any message.
func (h *Hub) openDelegation(id string) string {
	ds, err := h.db.Delegations(store.DelegationQuery{By: id, Open: true, Limit: 50})
	if err != nil {
		return ""
	}
	for _, d := range ds {
		if d.Session == id {
			continue
		}
		meta, err := h.m.Session(d.Session)
		asleep := meta.Status == agentd.StatusStopped && meta.StopReason == agentd.StopIdle
		if err == nil && (meta.Offline || asleep || agents.ProcessAlive(meta.Status)) {
			return "open delegation"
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
	h.TeamEvent(x.Team, "member_idle", map[string]string{"session": id, "name": x.Name})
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
			before = h.InspectWorktree(ctx, x, meta)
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
		h.TeamEvent(x.Team, "member_idle", map[string]string{"session": x.ID, "name": x.Name})
		if meta.Worktree != "" {
			w := h.InspectWorktree(ctx, x, meta)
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
	return JSONResult(out), nil
}

// ReclaimIdle sleeps completed one-shot members, every agent idle for
// the set time (idleStoppable, keepAwake) and the oldest members over the
// Hub-wide idle cap. It returns their IDs.
func (h *Hub) ReclaimIdle(ctx context.Context, now time.Time) []string {
	settings := h.ReclaimSettingsNow()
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
	for _, t := range teams {
		members, _ := h.db.TeamSessions(t.ID)
		for _, x := range members {
			if x.ReportStatus == "done" && h.sleepsWhenDone(x) && h.closeCompletedMember(x.ID) {
				stopped = append(stopped, x.ID)
			}
		}
	}
	if idle > 0 {
		metas, _ := h.m.Sessions()
		for _, meta := range metas {
			if meta.Status != agentd.StatusIdle || meta.Offline {
				continue
			}
			x, err := h.db.Session(meta.ID)
			if err != nil || !h.idleStoppable(x, meta) {
				continue
			}
			if h.keepAwake(ctx, x, meta, now, idle) == "" && h.stopIdleMember(ctx, x, idle) {
				stopped = append(stopped, x.ID)
			}
		}
	}
	if idleCap <= 0 {
		return stopped
	}
	var candidates []candidate
	for _, t := range teams {
		members, _ := h.db.TeamSessions(t.ID)
		for _, x := range members {
			meta, err := h.m.Session(x.ID)
			if err != nil || !h.reclaimable(x, meta) {
				continue
			}
			if h.canSleepUnderIdleCap(ctx, x, meta, now) {
				candidates = append(candidates, candidate{x.ID, meta.Updated})
			}
		}
	}
	if excess := len(candidates) - idleCap; excess > 0 {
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

// capGrace is how recently a member must have been active, or opened, for
// the Hub-wide cap to leave it be: the cap stops the oldest, never one a
// person is looking at or that has just worked.
const capGrace = time.Minute

func (h *Hub) canSleepUnderIdleCap(ctx context.Context, x store.Session, meta agentd.Meta, now time.Time) bool {
	if h.seatSettingsOf(x.ID).Reclaim == ReclaimKeep || h.keepAwake(ctx, x, meta, now, 0) != "" {
		return false
	}
	if now.Sub(meta.Updated) < capGrace {
		return false
	}
	if open, last := h.m.Viewed(x.ID); open || now.Sub(last) < capGrace {
		return false
	}
	return true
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
	h.log.Info("stopped an idle agent", "session", x.ID, "name", x.Name, "idle", idle)
	if x.Team != "" {
		h.TeamEvent(x.Team, "member_idle", map[string]string{"session": x.ID, "name": x.Name})
	}
	return true
}

// SleepIdleNow puts every member of a team that is idle with nothing
// pending to sleep at once, whatever the idle time (the person's "Stop
// idle agents"): as the idle stop does, its conversation, branch and
// worktree stay, and a message wakes it. dryRun lists them only.
func (h *Hub) SleepIdleNow(ctx context.Context, team string, dryRun bool) ([]string, error) {
	if _, err := h.db.Team(team); err != nil {
		return nil, NotFound(err)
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

// backgroundHeld holds the Hub's background sweeps (the bus sweep that
// hands unread messages over, the minute's ReclaimIdle): a test that
// calls ReclaimIdle itself, at a time of its own, is then the only one
// that acts on idle members.
var backgroundHeld atomic.Bool

// reclaimEvery is how often the idle stop looks while a program runs.
var reclaimEvery = time.Minute

// reclaimLoop runs ReclaimIdle every minute until the Hub closes, while
// a session's program runs. Once two looks in a row found none running
// (the second ends the background sub-agents the first left in their
// grace), it parks: no timer, until agentd's Changes says something
// happened and a program runs again.
func (h *Hub) reclaimLoop() {
	defer close(h.reclaimed)
	every := reclaimEvery
	t := time.NewTimer(every)
	defer t.Stop()
	quiet := 0 // looks in a row with no program running
	for {
		select {
		case <-h.ctx.Done():
			return
		case now := <-t.C:
			h.reclaimLooks.Add(1)
			if !backgroundHeld.Load() {
				h.ReclaimIdle(h.ctx, now)
				h.reconcileBackground(h.ctx, now) // bgreconcile.go
			}
			if h.m.AnyAlive() {
				quiet = 0
			} else if quiet++; quiet >= 2 {
				if !h.parkReclaim() {
					return
				}
				quiet = 0
			}
			t.Reset(every)
		}
	}
}

// parkReclaim waits until a session's program runs; false once the Hub
// closes.
func (h *Hub) parkReclaim() bool {
	wake, stop := h.m.Changes().Subscribe()
	defer stop()
	for !h.m.AnyAlive() {
		select {
		case <-h.ctx.Done():
			return false
		case <-wake:
		}
	}
	return true
}

// resuming holds the members being resumed (one resume each at a time).
var resuming sync.Map

type resumeKey struct {
	h  *Hub
	id string
}

// ResumeIdle resumes a session the idle stop ended, for a message that
// came for it (the sweep hands the message over once it is up). It
// reports whether it did; a session the person stopped stays stopped.
func (h *Hub) ResumeIdle(id string) bool {
	return h.resumeStopped(id, func(meta agentd.Meta) bool {
		return meta.Status == agentd.StatusStopped && meta.StopReason == agentd.StopIdle
	})
}

// ResumeForPerson resumes a session for a message from the person, as a
// message typed in a stopped conversation brings it back: whatever ended
// it (the person's stop, an error, idleness or the program exiting). It
// reports whether it did; a session whose machine is away is left alone.
func (h *Hub) ResumeForPerson(id string) bool {
	return h.resumeStopped(id, func(meta agentd.Meta) bool {
		switch meta.Status {
		case agentd.StatusStopped, agentd.StatusExited, agentd.StatusError:
			return !meta.Offline
		}
		return false
	})
}

// resumeStopped resumes id in the background when its state passes may
// (checked again under memberMu); the sweep then hands its messages over.
func (h *Hub) resumeStopped(id string, may func(agentd.Meta) bool) bool {
	meta, err := h.m.Session(id)
	if err != nil || !may(meta) {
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
		if err != nil || !may(meta) {
			return
		}
		if _, err := h.m.Resume(h.ctx, id); err != nil {
			h.log.Warn("resume an agent for its messages", "session", id, "err", err)
		}
	}()
	return true
}

// StoppedNote tells the sender of a message which of its recipients it
// will not wake: one the person stopped (or that ended) stays stopped, and
// one on a machine that is away waits for it. The message stays unread
// and is handed over once it runs again (the sweep). An idle stop is not
// named: the message wakes it (ResumeIdle). "" when there are none.
func (h *Hub) StoppedNote(recips []string) string {
	var out []string
	for _, r := range recips {
		if r == store.ToHuman {
			continue
		}
		meta, err := h.m.Session(r)
		switch {
		case err != nil:
		case meta.Offline:
			out = append(out, fmt.Sprintf("%s's machine is offline; it will read this when it is back.", h.NameOf(r)))
		case meta.Status == agentd.StatusStopped && meta.StopReason == agentd.StopIdle:
		case meta.Status == agentd.StatusStopped || meta.Status == agentd.StatusExited || meta.Status == agentd.StatusError:
			out = append(out, fmt.Sprintf("%s is stopped; it will read this when restarted.", h.NameOf(r)))
		}
	}
	return strings.Join(out, " ")
}

// The storage limits' defaults (internal/checkout cachegc.go).
const (
	defaultLogKeepDays = 90
	defaultLogMaxMB    = 2 << 10 // 2 GB: a home with 167 conversations held 205 MB (2026-12)
	defaultAttMaxMB    = 4 << 10 // 4 GB
)

func (s ReclaimSettings) LogDays() int {
	if s.LogKeepDays == nil {
		return defaultLogKeepDays
	}
	return *s.LogKeepDays
}

func (s ReclaimSettings) LogCapMB() int {
	if s.LogMaxMB == nil {
		return defaultLogMaxMB
	}
	return *s.LogMaxMB
}

func (s ReclaimSettings) AttachmentsCapMB() int {
	if s.AttachmentsMaxMB == nil {
		return defaultAttMaxMB
	}
	return *s.AttachmentsMaxMB
}
