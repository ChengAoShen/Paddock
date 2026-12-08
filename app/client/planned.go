package client

import (
	"encoding/json"
	"strconv"
	"strings"
)

// PlannedMember is a teammate a "Lead + workers" team was set up with
// (the team's roster, internal/team Settings.Roster) and the lead has not
// started yet: the lead starts workers itself, when it hands out work
// (the delegate tool), so until then only the lead is a session.
type PlannedMember struct {
	Name        string `json:"name,omitempty"`
	Role        string `json:"role,omitempty"`
	Program     string `json:"program"`
	ProgramName string `json:"program_name,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Model       string `json:"model,omitempty"`
}

// NotStartedYet is a planned teammate's note.
const NotStartedYet = "Not started yet: the lead starts it when it hands out work"

// rosterOf reads the roster out of a team's settings.
func rosterOf(settings json.RawMessage, progName func(string) string, icon func(string) string) []PlannedMember {
	var set struct {
		Roster []struct {
			Agent string `json:"agent"`
			Model string `json:"model"`
			Name  string `json:"name"`
			Role  string `json:"role"`
		} `json:"roster"`
	}
	if len(settings) == 0 || json.Unmarshal(settings, &set) != nil {
		return nil
	}
	var out []PlannedMember
	for _, r := range set.Roster {
		out = append(out, PlannedMember{Name: r.Name, Role: r.Role, Program: r.Agent, ProgramName: progName(r.Agent), Icon: icon(r.Agent), Model: r.Model})
	}
	return out
}

// Label is the name a planned teammate shows under: its name, else its
// role, else its program.
func (p PlannedMember) Label() string { return nonEmpty(p.Name, p.Role, p.ProgramName, p.Program) }

// StillPlanned are the task's planned teammates that no real member has
// taken the place of: a member of the same name or role does, and else
// each worker of the team that matches nothing takes one of the same
// program (or, failing that, any), so the placeholders go as the lead
// delegates.
func StillPlanned(w *Workspace, t Task) []PlannedMember {
	if w == nil || len(t.Planned) == 0 {
		return nil
	}
	var workers []Agent
	for _, a := range w.Agents {
		if a.TaskID == t.ID && a.Role != RoleLead && a.Role != RoleSubagent {
			workers = append(workers, a)
		}
	}
	left := append([]PlannedMember(nil), t.Planned...)
	take := func(match func(p PlannedMember) bool) bool {
		for i, p := range left {
			if match(p) {
				left = append(left[:i], left[i+1:]...)
				return true
			}
		}
		return false
	}
	var rest []Agent
	for _, a := range workers {
		if !take(func(p PlannedMember) bool {
			return p.Name != "" && strings.EqualFold(p.Name, a.Name) || p.Role != "" && strings.EqualFold(p.Role, a.Name)
		}) {
			rest = append(rest, a)
		}
	}
	for _, a := range rest {
		if !take(func(p PlannedMember) bool { return p.Program == a.Program }) {
			take(func(PlannedMember) bool { return true })
		}
	}
	return left
}

// PlannedAgents are the planned teammates of every team as placeholder
// agents (Planned set, no session) under their lead, for the views that
// draw a team's tree. A team whose lead is not in the workspace has none.
func PlannedAgents(w *Workspace) []Agent {
	if w == nil {
		return nil
	}
	var out []Agent
	for _, t := range w.Tasks {
		if len(t.Planned) == 0 {
			continue
		}
		var lead *Agent
		for i := range w.Agents {
			if w.Agents[i].ID == t.Lead {
				lead = &w.Agents[i]
			}
		}
		if lead == nil {
			continue
		}
		for i, p := range StillPlanned(w, t) {
			out = append(out, Agent{ID: "plan:" + t.ID + ":" + strconv.Itoa(i), TaskID: t.ID, ParentID: lead.ID, Name: p.Label(), Role: RoleWorker,
				Program: p.Program, ProgramName: p.ProgramName, Icon: p.Icon, Model: p.Model, Device: lead.Device,
				Status: StatusQueued, Activity: NotStartedYet, Planned: true, Started: t.Created, Updated: t.Created})
		}
	}
	return out
}
