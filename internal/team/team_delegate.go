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

func (h *Hub) agentList() string {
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

func (h *Hub) leadPrompt(lead store.Session, req CreateTeamRequest) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q, the lead of a Paddock agent team. Your teammates are AI coding agents, possibly from other vendors, each working in its own git worktree.\n", lead.Name)
	b.WriteString(busToolNames + " Use them:\n")
	b.WriteString("- delegate(task, agent?, model?, name?, role?) hands a well-described sub-task to a new teammate (it starts in a worktree branched from your current files);\n")
	b.WriteString("- send_message / read_inbox / wait_for_message to coordinate (\"you\" is the person supervising);\n")
	b.WriteString("- list_teammates to see who is doing what; present to show finished files to the person.\n")
	b.WriteString("Workers report back to you when they are done; you will also be prompted when messages arrive. Split the work, delegate the parts, then review and merge their branches into yours (git merge or cherry-pick). Finish with report(status=\"done\", summary).\n")
	if len(req.Workers) > 0 {
		b.WriteString("Suggested teammates (agent / model): ")
		for i, w := range req.Workers {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(firstNonEmpty(w.Name, w.Role, w.Agent) + " = " + w.Agent)
			if w.Model != "" {
				b.WriteString(" / " + w.Model)
			}
		}
		b.WriteString("\n")
	}
	if l := h.agentList(); l != "" {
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
	b.WriteString(busToolNames + " Wait for their reports with wait_for_message (they report when done). Then compare the versions (e.g. `git diff HEAD...<branch>` and by reading their worktrees), pick the best one (or combine the best parts), merge it into your branch, and finish with report(status=\"done\", summary) explaining your choice. Do not do the task yourself before the versions arrive.")
	return b.String()
}

// idleWorkerNote is what a teammate started with no task is told with the
// first message it gets: its place on the team and the bus.
func idleWorkerNote(me, lead store.Session) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q", me.Name)
	if me.Role != "" {
		fmt.Fprintf(&b, " (%s)", me.Role)
	}
	fmt.Fprintf(&b, " on a Paddock agent team, working under %q; you have no task yet: the next message is it.", lead.Name)
	if me.Branch != "" {
		fmt.Fprintf(&b, " You work in your own git worktree on branch %s.", me.Branch)
	}
	b.WriteString(" " + busToolNames + " Use them to coordinate: list_teammates, send_message (to a teammate's name, or \"you\" for the person supervising), read_inbox / wait_for_message.")
	b.WriteString(" When you finish a task, commit your work on your branch if you can and call report(status=\"done\", summary=...).")
	return b.String()
}

func workerPrompt(me, lead store.Session, task string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "You are %q", me.Name)
	if me.Role != "" {
		fmt.Fprintf(&b, " (%s)", me.Role)
	}
	fmt.Fprintf(&b, " on a Paddock agent team; %q gave you the task below.", lead.Name)
	if me.Branch != "" {
		fmt.Fprintf(&b, " You work in your own git worktree on branch %s.", me.Branch)
	}
	b.WriteString(" " + busToolNames + " Use them to coordinate: list_teammates, send_message (to a teammate's name, or \"you\" for the person supervising), read_inbox / wait_for_message.")
	b.WriteString(" When you finish, commit your work on your branch if you can and call report(status=\"done\", summary=...) — that is how the lead learns you are done. If you are stuck, report(status=\"blocked\", ...).\n\n## Task\n\n")
	b.WriteString(task)
	return b.String()
}

