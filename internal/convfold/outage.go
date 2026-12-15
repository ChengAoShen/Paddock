package convfold

import (
	"encoding/json"
	"time"
)

// outage folds an outage event: a line saying the session is
// disconnected or out of allowance (Note.Kind "outage": Title the kind,
// Agent whose allowance, Detail until when, RFC 3339, or of a
// disconnected one the reason; the item's text is the reason).
func (c *Conv) outage(at time.Time, data json.RawMessage) {
	var e struct {
		State    string    `json:"state"`
		Kind     string    `json:"kind"`
		Reason   string    `json:"reason"`
		Account  string    `json:"account"`
		Provider string    `json:"provider"`
		Until    time.Time `json:"until"`
	}
	_ = json.Unmarshal(data, &e)
	if e.State != "begun" {
		return
	}
	n := Note{Kind: "outage", Title: e.Kind, Severity: "error", Agent: nonEmpty(e.Account, e.Provider)}
	if e.Kind == "exhausted" {
		n.Severity = "warning"
		if !e.Until.IsZero() {
			n.Detail = e.Until.Format(time.RFC3339)
		}
	} else {
		n.Detail = e.Reason
	}
	c.note(at, e.Reason, n)
}
