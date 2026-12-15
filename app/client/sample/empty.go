package sample

import (
	"time"

	"paddock/app/client"
)

// Empty is the workspace of a phone that has not paired with a Hub yet: no
// projects, no agents, nothing moving. Release builds show it where a
// development build shows the sample workspace.
type Empty struct{ *Mock }

// NewEmpty makes the empty workspace.
func NewEmpty() *Empty {
	st := &mockState{sessions: map[string]*client.SessionDetail{}, wfSpecs: map[string]client.WorkflowSpec{}}
	st.ws = client.Workspace{
		Source: "none", Projects: []client.Project{}, Tasks: []client.Task{}, Agents: []client.Agent{}, Approvals: []client.Approval{},
		Messages: []client.TeamMessage{}, Accounts: []client.Account{}, Groups: []client.Group{}, RouteLog: []client.RouteEntry{},
		Programs: []client.Program{}, Devices: []client.Device{}, Library: []client.LibraryItem{}, Deliverables: []client.Deliverable{},
		Defaults: map[string]client.AgentDefault{}, Models: []client.ModelInfo{},
	}
	return &Empty{&Mock{st: st, subs: map[chan client.Change]struct{}{}, closed: make(chan struct{}), delay: 1500 * time.Millisecond}}
}

func (e *Empty) Kind() string { return "none" }
