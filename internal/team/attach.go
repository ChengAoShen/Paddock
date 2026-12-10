package team

import (
	"context"
	"errors"
	"fmt"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// Moving an existing agent in the team hierarchy (the board's graph: a
// line dragged from one agent to another, or "Move under…").
//
//	POST /v1/sessions/{id}/attach  {parent}: id works under parent from now on
//	POST /v1/sessions/{id}/detach  {}: id leaves its team, solo again
//
// Delegating starts a new agent under a lead; attaching moves one that
// already runs. Neither restarts anything: every session has the
// `paddock` MCP server from its start, and its tools read the session's
// team and parent from the store at each call, so a moved agent has its
// new team's bus (list_teammates, send_message, report to its new lead)
// at its next tool call.

// AttachRequest puts a session under another.
type AttachRequest struct {
	Parent string `json:"parent"`
}

// statusMerged marks a team whose members all moved into another team: it
// has none left and is off the board.
const statusMerged = "merged"

// AttachSession makes session id work under parent. The rules:
//
//   - both are agent sessions of this Hub (not sub-agents, side threads or
//     handed-off ones); they may run on different computers of it, as a
//     delegated worker may, since the bus goes through the Hub. A session
//     of another Hub is not in this store and is refused as unknown;
//   - not under itself, nor under one of its own descendants (a cycle),
//     nor again under the parent it already has;
//   - a parent in no team becomes the lead of a new team (as delegating
//     from a solo session does); a parent in a team takes id into that
//     team, directly under itself;
//   - id moves with everything below it (its workers, forks, sub-agents);
//     when id (or what moves with it) leads its own team, that whole team
//     moves: its other top-level members stay under their old lead, and
//     the emptied team is marked merged and leaves the board;
//   - what moves takes the parent's team, so the project of the parent's
//     team (a team's project is its task's);
//   - names stay unique in the team (a clash gets a number; the system name
//     "lead" of an old lead becomes its agent program's name), and id's
//     role is "worker" unless it had another one in a team;
//   - both get a notice in their conversations ("X now works under Y") and
//     a note with their next prompt telling them, the moved agent that it
//     reports to its new lead.
func (h *Hub) AttachSession(ctx context.Context, id string, r AttachRequest) (OpResult, error) {
	if r.Parent == "" {
		return OpResult{}, badRequest(errors.New("give the agent to put it under (parent)"))
	}
	if r.Parent == id {
		return OpResult{}, badRequest(errors.New("an agent cannot work under itself"))
	}
	me, err := h.attachable(id)
	if err != nil {
		return OpResult{}, err
	}
	// An agent dropped on one that was handed off goes under the agent
	// that took its place: the place is what the person pointed at.
	r.Parent = h.holder(r.Parent)
	if r.Parent == id {
		return OpResult{}, badRequest(errors.New("an agent cannot work under itself"))
	}
	parent, err := h.attachable(r.Parent)
	if err != nil {
		return OpResult{}, err
	}
	if me.Parent == parent.ID && me.Team != "" && me.Team == parent.Team {
		return OpResult{}, badRequest(fmt.Errorf("%s already works under %s", label(me), label(parent)))
	}
	sub, err := h.db.Subtree(id)
	if err != nil {
		return OpResult{}, err
	}
	for _, s := range sub {
		if s == parent.ID {
			return OpResult{}, badRequest(fmt.Errorf("%s works under %s: it cannot be its lead too", label(parent), label(me)))
		}
	}
	oldTeam, oldParent := me.Team, me.Parent
	parent = h.ensureTeam(parent)
	if parent.Team == "" {
		return OpResult{}, fmt.Errorf("could not make a team for %s", label(parent))
	}
	team := parent.Team

	// What moves: id's subtree, and its old team whole when the old lead
	// is in it (a team does not stay without its lead).
	// A team's advisor never moves: it is the old team's, and ends with it
	// when the whole team moves (advisor.go).
	moving := map[string]bool{}
	for _, s := range sub {
		if x, err := h.db.Session(s); err == nil && x.Kind != store.KindSide && x.Kind != store.KindAdvisor {
			moving[s] = true
		}
	}
	var oldLead string
	whole := false
	if oldTeam != "" && oldTeam != team {
		if t, err := h.db.Team(oldTeam); err == nil {
			oldLead = t.Lead
			whole = moving[t.Lead]
		}
	}
	if whole {
		all, _ := h.db.TeamSessions(oldTeam)
		for _, x := range all {
			if x.Kind != store.KindSide && x.Kind != store.KindAdvisor {
				moving[x.ID] = true
			}
		}
	}

	// The new place: parent, team, project (the team's task says it).
	var ids []string
	for s := range moving {
		ids = append(ids, s)
	}
	for _, s := range ids {
		_, err := h.db.UpdateSession(s, func(x *store.Session) {
			x.Team = team
			switch {
			case x.ID == id:
				x.Parent = parent.ID
				if x.Role == "" || x.Role == "lead" {
					x.Role = "worker"
				}
			case whole && x.ID != oldLead && (x.Parent == "" || x.Parent == x.ID || !moving[x.Parent]):
				// A top-level member of the old team stays under its lead.
				x.Parent = oldLead
			}
		})
		if err != nil {
			return OpResult{}, err
		}
	}
	if err := h.db.SetProject(ids, ""); err != nil {
		return OpResult{}, err
	}
	// The old team: without its lead it is merged (empty), else its lead
	// stays. In the same team, a lead that moved under a member's tree
	// leaves the lead to the root above it.
	if whole {
		// Its messages and deliverables go with it: the board shows a
		// team's history by the team.
		if err := h.db.MoveTeamRecords(oldTeam, team); err != nil {
			h.log.Warn("team history not moved", "from", oldTeam, "to", team, "err", err)
		}
		if c, ok := h.advisorOf(oldTeam); ok {
			h.dropAdvisor(ctx, oldTeam, c)
		}
		_, _ = h.db.UpdateTeam(oldTeam, func(t *store.Team) { t.Status, t.Lead = statusMerged, "" })
		h.teamEvent(oldTeam, "team", map[string]string{"status": statusMerged, "into": team})
	} else if oldTeam == team {
		if t, err := h.db.Team(team); err == nil && t.Lead == id {
			root := h.rootOf(parent)
			_, _ = h.db.UpdateTeam(team, func(t *store.Team) { t.Lead = root })
		}
	}

	// Names unique in the new team, id's first.
	order := append([]string{id}, ids...)
	seen := map[string]bool{}
	for _, s := range order {
		if seen[s] {
			continue
		}
		seen[s] = true
		x, err := h.db.Session(s)
		if err != nil || x.Kind != store.KindAgent {
			continue
		}
		want, source := x.Name, firstNonEmpty(x.NameSource, store.NameSystem)
		if want == "" || (systemLeadName(want) && source == store.NameSystem) {
			// The program by its name (Claude Code), not its id (claude).
			want = firstNonEmpty(h.programName(x.Agent), "Agent")
		}
		if _, err := h.setName(s, want, source, nil); err != nil {
			h.log.Debug("name after attach", "session", s, "err", err)
		}
	}
	me, _ = h.db.Session(id)
	parent, _ = h.db.Session(parent.ID)

	h.teamEvent(team, "attached", map[string]any{"session": id, "parent": parent.ID, "sessions": ids})
	if oldTeam != "" && oldTeam != team && !whole {
		h.teamEvent(oldTeam, "detached", map[string]string{"session": id, "into": team})
	}
	what := label(me) + " now works under " + label(parent)
	// Each side's notice is worded for its reader: the same sentence in
	// both conversations is ambiguous when the names are generic.
	h.m.Publish(id, agentd.EventNotice, map[string]string{"message": "You now work under " + labelWith(parent)})
	h.m.Publish(parent.ID, agentd.EventNotice, map[string]string{"message": labelWith(me) + " now works under you"})
	if oldParent != "" && oldParent != parent.ID {
		if op, err := h.db.Session(oldParent); err == nil && op.Kind == store.KindAgent {
			h.m.Publish(oldParent, agentd.EventNotice, map[string]string{"message": labelWith(me) + " no longer works under you: it moved under " + label(parent)})
			h.addPrefix(oldParent, fmt.Sprintf("[Paddock team] %q no longer works under you: the person moved it under %q. Do not wait for its report.", me.Name, parent.Name))
		}
	}
	h.addPrefix(id, fmt.Sprintf("[Paddock team] The person moved you into a Paddock agent team: you now work under %q (%s), your lead. "+
		busToolNames+" Use them to coordinate: list_teammates, send_message (to %q, a teammate's name, or \"you\" for the person), read_inbox / wait_for_message. "+
		"When you finish your current work, report(status=\"done\", summary=...) so your lead learns it; if you are stuck, report(status=\"blocked\", ...). Your name in the team is %q.",
		parent.Name, describe(parent), parent.Name, me.Name))
	if c, ok := h.advisorOf(team); ok {
		h.addPrefix(id, "[Paddock team] "+advisorNote(c))
	}
	h.addPrefix(parent.ID, fmt.Sprintf("[Paddock team] The person put %q (%s) under you: it is now one of your team's agents and reports to you. "+
		"Give it work with delegate(task, to=%q) or send_message, and see the team with list_teammates. "+busToolNames, me.Name, describe(me), me.Name))
	return OpResult{Session: id, Sessions: ids, Note: what}, nil
}

// DetachSession takes session id (with what is below it) out of its team:
// it works under no one again. Alone it is a solo session; with agents
// below it, it leads a new team of them. A team's lead is under no one
// and is refused.
func (h *Hub) DetachSession(ctx context.Context, id string) (OpResult, error) {
	me, err := h.attachable(id)
	if err != nil {
		return OpResult{}, err
	}
	if me.Team == "" && me.Parent == "" {
		return OpResult{}, badRequest(fmt.Errorf("%s works under no one", label(me)))
	}
	if me.Team != "" {
		if t, err := h.db.Team(me.Team); err == nil && t.Lead == id {
			return OpResult{}, badRequest(fmt.Errorf("%s leads its team: it works under no one", label(me)))
		}
	}
	oldTeam, oldParent := me.Team, me.Parent
	if err := h.db.Detach(id, ""); err != nil {
		return OpResult{}, err
	}
	sub, _ := h.db.Subtree(id)
	var below []string
	for _, s := range sub {
		if x, err := h.db.Session(s); err == nil && s != id && x.Kind != store.KindSide {
			below = append(below, s)
		}
	}
	me, _ = h.db.UpdateSession(id, func(x *store.Session) {
		if x.Role == "worker" {
			x.Role = ""
		}
	})
	if len(below) > 0 {
		// Its own team: it leads the agents below it.
		me = h.ensureTeam(me)
		for _, s := range below {
			_, _ = h.db.UpdateSession(s, func(x *store.Session) { x.Team = me.Team })
		}
		_ = h.db.SetProject(append([]string{id}, below...), "")
	}
	h.teamEvent(oldTeam, "detached", map[string]string{"session": id})
	what := label(me) + " works on its own now"
	h.m.Publish(id, agentd.EventNotice, map[string]string{"message": "You work on your own now: no one is your lead"})
	h.addPrefix(id, "[Paddock team] The person took you out of your team: you no longer work under a lead and need not report to one.")
	if op, err := h.db.Session(oldParent); err == nil && op.Kind == store.KindAgent {
		h.m.Publish(oldParent, agentd.EventNotice, map[string]string{"message": labelWith(me) + " no longer works under you"})
		h.addPrefix(oldParent, fmt.Sprintf("[Paddock team] %q no longer works under you: the person took it out of the team. Do not wait for its report.", me.Name))
	}
	return OpResult{Session: id, Sessions: append([]string{id}, below...), Note: what}, nil
}

// holder is the session that holds id's place now: id itself, or, for a
// session that was handed off (kept as history under the one that took
// over), the end of that chain.
func (h *Hub) holder(id string) string {
	for range 32 {
		x, err := h.db.Session(id)
		if err != nil || x.Status != "handed_off" || x.Role != RoleHistory || x.Parent == "" {
			break
		}
		id = x.Parent
	}
	return id
}

// attachable is an agent session that can be moved or be moved under.
func (h *Hub) attachable(id string) (store.Session, error) {
	h.Flush()
	x, err := h.db.Session(id)
	if errors.Is(err, store.ErrNotFound) {
		x = h.ensureRow(id)
		if x.Agent == "" {
			return x, notFound(fmt.Errorf("no session %s", id))
		}
	} else if err != nil {
		return x, err
	}
	switch {
	case x.Kind == store.KindSubagent:
		return x, badRequest(fmt.Errorf("%s is a sub-agent its agent runs itself", label(x)))
	case x.Kind != store.KindAgent:
		return x, badRequest(fmt.Errorf("%s is not an agent", label(x)))
	case x.Status == "handed_off":
		return x, badRequest(fmt.Errorf("%s was handed off and is kept as history: move the agent that took over", label(x)))
	}
	if c, err := h.db.Conversation(id); err == nil && !c.DeletedAt.IsZero() {
		return x, badRequest(fmt.Errorf("%s is deleted", label(x)))
	}
	return x, nil
}

// programName is an agent program's name as people know it (Claude Code
// for claude), its id when agentd does not know it.
func (h *Hub) programName(id string) string {
	for _, a := range h.m.Agents() {
		if a.ID == id && a.Name != "" {
			return a.Name
		}
	}
	return id
}

// rootOf is the top of x's chain of parents within its team.
func (h *Hub) rootOf(x store.Session) string {
	for i := 0; i < 64 && x.Parent != "" && x.Parent != x.ID; i++ {
		p, err := h.db.Session(x.Parent)
		if err != nil || p.Team != x.Team {
			break
		}
		x = p
	}
	return x.ID
}

// label names a session for a person.
// labelWith is the name and the agent program: "Ann (claude)".
func labelWith(x store.Session) string {
	if x.Agent == "" {
		return label(x)
	}
	return label(x) + " (" + x.Agent + ")"
}

func label(x store.Session) string {
	return firstNonEmpty(x.Name, x.Title, x.Agent, x.ID)
}
