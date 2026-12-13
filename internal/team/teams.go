package team

import (
	"encoding/json"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// Team templates.
const (
	TemplateSingle   = "single"       // one agent
	TemplateLead     = "lead_workers" // a lead that delegates to workers
	TemplateVersions = "versions"     // N agents each do a version, the lead picks
	// TemplateAdvised is one fast executor with an advisor (advisor.go): a
	// strong model that reads and advises, never changes anything.
	TemplateAdvised = "executor_advisor"
)

// MemberSpec picks an agent program and model for a team member.
type MemberSpec struct {
	Agent string `json:"agent"`
	Model string `json:"model,omitempty"`
	Mode  string `json:"mode,omitempty"`
	// Effort is the reasoning effort, where the program offers it.
	Effort string `json:"effort,omitempty"`
	Name   string `json:"name,omitempty"`
	Role   string `json:"role,omitempty"`
	// Device is the machine to run on: a node's name, "auto" (by load) or
	// empty for this one; Dir is the project's checkout there (default the
	// same path as here).
	Device string `json:"device,omitempty"`
	Dir    string `json:"dir,omitempty"`
	// Brief is told to it before its first prompt (a draft's duty and
	// what it may do: drafts.go); never kept in a team's settings.
	Brief string `json:"-"`
}

// Settings are a team's defaults, kept with the team.
type Settings struct {
	DelegatedApprovalTimeoutSeconds int          `json:"delegated_approval_timeout_seconds,omitempty"`
	Gateway                         bool         `json:"gateway,omitempty"` // older teams; the gateway is the default
	Direct                          bool         `json:"direct,omitempty"`  // agents bypass Paddock's gateway
	AutoApprove                     bool         `json:"auto_approve,omitempty"`
	Mode                            string       `json:"mode,omitempty"`
	Roster                          []MemberSpec `json:"roster,omitempty"` // suggested workers for delegate
	// Pool and Only are the way the team's first session reached its
	// models when the team was made around it (the quota pool, or its
	// vendor's own accounts): its teammates reach theirs the same way.
	// With none of Direct, Pool and Only, each agent's default decides.
	Pool bool   `json:"pool,omitempty"`
	Only string `json:"only,omitempty"`
	// Advisor is the team's advisor, when it has one (advisor.go).
	Advisor *AdvisorConfig `json:"advisor,omitempty"`
	// Reviews are the rules "when it reports done, X reviews" (review.go).
	Reviews []ReviewRule `json:"reviews,omitempty"`
	// AutoMerge: merge a member's branch into its lead's when it reports
	// done (automerge.go); nil follows the Hub's setting.
	AutoMerge *bool `json:"auto_merge,omitempty"`
}

// route makes req reach its models the way the team's settings say.
func (s Settings) route(req *agentd.CreateRequest) {
	switch {
	case s.Only != "":
		req.Follow(true, s.Only)
	case s.Direct:
		req.Follow(false, "")
	case s.Pool:
		req.Follow(true, "")
	}
}

func (h *Hub) settings(team string) Settings {
	var s Settings
	if t, err := h.db.Team(team); err == nil {
		_ = json.Unmarshal(t.Settings, &s)
	}
	return s
}

// updateSettings changes one key of a team's settings, keeping the others.
func (h *Hub) updateSettings(team string, fn func(m map[string]json.RawMessage)) error {
	_, err := h.db.UpdateTeam(team, func(t *store.Team) {
		var m map[string]json.RawMessage
		if json.Unmarshal(t.Settings, &m) != nil || m == nil {
			m = map[string]json.RawMessage{}
		}
		fn(m)
		t.Settings, _ = json.Marshal(m)
	})
	return err
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}
