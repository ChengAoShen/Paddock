package client

import (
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
