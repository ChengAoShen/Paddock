package agents

import "strings"

// Raw statuses as they arrive today. B1 changes no value on the wire or in
// the database; these are read at the edge and turned into a State.
const (
	// agentd session statuses (internal/agentd/store.go:51-60).
	ProcStarting = "starting"
	ProcIdle     = "idle"
	ProcRunning  = "running"
	ProcWaiting  = "waiting" // a permission request or question is pending
	ProcStopped  = "stopped"
	ProcExited   = "exited" // the program ended on its own
	ProcError    = "error"
	ProcTerminal = "terminal" // terminal view: the program runs in a terminal
	// store only: the member handed its work over (internal/team/handoff.go)
	ProcHandedOff = "handed_off"
)

// Report statuses an agent sets with the report tool
// (internal/team/bus.go:549-578).
const (
	ReportWorking = "working"
	ReportBlocked = "blocked"
	ReportDone    = "done"
	ReportFailed  = "failed"
)

// Signals is everything a state is derived from. The Hub fills it from
// agentd and store; the App from the snapshot. Zero values mean "no such
// signal".
type Signals struct {
	// Process is the program's status: one of the Proc* values (agentd's
	// live meta first, the store row when there is no live session).
	Process string
	// Outage: the session has an outage record; OutageRunning: the outage
	// is a refused turn while the program still runs (agentd Outage.Running).
	Outage, OutageRunning bool
	// Approvals pending for this agent: permissions and questions.
	Approvals int
	// Report is the last report status (Report* values), "" when none.
	Report string
	// Sub: the agent is a sub-agent the program opened itself; SubStatus is
	// its tool call's result or its background task's state ("completed",
	// "done", "finished", "failed", "error", "stopped", "in_progress",
	// "pending", "running", "").
	Sub       bool
	SubStatus string
	// HandedOff: the member handed its work to another (store row
	// handed_off, or the App's took[] list).
	HandedOff bool
	// Turns the session has run (agentd Meta.Turns).
	Turns int
	// Background tasks still running for this agent.
	Background int
}

// StateOf is the one derivation of an agent's state. Order (first match
// wins); each rule names where it comes from, see state_test.go and
// docs/DESIGN-代码结构.md 矛盾清单:
//
//  1. handed off → stopped (its successor carries the work)
//  2. sub-agent → by its tool result / task state
//  3. approvals pending or process waiting → needs_you (even when stopped)
//  4. report blocked/failed while not starting/running → needs_you
//  5. process: starting, running, idle (terminal counts as idle: alive,
//     no turn); stopped/exited → stopped, or error when an outage ended it;
//     error → error; empty or unknown → idle (alive, not busy: what the
//     App does with mapStatus's pass-through today, app/client/live.go:359;
//     a row just created must not flash "stopped")
func StateOf(in Signals) State {
	if in.HandedOff || in.Process == ProcHandedOff {
		return Stopped
	}
	if in.Sub {
		if st, ok := SubState(in.SubStatus); ok {
			return st
		}
		// any other value: read as a process status below
		return StateOf(Signals{Process: in.SubStatus, Approvals: in.Approvals})
	}
	if ItemsOf(in) > 0 {
		return NeedsYou
	}
	working := in.Process == ProcStarting || in.Process == ProcRunning
	if !working && (in.Report == ReportBlocked || in.Report == ReportFailed) {
		return NeedsYou
	}
	switch in.Process {
	case ProcStarting:
		return Starting
	case ProcRunning:
		return Running
	case ProcIdle, ProcTerminal:
		return Idle
	case ProcStopped, ProcExited:
		if in.Outage && !in.OutageRunning {
			return Error
		}
		return Stopped
	case ProcError:
		return Error
	}
	return Idle
}

// SubState is a sub-agent's state by its tool call's result or its
// background task's state; ok is false for any other word (read it as a
// process status).
func SubState(status string) (st State, ok bool) {
	switch strings.TrimSpace(status) {
	case "completed", "done", "finished":
		return Done, true
	case "failed", ProcError:
		return Error, true
	case "", "in_progress", "pending", ProcRunning, "paused":
		return Running, true
	case ProcStopped, ProcExited:
		return Stopped, true
	}
	return "", false
}

// SoloDone: a solo task whose agent is idle after at least one turn is
// done (app/client/live.go:609). Pass it as TaskState's done.
func SoloDone(in Signals) bool {
	return StateOf(in) == Idle && in.Turns > 0
}

