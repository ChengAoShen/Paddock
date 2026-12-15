package team

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

func (h *Hub) AgentList() string {
	var ids []string
	for _, a := range h.m.Agents() {
		if a.Installed {
			ids = append(ids, a.ID)
		}
	}
	return strings.Join(ids, ", ")
}

// busToolNames says once how the bus tools are named: through the quota
// pool Claude Code defers MCP tools behind its tool search, and an agent
// told only a bare name calls it and fails.
const busToolNames = "The tools are on the `paddock` MCP server: in Claude Code they are named `mcp__paddock__<tool>` (load them with tool search if they are not listed yet); other agents show them as `paddock` tools."

// reportRule is how every brief says what report's statuses mean.
const reportRule = `report(task_id, status, summary): done = the task is over, even if the result is poor; failed = it could not be done; stuck = you need help. The summary is at most three short lines; add files (what you changed) and deliverables when there are any.`

func (h *Hub) leadPrompt(lead store.Session, req CreateTeamRequest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q, the lead of a Paddock agent team: AI coding agents, possibly from other vendors, each in its own git worktree.\n", lead.Name)
	b.WriteString(busToolNames + " Three actions:\n")
	b.WriteString("- delegate(task, agent?, model?, name?) gives a well-described sub-task to a new teammate (its worktree branches from your current files), or with to= to one you have. Each task gets an id; the teammate reports back to you with it, and you are prompted when it does.\n")
	b.WriteString("- send_message(to, text) talks to a teammate by name, to the person (\"you\"), or to an agent of another team (\"project/name\").\n")
	b.WriteString("- " + reportRule + "\n")
	b.WriteString("Split the work, delegate the parts and review what comes back, then report done. Paddock merges a teammate's branch into yours when it reports done; you are told when a merge needs you (a conflict), and only then resolve it.\n")
	if len(req.Workers) > 0 {
		b.WriteString("Suggested teammates (agent / model): ")
		for i, w := range req.Workers {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(FirstNonEmpty(w.Name, w.Role, w.Agent) + " = " + w.Agent)
			if w.Model != "" {
				b.WriteString(" / " + w.Model)
			}
		}
		b.WriteString("\n")
	}
	if l := h.AgentList(); l != "" {
		fmt.Fprintf(&b, "Agent programs available on this machine: %s.\n", l)
	}
	return b.String()
}

func (h *Hub) versionsLeadPrompt(lead store.Session, vs []store.Session) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q, the lead of a Paddock agent team. %d agents are each doing their own version of the task below, independently, in their own git worktrees:\n", lead.Name, len(vs))
	for _, v := range vs {
		fmt.Fprintf(&b, "- %s (%s", v.Name, v.Agent)
		if v.Model != "" {
			b.WriteString(" / " + v.Model)
		}
		fmt.Fprintf(&b, "): branch %s, worktree %s\n", v.Branch, v.Worktree)
	}
	b.WriteString(busToolNames + " Wait for their reports with wait_for_message (each reports when done). Then compare the versions (e.g. `git diff HEAD...<branch>` and by reading their worktrees), pick the best one (or combine the best parts), merge it into your branch, and finish with report(status=\"done\", summary) explaining your choice. Do not do the task yourself before the versions arrive.")
	return b.String()
}

// teamActions is what a teammate's brief says about the bus.
func teamActions() string {
	return " " + busToolNames + " send_message(to, text) asks a teammate (by name) or the person (\"you\"); delegate gives part of the work to a new agent. When the task is over, commit your work on your branch if you can and call " + reportRule
}

// idleWorkerNote is what a teammate started with no task is told with the
// first message it gets: its place on the team and the bus.
func idleWorkerNote(me, lead store.Session) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q", me.Name)
	if me.Role != "" {
		fmt.Fprintf(&b, " (%s)", me.Role)
	}
	fmt.Fprintf(&b, " on a Paddock agent team, working under %q; you have no task yet: the next message is it, with its task id.", lead.Name)
	if me.Branch != "" {
		fmt.Fprintf(&b, " You work in your own git worktree on branch %s.", me.Branch)
	}
	b.WriteString(teamActions())
	return b.String()
}

func workerPrompt(me, lead store.Session, task, ref string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q", me.Name)
	if me.Role != "" {
		fmt.Fprintf(&b, " (%s)", me.Role)
	}
	fmt.Fprintf(&b, " on a Paddock agent team; %q gave you the task below", lead.Name)
	if ref != "" {
		fmt.Fprintf(&b, " (task id %s: give it as task_id when you report)", ref)
	}
	b.WriteString(".")
	if me.Branch != "" {
		fmt.Fprintf(&b, " You work in your own git worktree on branch %s.", me.Branch)
	}
	b.WriteString(teamActions())
	b.WriteString("\n\n## Task\n\n")
	b.WriteString(task)
	return b.String()
}

