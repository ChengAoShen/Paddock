package agents

import "testing"

// Each case is one behavior that exists today, with where it lives. Where
// two places disagree the case says so ("矛盾 N") and which one StateOf
// follows; the list is docs/DESIGN-代码结构.md 矛盾清单.
func TestStateOf(t *testing.T) {
	cases := []struct {
		src  string
		in   Signals
		want State
	}{
		// app/client/live.go:359 mapStatus, agentd statuses (internal/agentd/store.go:51-60)
		{"live.go:359 starting", Signals{Process: ProcStarting}, Starting},
		{"live.go:359 running", Signals{Process: ProcRunning}, Running},
		{"live.go:359 + team_status.go:108 waiting is needs you", Signals{Process: ProcWaiting}, NeedsYou},
		{"live.go:359 idle", Signals{Process: ProcIdle}, Idle},
		{"live.go:359 stopped", Signals{Process: ProcStopped}, Stopped},
		{"live.go:359 exited → stopped", Signals{Process: ProcExited}, Stopped},
		{"live.go:359 error", Signals{Process: ProcError}, Error},
		// 矛盾 1: "" is "" in mapStatus (live in Summarize, not active anywhere),
		// idle in teamTaskStatus, stopped in runStatus, running in mapSubStatus.
		{"矛盾1 live.go:359 empty → idle (alive, not busy)", Signals{}, Idle},
		{"矛盾1 live.go:359 unknown passes through → idle", Signals{Process: "stuck"}, Idle},
		// 矛盾 10: terminal: team_status.go:108-116 counts it nowhere (idle-like); reclaim.go counts it busy.
		{"矛盾10 team_status.go:116 terminal → idle", Signals{Process: ProcTerminal}, Idle},

		// app/client/outage.go:83 outageStatus: a dead outage makes stopped an error
		{"outage.go:83 stopped + outage → error", Signals{Process: ProcStopped, Outage: true}, Error},
		{"outage.go:83 exited + outage → error (mapStatus first)", Signals{Process: ProcExited, Outage: true}, Error},
		{"outage.go:83 outage still running → unchanged", Signals{Process: ProcStopped, Outage: true, OutageRunning: true}, Stopped},
		{"outage.go:83 only stopped is promoted", Signals{Process: ProcIdle, Outage: true}, Idle},
		{"outage.go:83 running stays", Signals{Process: ProcRunning, Outage: true}, Running},

		// app/client/live_team.go:138 approvals > 0 → waiting, over any status
		{"live_team.go:138 approvals over running", Signals{Process: ProcRunning, Approvals: 1}, NeedsYou},
		{"live_team.go:138 approvals over idle", Signals{Process: ProcIdle, Approvals: 2}, NeedsYou},
		// 矛盾 4: approvals win over stopped/error in the App; a stale count keeps a stopped agent "needs you".
		{"矛盾4 live_team.go:138 approvals over stopped", Signals{Process: ProcStopped, Approvals: 1}, NeedsYou},
		{"矛盾4 live_team.go:138 approvals over error", Signals{Process: ProcError, Approvals: 1}, NeedsYou},

		// internal/team/attention.go:222 + app/client/summary.go blocked/failed only when not working
		{"attention.go:222 idle + blocked → needs you", Signals{Process: ProcIdle, Report: ReportBlocked}, NeedsYou},
		{"attention.go:222 stopped + failed → needs you", Signals{Process: ProcStopped, Report: ReportFailed}, NeedsYou},
		{"attention.go:222 error + failed → one item (needs you)", Signals{Process: ProcError, Report: ReportFailed}, NeedsYou},
		// 矛盾 5: team_status.go:110 flags a running member that reported blocked; Attention and Summarize do not.
		{"矛盾5 attention.go:222 running + blocked stays running", Signals{Process: ProcRunning, Report: ReportBlocked}, Running},
		{"矛盾5 attention.go:222 starting + failed stays starting", Signals{Process: ProcStarting, Report: ReportFailed}, Starting},
		{"report done changes nothing", Signals{Process: ProcIdle, Report: ReportDone}, Idle},
		{"report working changes nothing", Signals{Process: ProcIdle, Report: ReportWorking}, Idle},

		// handed off: team_status.go:105, attention.go skip it; live_team.go:145 makes it history
		{"team_status.go:105 handed off (store row)", Signals{Process: ProcHandedOff}, Stopped},
		{"矛盾6 bus.go:135 handed off with live meta still → stopped", Signals{Process: ProcIdle, HandedOff: true}, Stopped},

		// app/client/live_team.go:301 mapSubStatus; internal/team/ingest.go:540 subagentNode, :609 backgroundSubagent
		{"live_team.go:301 completed", Signals{Sub: true, SubStatus: "completed"}, Done},
		{"live_team.go:301 done", Signals{Sub: true, SubStatus: "done"}, Done},
		{"live_team.go:301 finished", Signals{Sub: true, SubStatus: "finished"}, Done},
		{"live_team.go:301 failed", Signals{Sub: true, SubStatus: "failed"}, Error},
		{"ingest.go:540 error row", Signals{Sub: true, SubStatus: "error"}, Error},
		{"live_team.go:301 empty → running", Signals{Sub: true}, Running},
		{"live_team.go:301 in_progress", Signals{Sub: true, SubStatus: "in_progress"}, Running},
		{"live_team.go:301 pending", Signals{Sub: true, SubStatus: "pending"}, Running},
		{"ingest.go:609 paused task → running", Signals{Sub: true, SubStatus: "paused"}, Running},
		{"ingest.go:609 stopped task", Signals{Sub: true, SubStatus: "stopped"}, Stopped},
		{"live_team.go:301 idle → mapStatus", Signals{Sub: true, SubStatus: "idle"}, Idle},
		// 矛盾 9: a waiting sub-agent is "ended" for applyTeams (only running is live) but active elsewhere.
		{"矛盾9 live_team.go:301 waiting → mapStatus", Signals{Sub: true, SubStatus: "waiting"}, NeedsYou},
	}
	for _, c := range cases {
		if got := StateOf(c.in); got != c.want {
			t.Errorf("%s: StateOf(%+v) = %s, want %s", c.src, c.in, got, c.want)
		}
	}
}