// Busy: a turn is going (starting or running).
func Busy(s State) bool { return s == Starting || s == Running }

// Working: busy, or idle with background tasks still running. The board's
// "in progress" uses it (app/client/summary.go:173); the composer and the
// conversation's stop button use Busy.
func Working(s State, background int) bool {
	return Busy(s) || (s == Idle && background > 0)
}

// Alive: the program can still take a turn.
func Alive(s State) bool {
	switch s {
	case Starting, Running, NeedsYou, Idle:
		return true
	}
	return false
}

// Ended: the agent will not run again without a resume.
func Ended(s State) bool { return s == Done || s == Error || s == Stopped }

// Settled keeps a sub-agent that has ended from going back to running: a
// late "running" after done, error or stopped is ignored
// (internal/team/ingest.go:594 settledStatus).
func Settled(prev, next State) State {
	if next == Running && (prev == Done || prev == Error || prev == Stopped) {
		return prev
	}
	return next
}

// RunState is a workflow run's state (app/client/live_workflows.go:140).
func RunState(s string) State {
	switch s {
	case "running":
		return Running
	case "waiting":
		return NeedsYou
	case "paused":
		return Idle
	case "failed":
		return Error
	case "done":
		return Done
	}
	return Stopped
}

// TaskState is a task's state from its agents. done: the lead reported
// done, or SoloDone for a solo task; accepted: the person accepted the
// result. Decided 2026-12-12 (docs/DESIGN-代码结构.md 矛盾 3, 8, 19):
//
//   - Only members (lead, worker, reviewer: Member) make a task busy,
//     failed or alive. Sub-agents, residents and side threads never do:
//     a sub-agent row stuck "running" or failed does not move the task
//     (矛盾 19). History rows count for nothing.
//   - Real items waiting for the person (Agent.Waiting, ItemsOf:
//     approvals and questions), on any agent but history, come first,
//     even before the lead's done (矛盾 8).
//   - Without items, a member needing you (a blocked or failed report, a
//     program waiting) or one that failed comes next, but not once the
//     task is done or accepted: a finished team does not show attention
//     because a member crashed or stopped with an outage (矛盾 8).
//   - Then busy (Working: starting, running, or idle with background
//     tasks, counted only while the program runs: BackgroundOf, 矛盾 3);
//     then done or accepted; nobody alive → stopped; else idle.
func TaskState(members []Agent, accepted, done bool) State {
	var items, needs, failed, busy, alive bool
	for _, a := range members {
		if a.Role == RoleHistory {
			continue
		}
		if a.Waiting > 0 {
			items = true
		}
		if !Member(a) {
			continue
		}
		switch {
		case a.State == NeedsYou:
			needs = true
		case a.State == Error:
			failed = true
		case Working(a.State, a.Background):
			busy = true
		}
		if Alive(a.State) {
			alive = true
		}
	}
	finished := done || accepted
	switch {
	case items:
		return NeedsYou
	case needs && !finished:
		return NeedsYou
	case failed && !finished:
		return Error
	case busy:
		return Running
	case finished:
		return Done
	case !alive:
		return Stopped
	}
	return Idle
}

// Phase is the board column a task goes in.
type Phase string

const (
	PhaseNeeds    Phase = "needs"
	PhaseWorking  Phase = "working"
	PhaseAccept   Phase = "accept"
	PhaseFinished Phase = "finished"
)

// PhaseOf: needs you or failed → needs; busy → working; accepted, or
// nobody left (stopped) → finished; else waiting for acceptance
// (app/client/summary.go:228-236).
func PhaseOf(task State, accepted bool) Phase {
	switch {
	case task == NeedsYou || task == Error:
		return PhaseNeeds
	case Busy(task):
		return PhaseWorking
	case accepted || task == Stopped:
		return PhaseFinished
	}
	return PhaseAccept
}

// Member: one of a task's seats (lead, worker, reviewer). Helpers
// (sub-agents), residents (advisor, secretary), side threads and history
// are not.
func Member(a Agent) bool {
	switch a.Role {
	case RoleLead, RoleWorker, RoleReviewer:
		return true
	}
	return false
}