// DelegateRequest is a delegate call (from an agent or the board).
type DelegateRequest struct {
	Task  string `json:"task"`
	To    string `json:"to,omitempty"`
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Mode and Effort are the new teammate's (its delegator's own mode when empty,
	// and the program's own effort).
	Mode   string `json:"mode,omitempty"`
	Effort string `json:"effort,omitempty"`
	Device string `json:"device,omitempty"`
	// Dir is the project's checkout on Device (default the delegator's
	// repository path).
	Dir string `json:"dir,omitempty"`
	// Name is the new teammate's name: a 2-6 character role name like
	// 后端, 测试 or 代码审查 (see names.go); without one it is generated
	// from the task.
	Name string `json:"name,omitempty"`
	Role string `json:"role,omitempty"`
	// Parent is the agent of the team the new one works under and reports
	// to (POST /v1/sessions/{id}/delegate; default the team's lead).
	Parent string `json:"parent,omitempty"`

	Keep bool `json:"keep,omitempty"`

	byUser bool // the person delegated (the team API): Name is theirs
}

func (h *Hub) delegate(ctx context.Context, me store.Session, r DelegateRequest) (mcpbus.Result, error) {
	if strings.TrimSpace(r.Task) == "" {
		return mcpbus.Errorf("describe the task"), nil
	}
	me = h.EnsureTeam(me)
	if r.To != "" {
		recips, target, err := h.resolve(me, r.To)
		if err != nil || target == store.ToHuman || target == store.ToAll {
			if err == nil {
				err = errors.New("delegate to one teammate")
			} else if l, ferr := h.findOther(me, strings.TrimSpace(strings.TrimPrefix(r.To, "@"))); ferr == nil && !sameTeam(l.Session, me) {
				// xteam.go: another team's agent takes messages only
				err = fmt.Errorf("%s is not on your team: delegate works only inside your team; use send_message to ask an agent of another team", l.label())
			}
			return mcpbus.Errorf("%v", err), nil
		}
		if err := h.PrepareDelegation(ctx, target); err != nil {
			return mcpbus.Errorf("cannot resume %s: %v", h.NameOf(target), err), nil
		}
		if r.Mode != "" {
			if !r.byUser && !modeWithinCeiling(r.Mode, h.ceilingFor(me)) {
				return mcpbus.Errorf("%s", ceilingError(r.Mode, h.ceilingFor(me))), nil
			}
			// For this task only: the mode it had comes back when it
			// reports done or failed (EndTask ends the grant).
			if agentd.NormalizeMode(r.Mode) != h.modeOf(target) {
				if _, err := h.m.SetMode(ctx, target, agentd.ModeSetRequest{Mode: r.Mode, Duration: "task", Reason: "delegated by " + h.NameOf(me.ID)}); err != nil {
					return mcpbus.Errorf("cannot set %s to %s: %v", h.NameOf(target), r.Mode, err), nil
				}
			}
		}
		by := me.ID
		if r.byUser {
			by = store.ToHuman
		}
		x, _ := h.db.Session(target)
		ref := h.GiveTask(by, x, r.Task)
		if _, err := h.Send(store.BusMessage{Team: me.Team, From: me.ID, FromName: me.Name, To: target, Kind: "task",
			Text: strings.TrimRight(r.Task, "\n") + "\n\n" + ReportNote(ref)}, recips); err != nil {
			return mcpbus.Result{}, err
		}
		return JSONResult(map[string]any{"task_id": ref, "sent_to": h.NameOf(target), "session": target,
			"note": "They report back to you with this task id."}), nil
	}
	if !r.byUser && r.Mode != "" && !modeWithinCeiling(r.Mode, h.ceilingFor(me)) {
		return mcpbus.Errorf("%s", ceilingError(r.Mode, h.ceilingFor(me))), nil
	}
	spec := MemberSpec{Agent: r.Agent, Model: r.Model, Mode: r.Mode, Effort: r.Effort, Name: r.Name, Role: r.Role, Device: r.Device, Dir: r.Dir}
	if spec.Agent == "" {
		// The team's roster suggests one; else the same program as me.
		spec = fromRoster(h.Settings(me.Team).Roster, spec, r.Role, r.Name)
		if spec.Agent == "" {
			spec.Agent = me.Agent
		}
	}
	if spec.Mode == "" {
		// The mode the person gave this program's row when the team was
		// made (else the lead's, in spawnWorker).
		for _, w := range h.Settings(me.Team).Roster {
			if w.Agent == spec.Agent && w.Mode != "" {
				spec.Mode = w.Mode
				break
			}
		}
	}
	if _, ok := FindAgent(h.m.Agents(), spec.Agent); !ok && agentd.IsLocalNode(spec.Device) {
		return mcpbus.Errorf("unknown agent %q (available: %s)", spec.Agent, h.AgentList()), nil
	}
	nm, auto := h.delegateName(me, r)
	origin := "delegate"
	if !r.Keep && !r.byUser {
		origin = originDelegateOnce
	}
	x, meta, err := h.spawnWorker(ctx, me, me.Team, spec, nm, FirstNonEmpty(r.Role, "worker"), r.Task, origin)
	if err != nil {
		return mcpbus.Errorf("could not start %s: %v", spec.Agent, err), nil
	}
	if origin == originDelegateOnce {
		// the policy is its seat's: it stays across a hand-off
		h.setSleep(x.ID, ReclaimDone)
	}
	if auto {
		h.autoName(x.ID, r.Task)
	}
	return JSONResult(map[string]any{"task_id": h.taskOf(x.ID), "started": x.Name, "session": x.ID, "agent": x.Agent, "model": x.Model,
		"branch": meta.Branch, "worktree": meta.Worktree, "device": x.Device,
		"note": "It works on its own and reports back to you with this task id (you will be prompted)."}), nil
}

