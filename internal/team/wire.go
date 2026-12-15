package team

import (
	"paddock/internal/agents"
	"paddock/internal/store"
)

// Teammate is how list_agents shows a member: a thin wire view of an
// agents.Agent. Its JSON is what agents read; TestGoldenListTeammates pins it.
type Teammate struct {
	Name     string `json:"name"`
	Session  string `json:"session,omitempty"`
	Role     string `json:"role,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Model    string `json:"model,omitempty"`
	Status   string `json:"status,omitempty"`
	Device   string `json:"device,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Report   string `json:"report,omitempty"`
	You      bool   `json:"you,omitempty"`
}

// teammateOf: identity, program, branch and worktree come from a; the
// row's own role, model, device and report text keep their old wire form.
func teammateOf(a agents.Agent, x store.Session, status string, you bool) Teammate {
	t := Teammate{Name: x.Name, Session: a.ID, Role: x.Role, Agent: a.Program, Model: x.Model, Status: status,
		Device: x.Device, Branch: a.Branch, Worktree: a.Worktree, You: you}
	if t.Name == "" {
		t.Name = a.ID
	}
	if x.ReportStatus != "" {
		t.Report = x.ReportStatus + ": " + x.ReportSummary
	}
	return t
}

// OverviewAgent is one agent in overview, a wire view of an agents.Agent.
type OverviewAgent struct {
	Session string `json:"session"`
	Name    string `json:"name,omitempty"`
	Title   string `json:"title,omitempty"`
	// Kind is solo, team lead or team member.
	Kind   string `json:"kind,omitempty"`
	Agent  string `json:"agent"`
	Model  string `json:"model,omitempty"`
	Status string `json:"status"`
	// State is agents.StateOf of the session (internal/agents).
	State    agents.State `json:"state"`
	Project  string       `json:"project,omitempty"`
	Team     string       `json:"team,omitempty"`
	Device   string       `json:"device,omitempty"`
	Report   string       `json:"report,omitempty"`
	Error    string       `json:"error,omitempty"`
	Waiting  int          `json:"waiting_approvals,omitempty"`
	Turns    int          `json:"turns"`
	Updated  string       `json:"updated"`
	Mode     string       `json:"mode,omitempty"`
	Worktree bool         `json:"worktree,omitempty"`
}