// app/client/live.go:609: a solo task whose agent is idle after a turn is
// done; the agent itself stays idle (矛盾 7: team tasks have no such rule).
func TestSoloDone(t *testing.T) {
	cases := []struct {
		in   Signals
		want bool
	}{
		{Signals{Process: ProcIdle, Turns: 1}, true},
		{Signals{Process: ProcIdle}, false},
		{Signals{Process: ProcRunning, Turns: 3}, false},
		{Signals{Process: ProcIdle, Turns: 2, Approvals: 1}, false},
		{Signals{Process: ProcStopped, Turns: 2}, false},
	}
	for _, c := range cases {
		if got := SoloDone(c.in); got != c.want {
			t.Errorf("SoloDone(%+v) = %v, want %v", c.in, got, c.want)
		}
	}
	if s := StateOf(Signals{Process: ProcIdle, Turns: 1}); s != Idle {
		t.Errorf("solo agent after a turn = %s, want idle (only the task is done)", s)
	}
}

func TestPredicates(t *testing.T) {
	all := []State{Starting, Running, NeedsYou, Idle, Done, Error, Stopped}
	busy := map[State]bool{Starting: true, Running: true}                              // summary.go:173, graph/nodes.go:83 (矛盾 2)
	alive := map[State]bool{Starting: true, Running: true, NeedsYou: true, Idle: true} // agentd isLive, side.go:123
	ended := map[State]bool{Done: true, Error: true, Stopped: true}                    // agentd final(), session.go:339
	for _, s := range all {
		if Busy(s) != busy[s] {
			t.Errorf("Busy(%s) = %v", s, Busy(s))
		}
		if Alive(s) != alive[s] {
			t.Errorf("Alive(%s) = %v", s, Alive(s))
		}
		if Ended(s) != ended[s] {
			t.Errorf("Ended(%s) = %v", s, Ended(s))
		}
	}
	// summary.go:173: idle with background tasks is "in progress" on the board;
	// 矛盾 3: tray, topCounts, home active() ignore background; the composer
	// (composer.go:239) must not, so StateOf keeps idle and Working is separate.
	if !Working(Idle, 1) || Working(Idle, 0) || !Working(Running, 0) || Working(Stopped, 2) || Working(NeedsYou, 1) {
		t.Error("Working")
	}
}

// internal/team/ingest.go:594 settledStatus
func TestSettled(t *testing.T) {
	cases := []struct{ prev, next, want State }{
		{Done, Running, Done},
		{Error, Running, Error},
		{Stopped, Running, Stopped},
		{Running, Running, Running},
		{"", Running, Running},
		{Done, Error, Error},
		{Done, Done, Done},
		{Stopped, Done, Done},
	}
	for _, c := range cases {
		if got := Settled(c.prev, c.next); got != c.want {
			t.Errorf("Settled(%q, %q) = %q, want %q", c.prev, c.next, got, c.want)
		}
	}
}

