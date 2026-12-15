package client

import "strings"

// SubAgentID is the id of the sub-agent the card sub of parent's
// conversation runs inside it: the Hub names it "<parent>:<tool call>"
// (the sample names its own). "" for a card with a session of its own
// (sub.SessionID) or no call.
func SubAgentID(w *Workspace, parent string, sub *SubAgentRef) string {
	if sub == nil || sub.SessionID != "" || sub.ToolCall == "" || parent == "" {
		return ""
	}
	id := parent + ":" + sub.ToolCall
	if w != nil {
		for _, list := range [][]Agent{w.Agents, w.EndedSubs} {
			for _, a := range list {
				if a.ID == sub.ToolCall && a.ParentID == parent {
					return a.ID
				}
			}
		}
	}
	return id
}

// subAgentOf is the in-program sub-agent id of the workspace that is in no
// list: one that ended (EndedSubs), or one its parent's card names
// ("<parent>:<call>") before the list has it.
func subAgentOf(w *Workspace, id string) (Agent, bool) {
	if w == nil {
		return Agent{}, false
	}
	for _, a := range w.EndedSubs {
		if a.ID == id {
			return a, true
		}
	}
	parent, call, ok := strings.Cut(id, ":")
	if !ok || call == "" {
		return Agent{}, false
	}
	for _, p := range w.Agents {
		if p.ID == parent {
			return Agent{ID: id, TaskID: p.TaskID, ParentID: parent, Name: "Sub-agent", Role: RoleSubagent, Program: p.Program, ProgramName: p.ProgramName,
				Icon: p.Icon, Model: p.Model, ModelIcon: p.ModelIcon, Device: p.Device, Status: StatusDone, Started: p.Started, Updated: p.Updated}, true
		}
	}
	return Agent{}, false
}
