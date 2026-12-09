package client

import (
	"encoding/json"
	"time"
)

// A session through the quota pool whose model no account can serve
// until later waits for allowance: its turn ended, its queue holds, and
// it goes on by itself at Until (agentd allowance.go). The conversation
// says so in one line, and the page shows the wait with a way to stop it.

// AllowanceWait is a session waiting for allowance.
type AllowanceWait struct {
	Model   string          `json:"model,omitempty"`
	Until   time.Time       `json:"until"`
	Message string          `json:"message,omitempty"`
	Resting []AllowanceRest `json:"resting,omitempty"`
}

// AllowanceRest is one pool account that cannot serve the model: Why is
// used_up, rate_limited, sign_in, error or busy.
type AllowanceRest struct {
	Provider string    `json:"provider"`
	Account  string    `json:"account"`
	Why      string    `json:"why"`
	Until    time.Time `json:"until,omitzero"`
}

// Allowance note titles (Note.Kind "allowance"; Detail is Until, RFC 3339).
const (
	AllowanceWaiting   = "waiting"   // the turn ended: out of allowance until Detail
	AllowanceResumed   = "resumed"   // the allowance is back: Paddock told the agent to go on
	AllowanceCancelled = "cancelled" // the user stopped waiting
)

// allowance folds an allowance event: the wait begins or ends, with a
// line for each but a message sent meanwhile (state cleared).
func (c *conversation) allowance(at time.Time, data json.RawMessage) {
	var a struct {
		State string `json:"state"`
		AllowanceWait
	}
	_ = json.Unmarshal(data, &a)
	if a.State == AllowanceWaiting {
		w := a.AllowanceWait
		c.allow = &w
	} else {
		c.allow = nil
	}
	if a.State == "cleared" || a.State == AllowanceResumed {
		// Resumed: the "continue" Paddock sends next says it, as the
		// first line of the work that goes on (Item.Resumed); a line here
		// would close the turn before at the end of the wait.
		return
	}
	n := Note{Kind: "allowance", Title: a.State, Severity: "info"}
	if !a.Until.IsZero() {
		n.Detail = a.Until.Format(time.RFC3339)
	}
	if a.State == AllowanceWaiting {
		n.Severity = "warning"
	}
	c.note(at, a.Message, n)
}
