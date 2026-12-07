package client

import "time"

// Empty is the workspace of a phone that has not paired with a Hub yet: no
// projects, no agents, nothing moving. Release builds show it where a
// development build shows the sample workspace.
type Empty struct{ *Mock }

// NewEmpty makes the empty workspace.
func NewEmpty() *Empty {
	st := &mockState{sessions: map[string]*SessionDetail{}, wfSpecs: map[string]WorkflowSpec{}}
	st.ws = Workspace{
		Source: "none", Projects: []Project{}, Tasks: []Task{}, Agents: []Agent{}, Approvals: []Approval{},
		Messages: []TeamMessage{}, Accounts: []Account{}, Groups: []Group{}, RouteLog: []RouteEntry{},
		Programs: []Program{}, Devices: []Device{}, Library: []LibraryItem{}, Deliverables: []Deliverable{},
		Defaults: map[string]AgentDefault{}, Models: []ModelInfo{},
	}
	return &Empty{&Mock{st: st, subs: map[chan Change]struct{}{}, closed: make(chan struct{}), delay: 1500 * time.Millisecond}}
}

func (e *Empty) Kind() string { return "none" }