// fromRoster fills a delegation that names no program from the roster's
// row for that role or name: the first that matches, its program and its
// model together. (Going on through the rows left one row's model on a
// later row's program.) A model the delegator named was named without a
// program, so it is for its own: it stays only when the row's program is
// that one or the row has none.
func fromRoster(roster []MemberSpec, spec MemberSpec, role, name string) MemberSpec {
	for _, w := range roster {
		if w.Agent == "" || !(role != "" && strings.EqualFold(w.Role, role) || name != "" && strings.EqualFold(w.Name, name)) {
			continue
		}
		spec.Agent, spec.Model = w.Agent, FirstNonEmpty(w.Model, spec.Model)
		spec.Device, spec.Dir = FirstNonEmpty(spec.Device, w.Device), FirstNonEmpty(spec.Dir, w.Dir)
		break
	}
	return spec
}

// PrepareDelegation starts a stopped member and waits for its adapter so
// a startup failure is reported to the delegator before storing the task.
func (h *Hub) PrepareDelegation(ctx context.Context, id string) error {
	h.memberMu.Lock()
	meta, err := h.m.Session(id)
	restarting := err == nil && !meta.Offline && meta.Status == agentd.StatusStopped && meta.StopReason == agentd.StopIdle
	if err == nil && !meta.Offline && meta.Remote == "" {
		err = agentd.CheckSessionDir(meta)
	}
	if err == nil && !meta.Offline {
		switch {
		case meta.Status == agentd.StatusStopped && !restarting:
			err = errors.New("the conversation was stopped by the person")
		case meta.Status == agentd.StatusExited || meta.Status == agentd.StatusError:
			err = errors.New(FirstNonEmpty(meta.Error, "the conversation has ended"))
		default:
			once := false
			if row, err := h.db.Session(id); err == nil {
				once = h.sleepsWhenDone(row)
			}
			_, err = h.db.UpdateSession(id, func(x *store.Session) {
				if once {
					x.ReportStatus, x.ReportSummary = "", ""
				}
			})
		}
	}
	if err == nil && restarting {
		meta, err = h.m.Resume(ctx, id)
	}
	h.memberMu.Unlock()
	if err != nil {
		return err
	}
	if meta.Offline {
		return errors.New("the member's machine is offline")
	}
	if !restarting && meta.Status != agentd.StatusStarting {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		switch meta.Status {
		case agentd.StatusStopped, agentd.StatusExited, agentd.StatusError:
			return errors.New(FirstNonEmpty(meta.Error, "the session stopped during startup"))
		case agentd.StatusStarting:
		default:
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the agent to start: %w", ctx.Err())
		case <-tick.C:
			meta, err = h.m.Session(id)
			if err != nil {
				return err
			}
			if meta.Offline {
				return errors.New("the member's machine went offline")
			}
		}
	}
}

// ceilingError says what mode a delegation may ask for and how to raise it.
func ceilingError(asked, ceiling string) string {
	return fmt.Sprintf("requested mode %q exceeds your own mode %q (a teammate gets no more than its delegator); ask the person to switch you to %q first", asked, ceiling, asked)
}
