// Package approvalrule is the approval rule as data: agentd matches
// rules (agentd/rules.go), internal/store keeps them. It imports nothing
// of Paddock, so the store need not import agentd.
package approvalrule

import (
	"errors"
	"time"
)

// Rule is an approval rule: requests matching every field set are
// answered with Decision ("allow" or "reject") without asking. Scope
// fields (Agent, Project, Device, Session, Team, Task) say where it
// applies; match fields (Tool, Kind, Command, Dir, URL) what. Command is a
// glob over each simple command ("npm install *"), Dir a directory every
// path must be inside, URL a glob over URLs or a bare host. Empty fields
// match anything. agentd/rules.go has the matching; internal/store keeps
// them.
type Rule struct {
	ID       string    `json:"id"`
	Decision string    `json:"decision"`
	Agent    string    `json:"agent,omitempty"`
	Project  string    `json:"project,omitempty"`
	Device   string    `json:"device,omitempty"`
	Session  string    `json:"session,omitempty"`
	Team     string    `json:"team,omitempty"`
	Task     string    `json:"task,omitempty"`
	Tool     string    `json:"tool,omitempty"`
	Kind     string    `json:"kind,omitempty"`
	Command  string    `json:"command,omitempty"`
	Dir      string    `json:"dir,omitempty"`
	URL      string    `json:"url,omitempty"`
	Note     string    `json:"note,omitempty"`
	Source   string    `json:"source,omitempty"`   // always (an "always allow" answer), manual, api
	Approval string    `json:"approval,omitempty"` // the approval an "always" answer came from
	Hits     int       `json:"hits"`
	LastUsed time.Time `json:"last_used,omitempty"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
}

// ErrNotFound is the answer for a rule (or a row of internal/store) that
// is not there: agentd's and the store's ErrNotFound are this error.
var ErrNotFound = errors.New("not found")
