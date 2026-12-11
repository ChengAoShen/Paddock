package client

import (
	"encoding/json"
	"time"
)

// Outage kinds (agentd's Meta.Outage).
const (
	OutageDisconnected = "disconnected" // its program ended by itself, or the Hub did under it
	OutageExhausted    = "exhausted"    // its model ran out of allowance
)

// Outage is why a session cannot go on by itself: it stays where it was,
// to be resumed or handed to another program or model.
type Outage struct {
	Kind   string    `json:"kind"`
	Reason string    `json:"reason,omitempty"`
	At     time.Time `json:"at"`
	From   string    `json:"from,omitempty"` // exit | turn | subagent | restart
	// Account, Provider and Model are whose allowance ran out, as far as
	// known; Until is when it is back (zero: not told).
	Account  string    `json:"account,omitempty"`
	Provider string    `json:"provider,omitempty"`
	Model    string    `json:"model,omitempty"`
	Until    time.Time `json:"until,omitzero"`
	// Resume is the program's own session a resume loads.
	Resume string `json:"resume,omitempty"`
	// Running: its program still runs (the session takes a message).
	Running bool `json:"running,omitempty"`
}

// Text says the outage in a line, in the pages' language: what a list or
// a node shows of the session.
func (o *Outage) Text() string {
	if o == nil {
		return ""
	}
	zh := Lang() == "zh"
	if o.Kind == OutageExhausted {
		who := nonEmpty(o.Account, o.Provider)
		s := "Out of allowance"
		if zh {
			s = "额度已用完"
		}
		if who != "" {
			if zh {
				s += "（" + who + "）"
			} else {
				s += " (" + who + ")"
			}
		}
		if !o.Until.IsZero() {
			at := o.Until.Local().Format("15:04")
			if now := time.Now(); o.Until.Local().YearDay() != now.YearDay() || o.Until.Local().Year() != now.Year() {
				at = o.Until.Local().Format("01-02 15:04")
			}
			if zh {
				s += "，" + at + " 恢复"
			} else {
				s += ", back at " + at
			}
		}
		return s
	}
	s := "Disconnected"
	if zh {
		s = "已断开"
	}
	if o.Reason != "" {
		if zh {
			return s + "：" + o.Reason
		}
		return s + ": " + o.Reason
	}
	return s
}

// outageStatus is the status a session shows with outage o: one whose
// program is gone reads as failed, not as put to sleep (a stopped session
// is one the person or the Hub stopped), so lists keep it in sight and
// offer Resume.
func outageStatus(st Status, o *Outage) Status {
	if o != nil && !o.Running && st == StatusStopped {
		return StatusError
	}
	return st
}

// outage folds an outage event: a line saying the session is
// disconnected or out of allowance (Note.Kind "outage": Title the kind,
// Agent whose allowance, Detail until when, RFC 3339, or of a
// disconnected one the reason; the item's text is the reason).
func (c *conversation) outage(at time.Time, data json.RawMessage) {
	var e struct {
		State string `json:"state"`
		Outage
	}
	_ = json.Unmarshal(data, &e)
	if e.State != "begun" {
		return
	}
	n := Note{Kind: "outage", Title: e.Kind, Severity: "error", Agent: nonEmpty(e.Account, e.Provider)}
	if e.Kind == OutageExhausted {
		n.Severity = "warning"
		if !e.Until.IsZero() {
			n.Detail = e.Until.Format(time.RFC3339)
		}
	} else {
		n.Detail = e.Reason
	}
	c.note(at, e.Reason, n)
}