// app/client/live_workflows.go:140 runStatus (waiting is needs you here)
func TestRunState(t *testing.T) {
	cases := map[string]State{
		"running": Running, "waiting": NeedsYou, "paused": Idle, "failed": Error,
		"done": Done, "stopped": Stopped, "": Stopped, "odd": Stopped,
	}
	for in, want := range cases {
		if got := RunState(in); got != want {
			t.Errorf("RunState(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestTaskState(t *testing.T) {
	ag := func(r Role, s State) Agent { return Agent{Role: r, State: s} }
	cases := []struct {
		src            string
		members        []Agent
		accepted, done bool
		want           State
	}{
		// app/client/summary.go:229 needs first. 矛盾 8: team_status.go:119 puts
		// the lead's "done" first; the board (summary.go) puts needs first.
		// 矛盾 8, decided 2026-12-12: a member's real items (approvals,
		// questions, reviews) outrank the lead's done; a member that
		// failed, stopped with an outage or reported blocked does not.
		{"矛盾8 items before done", []Agent{ag(RoleLead, Idle), {Role: RoleWorker, State: NeedsYou, Waiting: 1}}, false, true, NeedsYou},
		{"矛盾8 items before accepted", []Agent{ag(RoleLead, Idle), {Role: RoleWorker, State: Stopped, Waiting: 2}}, true, false, NeedsYou},
		{"矛盾8 error after done", []Agent{ag(RoleLead, Idle), ag(RoleWorker, Error)}, false, true, Done},
		{"矛盾8 blocked report after done", []Agent{ag(RoleLead, Idle), ag(RoleWorker, NeedsYou)}, false, true, Done},
		{"矛盾8 error after accepted", []Agent{ag(RoleLead, Stopped), ag(RoleWorker, Error)}, true, false, Done},
		{"blocked report, not done", []Agent{ag(RoleLead, Idle), ag(RoleWorker, NeedsYou)}, false, false, NeedsYou},
		{"error, not done", []Agent{ag(RoleLead, Idle), ag(RoleWorker, Error)}, false, false, Error},
		{"live_team.go:138 waiting count", []Agent{{Role: RoleLead, State: Running, Waiting: 1}}, false, false, NeedsYou},
		// summary.go:168 an error is a need, before working
		{"summary.go:168 error before running", []Agent{ag(RoleLead, Running), ag(RoleWorker, Error)}, false, false, Error},
		{"team_status.go:126 running", []Agent{ag(RoleLead, Idle), ag(RoleWorker, Running)}, false, false, Running},
		{"summary.go:173 starting is working", []Agent{ag(RoleLead, Starting)}, false, false, Running},
		{"summary.go:173 background is working", []Agent{{Role: RoleLead, State: Idle, Background: 1}}, false, false, Running},
		{"team_status.go:119 lead reported done", []Agent{ag(RoleLead, Idle)}, false, true, Done},
		{"live.go:609 solo done (SoloDone)", []Agent{ag(RoleLead, Idle)}, false, true, Done},
		{"accepted", []Agent{ag(RoleLead, Idle)}, true, false, Done},
		{"team_status.go:128 idle", []Agent{ag(RoleLead, Idle)}, false, false, Idle},
		{"summary.go:180 nobody alive", []Agent{ag(RoleLead, Stopped)}, false, false, Stopped},
		{"empty team", nil, false, false, Stopped},
		{"live_team.go:145 history left out", []Agent{ag(RoleHistory, Error), ag(RoleLead, Idle)}, false, false, Idle},
		// 矛盾 19, decided 2026-12-12: sub-agents (and residents, side
		// threads) never make a task busy or failed.
		{"矛盾19 running helper", []Agent{ag(RoleLead, Idle), ag(RoleHelper, Running)}, false, false, Idle},
		{"矛盾19 failed helper", []Agent{ag(RoleLead, Idle), ag(RoleHelper, Error)}, false, false, Idle},
		{"矛盾19 failed helper, lead done", []Agent{ag(RoleLead, Idle), ag(RoleHelper, Error)}, false, true, Done},
		{"矛盾19 helper alone keeps nobody alive", []Agent{ag(RoleLead, Stopped), ag(RoleHelper, Running)}, false, false, Stopped},
		{"resident not counted", []Agent{ag(RoleLead, Idle), ag(RoleResident, Running)}, false, false, Idle},
		{"side not counted", []Agent{ag(RoleLead, Idle), ag(RoleSide, Error)}, false, false, Idle},
	}
	for _, c := range cases {
		if got := TaskState(c.members, c.accepted, c.done); got != c.want {
			t.Errorf("%s: TaskState = %s, want %s", c.src, got, c.want)
		}
	}
}

// app/client/summary.go:228-239
func TestPhaseOf(t *testing.T) {
	cases := []struct {
		task     State
		accepted bool
		want     Phase
	}{
		{NeedsYou, false, PhaseNeeds},
		{Error, true, PhaseNeeds},
		{Running, false, PhaseWorking},
		{Running, true, PhaseWorking},
		{Idle, true, PhaseFinished},
		{Done, true, PhaseFinished},
		{Stopped, false, PhaseFinished},
		{Idle, false, PhaseAccept},
		{Done, false, PhaseAccept},
	}
	for _, c := range cases {
		if got := PhaseOf(c.task, c.accepted); got != c.want {
			t.Errorf("PhaseOf(%s, %v) = %s, want %s", c.task, c.accepted, got, c.want)
		}
	}
}

// Owner's count rules, decided 2026-12-12 (矛盾 2, 3, 11, 15): states of
// members only; starting is busy; background tasks count as running;
// needs-you items summed over every agent but history.
func TestCount(t *testing.T) {
	as := []Agent{
		{Role: RoleLead, State: Running},
		{Role: RoleWorker, State: Starting},
		{Role: RoleWorker, State: Running, Waiting: 2}, // two items: one agent needing you
		{Role: RoleWorker, State: NeedsYou},            // a blocked report: needs you, no item
		{Role: RoleReviewer, State: Idle},
		{Role: RoleWorker, State: Idle, Background: 1}, // background task: running
		{Role: RoleHelper, State: Running, Waiting: 3}, // its items count; its state does not
		{Role: RoleResident, State: Idle},
		{Role: RoleSide, State: Error},
		{Role: RoleHistory, State: Running, Waiting: 5},
		{Role: RoleWorker, State: Stopped},
		{Role: RoleWorker, State: Error},
		{Role: RoleWorker, State: Done},
	}
	got := Count(as)
	want := Counts{Starting: 1, Running: 2, NeedsYou: 2, Idle: 1, Stopped: 1, Error: 1, Done: 1, Waiting: 5}
	if got != want {
		t.Errorf("Count = %+v, want %+v", got, want)
	}
	if got.Busy() != 3 {
		t.Errorf("Busy = %d, want 3 (starting counts)", got.Busy())
	}
}

// 矛盾 3, decided 2026-12-12: background tasks count only while the
// program runs.
func TestBackgroundOf(t *testing.T) {
	for raw, want := range map[string]int{ProcIdle: 2, ProcRunning: 2, ProcWaiting: 2, ProcTerminal: 2,
		ProcExited: 0, ProcStopped: 0, ProcError: 0, ProcHandedOff: 0, "": 0} {
		if got := BackgroundOf(Signals{Process: raw, Background: 2}); got != want {
			t.Errorf("BackgroundOf(%q, 2) = %d, want %d", raw, got, want)
		}
	}
	// an exited lead with a stale task: its task is not working
	in := Signals{Process: ProcExited, Background: 1}
	a := Agent{Role: RoleLead, State: StateOf(in), Background: BackgroundOf(in)}
	if got := TaskState([]Agent{a}, false, false); got == Running {
		t.Errorf("exited lead with a stale background task: task %s", got)
	}
}

// 矛盾 8: items are approvals and questions (agentd lists both as
// approvals), or a program waiting with none listed; a blocked report, an
// error or an outage is not one.
func TestItemsOf(t *testing.T) {
	cases := []struct {
		name string
		in   Signals
		want int
	}{
		{"approval", Signals{Process: ProcRunning, Approvals: 1}, 1},
		{"question while waiting", Signals{Process: ProcWaiting, Approvals: 1}, 1},
		{"waiting, none listed", Signals{Process: ProcWaiting}, 1},
		{"blocked report", Signals{Process: ProcIdle, Report: ReportBlocked}, 0},
		{"error", Signals{Process: ProcError}, 0},
		{"outage", Signals{Process: ProcExited, Outage: true}, 0},
		{"handed off", Signals{Process: ProcWaiting, HandedOff: true}, 0},
	}
	for _, c := range cases {
		if got := ItemsOf(c.in); got != c.want {
			t.Errorf("%s: ItemsOf = %d, want %d", c.name, got, c.want)
		}
		// done + this member: only an item outranks the lead's done
		m := Agent{Role: RoleWorker, State: StateOf(c.in), Waiting: ItemsOf(c.in)}
		want := Done
		if c.want > 0 {
			want = NeedsYou
		}
		if got := TaskState([]Agent{{Role: RoleLead, State: Idle}, m}, false, true); got != want {
			t.Errorf("%s: done task = %s, want %s", c.name, got, want)
		}
	}
}

// 矛盾 12: side.go:123 liveStatus and agentd isLive (starting, idle,
// running, waiting) against secretary.go:384 live() (everything but
// stopped, exited, error, ""). ProcessAlive is the first set plus terminal.
func TestProcessAlive(t *testing.T) {
	want := map[string]bool{ProcStarting: true, ProcIdle: true, ProcRunning: true, ProcWaiting: true, ProcTerminal: true}
	for _, raw := range []string{ProcStarting, ProcIdle, ProcRunning, ProcWaiting, ProcTerminal, ProcStopped, ProcExited, ProcError, ProcHandedOff, "", "odd"} {
		if got := ProcessAlive(raw); got != want[raw] {
			t.Errorf("ProcessAlive(%q) = %v", raw, got)
		}
	}
}
