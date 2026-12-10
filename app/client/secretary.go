package client

import (
	"context"
	"time"
)

// The secretary (秘书): one standing conversation per Hub with an agent
// that oversees every team for the person (internal/team secretary.go).
// Its conversation is an ordinary session (Session works for it), of no
// team and in no list; Workspace.Secretary says how it is.

// What the secretary may do (Secretary.Act).
const (
	SecretaryAdvise = "advise" // suggestions only
	SecretaryAnswer = "answer" // and answer routine approvals and questions
)

// SecretarySettings are Settings › Secretary.
type SecretarySettings struct {
	Enabled bool `json:"enabled"`
	// Agent is the agent program, Model its model ("" its default).
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	// Act is SecretaryAdvise or SecretaryAnswer; Control lets it stop and
	// resume agents.
	Act     string `json:"act"`
	Control bool   `json:"control,omitempty"`
	// Brief hands it what newly needs the person, at most HourlyCap
	// times an hour.
	Brief     bool `json:"brief"`
	HourlyCap int  `json:"hourly_cap"`
	// Lang is the app's language: it answers in it.
	Lang string `json:"lang,omitempty"`
}

// Secretary is how the secretary is.
type Secretary struct {
	SecretarySettings
	// Session is its conversation ("" before it first starts), Status that
	// session's.
	Session   string `json:"session,omitempty"`
	Status    string `json:"status,omitempty"`
	AgentName string `json:"agent_name,omitempty"`
	// Notes is its NOTES.md (its memory), in its folder Dir.
	Dir   string `json:"dir,omitempty"`
	Notes string `json:"notes,omitempty"`
	// NotesPreview is the start of NOTES.md.
	NotesPreview string `json:"notes_preview,omitempty"`
	// Last is the last thing it said, at LastTime; Unread how many of its
	// replies the person has not seen.
	Last     string    `json:"last,omitempty"`
	LastTime time.Time `json:"last_time,omitzero"`
	Unread   int       `json:"unread,omitempty"`
	// Briefs is how many briefings it had this hour.
	Briefs    int               `json:"briefs,omitempty"`
	Actions   []SecretaryAction `json:"actions,omitempty"`
	Proposals []RuleProposal    `json:"proposals,omitempty"`
}

// SecretaryAction is a proposal for the person to carry out.
type SecretaryAction struct {
	ID          string    `json:"id"`
	Action      string    `json:"action"`
	ApprovalIDs []string  `json:"approval_ids,omitempty"`
	Decision    string    `json:"decision,omitempty"`
	Session     string    `json:"session,omitempty"`
	Target      string    `json:"target,omitempty"`
	Text        string    `json:"text,omitempty"`
	Reason      string    `json:"reason"`
	Created     time.Time `json:"created"`
	Outcome     string    `json:"outcome,omitempty"`
}

// SecretarySuggestion is the secretary's advice on an approval.
type SecretarySuggestion struct {
	Decision string    `json:"decision"` // allow | reject
	Reason   string    `json:"reason,omitempty"`
	Created  time.Time `json:"created"`
}

// RuleProposal is a standing rule the secretary proposes, for the person to
// confirm or dismiss.
type RuleProposal struct {
	ID       string    `json:"id"`
	Decision string    `json:"decision"`
	Tool     string    `json:"tool,omitempty"`
	Pattern  string    `json:"pattern,omitempty"`
	Project  string    `json:"project,omitempty"`
	Agent    string    `json:"agent,omitempty"`
	Reason   string    `json:"reason,omitempty"`
	Created  time.Time `json:"created"`
}

// Running says whether its conversation is up.
func (s *Secretary) Running() bool {
	if s == nil || s.Session == "" {
		return false
	}
	switch s.Status {
	case "stopped", "exited", "error", "":
		return false
	}
	return true
}

// SecretaryOps are what a source with a secretary does.
type SecretaryOps interface {
	// OpenSecretary makes sure its conversation runs (created the first
	// time, resumed when stopped); it fails while the secretary is off.
	OpenSecretary(ctx context.Context) (*Secretary, error)
	// ResetSecretary starts a fresh conversation; its notes stay.
	ResetSecretary(ctx context.Context) (*Secretary, error)
	// SaveSecretary saves the settings: on starts it, off stops it.
	SaveSecretary(ctx context.Context, s SecretarySettings) (*Secretary, error)
	// SecretarySeen marks what it said as read.
	SecretarySeen(ctx context.Context) error
	// DecideProposal confirms a proposed rule (it becomes a rule) or
	// dismisses it.
	DecideProposal(ctx context.Context, id string, accept bool) error
}

