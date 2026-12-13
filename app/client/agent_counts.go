package client

import "paddock/internal/agents"

// CountAgents reports the same units for the tray and the scoped sidebar summary.
func CountAgents(w *Workspace, scope []Agent) agents.Counts {
	approvals := make(map[string]int)
	for _, approval := range w.Approvals {
		approvals[approval.SessionID]++
	}
	rows := make([]agents.Agent, 0, len(scope))
	for _, a := range scope {
		if a.Planned || a.Draft {
			continue
		}
		role := agents.Role(a.Role)
		switch a.Role {
		case RoleSubagent:
			role = agents.RoleHelper
		case RoleAdvisor, RoleSecretary:
			role = agents.RoleResident
		case "":
			role = agents.RoleWorker
		}
		if a.HandedTo != "" {
			role = agents.RoleHistory
		}
		input := agents.Signals{Process: string(a.Status), Approvals: approvals[a.ID]}
		state := agents.State(a.Status)
		if n := agents.ItemsOf(input); n > 0 {
			state = agents.NeedsYou
		}
		background := 0
		if a.Background {
			background = 1
		}
		rows = append(rows, agents.Agent{Role: role, State: state, Waiting: agents.ItemsOf(input), Background: background})
	}
	return agents.Count(rows)
}