// DelegateRequest is a delegate call (from an agent or the board).
type DelegateRequest struct {
	Task  string `json:"task"`
	To    string `json:"to,omitempty"`
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Mode and Effort are the new teammate's (the team's mode when empty,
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
	me = h.ensureTeam(me)
	if r.To != "" {
		recips, target, err := h.resolve(me, r.To)
		if err != nil || target == store.ToHuman || target == store.ToAll {
			if err == nil {
				err = errors.New("delegate to one teammate")
			}
			return mcpbus.Errorf("%v", err), nil
		}
		if err := h.prepareDelegation(ctx, target); err != nil {
			return mcpbus.Errorf("cannot resume %s: %v", h.nameOf(target), err), nil
		}
		if r.Mode != "" {
			if !r.byUser && !modeWithinCeiling(r.Mode, h.ceilingFor(me)) {
				return mcpbus.Errorf("%s", ceilingError(r.Mode, h.ceilingFor(me))), nil
			}
			if _, err := h.m.SetMode(ctx, target, agentd.ModeSetRequest{Mode: r.Mode, Reason: "delegated by " + h.nameOf(me.ID)}); err != nil {
				return mcpbus.Errorf("cannot set %s to %s: %v", h.nameOf(target), r.Mode, err), nil
			}
		}
		if _, err := h.Send(store.BusMessage{Team: me.Team, From: me.ID, FromName: me.Name, To: target, Kind: "task", Text: r.Task}, recips); err != nil {
			return mcpbus.Result{}, err
		}
		return mcpbus.Text(fmt.Sprintf("Task sent to %s; they will report back to you.", h.nameOf(target))), nil
	}
	if !r.byUser && r.Mode != "" && !modeWithinCeiling(r.Mode, h.ceilingFor(me)) {
		return mcpbus.Errorf("%s", ceilingError(r.Mode, h.ceilingFor(me))), nil
	}
	spec := MemberSpec{Agent: r.Agent, Model: r.Model, Mode: r.Mode, Effort: r.Effort, Name: r.Name, Role: r.Role, Device: r.Device, Dir: r.Dir}
	if spec.Agent == "" {
		// The team's roster suggests one; else the same program as me.
		spec = fromRoster(h.settings(me.Team).Roster, spec, r.Role, r.Name)
		if spec.Agent == "" {
			spec.Agent = me.Agent
		}
	}
	if spec.Mode == "" {
		// The mode the person gave this program's row when the team was
		// made (else the lead's, in spawnWorker).
		for _, w := range h.settings(me.Team).Roster {
			if w.Agent == spec.Agent && w.Mode != "" {
				spec.Mode = w.Mode
				break
			}
		}
	}
	if spec.Mode == "" {
		spec.Mode = h.modeOf(me.ID) // a new teammate starts in its delegator's mode
	}
	if _, ok := findAgent(h.m.Agents(), spec.Agent); !ok && agentd.IsLocalNode(spec.Device) {
		return mcpbus.Errorf("unknown agent %q (available: %s)", spec.Agent, h.agentList()), nil
	}
	nm, auto := h.delegateName(me, r)
	origin := "delegate"
	if !r.Keep && !r.byUser {
		origin = originDelegateOnce
	}
	x, meta, err := h.spawnWorker(ctx, me, me.Team, spec, nm, firstNonEmpty(r.Role, "worker"), r.Task, origin)
	if err != nil {
		return mcpbus.Errorf("could not start %s: %v", spec.Agent, err), nil
	}
	if auto {
		h.autoName(x.ID, r.Task)
	}
	return jsonResult(map[string]any{"started": x.Name, "session": x.ID, "agent": x.Agent, "model": x.Model,
		"branch": meta.Branch, "worktree": meta.Worktree, "device": x.Device,
		"note": "It works on its own and reports back to you (you will be prompted, or use wait_for_message)."}), nil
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
		spec.Agent, spec.Model = w.Agent, firstNonEmpty(w.Model, spec.Model)
		spec.Device, spec.Dir = firstNonEmpty(spec.Device, w.Device), firstNonEmpty(spec.Dir, w.Dir)
		break
	}
	return spec
}

// prepareDelegation starts a stopped member and waits for its adapter so
// a startup failure is reported to the delegator before storing the task.
func (h *Hub) prepareDelegation(ctx context.Context, id string) error {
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
			err = errors.New(firstNonEmpty(meta.Error, "the conversation has ended"))
		default:
			_, err = h.db.UpdateSession(id, func(x *store.Session) {
				if x.Origin == originDelegateOnce {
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
			return errors.New(firstNonEmpty(meta.Error, "the session stopped during startup"))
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
	return fmt.Sprintf("requested mode %q exceeds the team ceiling %q (the higher of the team's mode setting and your own mode); raise it by setting the team's mode or by asking the person to switch you to %q", asked, ceiling, asked)
}