// The kinds of the Hub's Needs-You queue (internal/team/attention.go).
const (
	AttentionApproval     = "approval"
	AttentionBlocked      = "blocked"
	AttentionDeadlineRisk = "deadline_risk"
	AttentionReview       = "review"
	AttentionMessage      = "message"
)

// NeedsYouKind: an item of this kind waits on the person's decision (an
// approval, a block, a deadline at risk). Finished work to review goes to
// 待验收 and an unread message is only a message: neither is "needs you",
// and neither counts in the one needs-you number.
func NeedsYouKind(kind string) bool {
	return kind != AttentionReview && kind != AttentionMessage
}

// Counts are the numbers the sidebar, tray and overview show.
type Counts struct {
	// Members (Member) by state. An agent with items waiting is counted
	// as needing you whatever its state; NeedsYou counts agents.
	Starting, Running, NeedsYou, Idle, Done, Error, Stopped int
	// Waiting counts items, not agents: the sum of Agent.Waiting
	// (approvals and questions) over every agent but history, sub-agents
	// and residents included, so an approval a sub-agent waits on is not
	// lost. The tray's needs-you number.
	Waiting int
}

// Busy is Starting + Running: starting counts as busy.
func (c Counts) Busy() int { return c.Starting + c.Running }

// Count: owner's rules, decided 2026-12-12 (矛盾 2, 3, 11, 15). The state
// counts are members only (lead, worker, reviewer); starting is busy
// (Counts.Busy); idle with background tasks counts as running (Working);
// the tray's needs-you counts items (Counts.Waiting), over every agent but
// history.
func Count(as []Agent) Counts {
	var c Counts
	for _, a := range as {
		if a.Role == RoleHistory {
			continue
		}
		c.Waiting += a.Waiting
		if !Member(a) {
			continue
		}
		switch {
		case a.Waiting > 0 || a.State == NeedsYou:
			c.NeedsYou++
		case a.State == Starting:
			c.Starting++
		case Working(a.State, a.Background):
			c.Running++
		case a.State == Idle:
			c.Idle++
		case a.State == Done:
			c.Done++
		case a.State == Error:
			c.Error++
		default:
			c.Stopped++
		}
	}
	return c
}

// BackgroundOf is how many of a session's background tasks count: the
// program's count only while the program runs (ProcessAlive). A session
// that exited with a stale "running" task does not keep its task working
// (矛盾 3, decided 2026-12-12). Fill Agent.Background with it, Hub and App
// alike.
func BackgroundOf(in Signals) int {
	if !ProcessAlive(in.Process) {
		return 0
	}
	return in.Background
}

// ItemsOf is how many items an agent has waiting for the person: its
// pending approvals and questions, or one when its program waits with
// none listed (an approval not yet seen by this side). A blocked or
// failed report, an error or an outage is not an item (矛盾 8). Fill
// Agent.Waiting with it.
func ItemsOf(in Signals) int {
	if in.HandedOff || in.Process == ProcHandedOff || in.Process == ProcStopped || in.Process == ProcExited || in.Process == ProcError {
		return 0
	}
	if in.Sub {
		return in.Approvals
	}
	if in.Approvals == 0 && in.Process == ProcWaiting {
		return 1
	}
	return in.Approvals
}

// ProcessAlive: a raw program status (Proc* values) whose program still
// runs, so it can take a prompt without a resume. starting, idle, running,
// waiting (agentd isLive, internal/agentd/session_lifecycle.go:128) and
// terminal (the program runs in a terminal). Empty, ended, handed off and
// unknown values are not: the caller resumes (矛盾 12).
func ProcessAlive(raw string) bool {
	switch raw {
	case ProcStarting, ProcIdle, ProcRunning, ProcWaiting, ProcTerminal:
		return true
	}
	return false
}

// Processes are every raw program status a session row can hold.
func Processes() []string {
	return []string{ProcStarting, ProcIdle, ProcRunning, ProcWaiting, ProcStopped, ProcExited, ProcError, ProcTerminal, ProcHandedOff, ""}
}

// ProcessesOf are the raw statuses StateOf reads as s when nothing else is
// known (no approvals, report or outage). A filter on stored rows
// (store.ConvFilter.State) takes these to select an agents.State; unknown
// strings, which StateOf reads as idle, cannot be listed.
func ProcessesOf(s State) []string {
	var out []string
	for _, raw := range Processes() {
		if StateOf(Signals{Process: raw}) == s {
			out = append(out, raw)
		}
	}
	return out
}