// ---- Live ----

// secretaryWire is GET /v1/secretary.
type secretaryWire struct {
	Secretary
	Suggestions []struct {
		Approval string    `json:"approval"`
		Decision string    `json:"decision"`
		Reason   string    `json:"reason"`
		Created  time.Time `json:"created"`
	} `json:"suggestions"`
}

func (s *secretaryWire) suggestions() map[string]*SecretarySuggestion {
	out := map[string]*SecretarySuggestion{}
	for _, x := range s.Suggestions {
		out[x.Approval] = &SecretarySuggestion{Decision: x.Decision, Reason: x.Reason, Created: x.Created}
	}
	return out
}

func (a *Agentd) secretary(ctx context.Context) (*secretaryWire, error) {
	var out secretaryWire
	if err := a.do(ctx, "GET", "/v1/secretary", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// applySecretary puts the Hub's secretary in w and its suggestions on the
// approvals.
func applySecretary(w *Workspace, sw *secretaryWire) {
	if sw == nil {
		return
	}
	s := sw.Secretary
	w.Secretary = &s
	sugg := sw.suggestions()
	for i := range w.Approvals {
		if x, ok := sugg[w.Approvals[i].ID]; ok {
			w.Approvals[i].Suggestion = x
		}
	}
}

func (l *Live) secretaryCall(ctx context.Context, method, path string, body any) (*Secretary, error) {
	var out secretaryWire
	if err := l.agentd.do(ctx, method, path, body, &out); err != nil {
		return nil, err
	}
	l.wake()
	s := out.Secretary
	return &s, nil
}

func (l *Live) OpenSecretary(ctx context.Context) (*Secretary, error) {
	return l.secretaryCall(ctx, "POST", "/v1/secretary/open", nil)
}

func (l *Live) ResetSecretary(ctx context.Context) (*Secretary, error) {
	return l.secretaryCall(ctx, "POST", "/v1/secretary/reset", nil)
}

func (l *Live) SaveSecretary(ctx context.Context, s SecretarySettings) (*Secretary, error) {
	return l.secretaryCall(ctx, "PUT", "/v1/secretary/settings", s)
}

func (l *Live) SecretarySeen(ctx context.Context) error {
	_, err := l.secretaryCall(ctx, "POST", "/v1/secretary/seen", nil)
	return err
}

func (l *Live) DecideProposal(ctx context.Context, id string, accept bool) error {
	_, err := l.secretaryCall(ctx, "POST", "/v1/secretary/proposals/"+id, map[string]bool{"accept": accept})
	return err
}

// secretaryAgent is the secretary's conversation as an Agent, for its page
// (it is in no list, so not among the workspace's agents).
func (l *Live) secretaryAgent(ctx context.Context, w *Workspace, id string) (Agent, bool) {
	if w.Secretary == nil || w.Secretary.Session != id {
		return Agent{}, false
	}
	s, err := l.agentd.Session(ctx, id)
	if err != nil {
		return Agent{}, false
	}
	name := s.AgentName
	icon := s.Icon
	for _, p := range w.Programs {
		if p.ID == s.Agent {
			name, icon = nonEmpty(name, p.Name), nonEmpty(icon, p.Icon)
		}
	}
	st := mapStatus(s.Status)
	return Agent{ID: s.ID, TaskID: s.ID, Name: zh("Secretary Bot"), NameSource: "system", Role: RoleSecretary, Program: s.Agent,
		ProgramName: nonEmpty(name, s.Agent), Icon: icon, Model: s.Model, ModelIcon: IconFor(s.Model), Device: l.machine(),
		Effort: s.Effort, Driver: s.Driver, Direct: !s.Gateway, Only: s.Only, Mode: s.PermissionMode, Status: st, Dir: s.Dir,
		Turns: s.Turns, Started: s.Created, Updated: s.Updated, AutoCompact: s.AutoCompact}, true
}

// SecretaryActionRecorder saves a completed suggestion for all of the person's devices.
type SecretaryActionRecorder interface {
	CompleteSecretaryAction(ctx context.Context, id, outcome string) error
}

func (l *Live) CompleteSecretaryAction(ctx context.Context, id, outcome string) error {
	return l.agentd.do(ctx, "POST", "/v1/secretary/actions/"+id+"/complete", map[string]string{"outcome": outcome}, nil)
}
