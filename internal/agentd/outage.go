package agentd

// Outages. A session whose program ended by itself, or whose model ran
// out of allowance, stays where it is: its record says what happened
// (Meta.Outage), kept with the session so it is still said after agentd
// restarts, and the conversation can be resumed (Manager.Resume loads the
// program's own session, Outage.Resume) or handed to another program or
// model (the team's hand-off). Two kinds:
//
//   - disconnected: the program's process ended on its own, or agentd
//     itself stopped without stopping it (found live in the index with no
//     process: filled when the session is read).
//   - exhausted: the vendor refused for want of allowance (HTTP 429, a
//     quota or rate limit). It is seen where it shows: in what the
//     process said as it ended, in a turn's error, and in a failed tool
//     call of a subagent, whose refusal reaches the session that ran it.
//
// A session through the pool that the gateway holds waits and goes on by
// itself (allowance.go); an outage is what is left when nothing will go
// on without the person.

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"paddock/internal/acp"
)

// EventOutage is a session's outage: OutageEvent.
const EventOutage = "outage"

// Outage kinds.
const (
	OutageDisconnected = "disconnected"
	OutageExhausted    = "exhausted"
)

// ErrorKindQuota is a turn_end's error_kind when the turn failed for want
// of allowance and nothing holds the session until it is back.
const ErrorKindQuota = "quota"

// Outage is why a session cannot go on by itself (Meta.Outage).
type Outage struct {
	Kind string `json:"kind"`
	// Reason is the program's or the vendor's own words.
	Reason string    `json:"reason,omitempty"`
	At     time.Time `json:"at"`
	// From is where it was seen: exit (the process ended), turn (a
	// turn's error), subagent (a subagent's failed call) or restart
	// (agentd stopped without stopping the session).
	From string `json:"from,omitempty"`
	// Account, Provider and Model are whose allowance ran out, as far as
	// known, and Until when it is back (zero: not told).
	Account  string    `json:"account,omitempty"`
	Provider string    `json:"provider,omitempty"`
	Model    string    `json:"model,omitempty"`
	Until    time.Time `json:"until,omitzero"`
	// Resume is the program's own session a resume loads ("" when it
	// never had one: a resume then starts a new conversation).
	Resume string `json:"resume,omitempty"`
	// Running: the program still runs (a turn or a subagent was refused;
	// the session is idle and takes a message or another model).
	Running bool `json:"running,omitempty"`
}

// OutageEvent is EventOutage's data: State is "begun" with the outage, or
// "cleared" when the session went on.
type OutageEvent struct {
	State string `json:"state"`
	*Outage
}

var quotaWords = regexp.MustCompile(`(?i)\b429\b|rate[ _-]?limit|too many requests|quota|usage limit|out of allowance|resource[ _]exhausted|insufficient[ _]quota|credit balance|out of credits|limit reached|hit your limit`)

// quotaError reports whether text is a refusal for want of allowance.
func quotaError(text string) bool {
	return text != "" && quotaWords.MatchString(notAllowance.ReplaceAllString(text, ""))
}

// notAllowance are Paddock's own names with "quota" in them, in refusals
// for other reasons (no account has the model, a sign-in ended).
var notAllowance = regexp.MustCompile(`(?i)quotas page|quota pool`)

var (
	quotaIn    = regexp.MustCompile(`(?i)(?:retry|try again|resets?|available)(?: again)?[ -]*(?:after|in)[: ]+((?:\d+(?:\.\d+)?\s*(?:hours?|hrs?|h|minutes?|mins?|m|seconds?|secs?|s)\b[ ,]*)+)`)
	quotaPart  = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*(h|m|s)`)
	quotaStamp = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})`)
)

// quotaUntil is when a refusal says the allowance is back ("try again in
// 3h 12m", "retry after 30 seconds", a time stamp), zero when it does not.
func quotaUntil(text string, now time.Time) time.Time {
	if m := quotaIn.FindStringSubmatch(text); m != nil {
		var d time.Duration
		for _, p := range quotaPart.FindAllStringSubmatch(m[1], -1) {
			n, _ := strconv.ParseFloat(p[1], 64)
			unit := map[string]time.Duration{"h": time.Hour, "m": time.Minute, "s": time.Second}[strings.ToLower(p[2])]
			d += time.Duration(n * float64(unit))
		}
		if d > 0 {
			return now.Add(d)
		}
	}
	if m := quotaStamp.FindString(text); m != "" {
		if t, err := time.Parse(time.RFC3339, m); err == nil && t.After(now) {
			return t
		}
	}
	return time.Time{}
}

// exhausted makes the outage of a refusal for want of allowance in text,
// seen at from: whose it is and until when, from the gateway's hold when
// the session is the pool's, else from the session's own sign-in and the
// refusal's words.
func (s *Session) exhausted(text, from string) *Outage {
	meta := s.Meta()
	now := time.Now().UTC()
	o := &Outage{Kind: OutageExhausted, Reason: oneLineOf(text, 400), At: now, From: from, Model: meta.Model,
		Until: quotaUntil(text, now), Resume: meta.ACPSession}
	if meta.Gateway {
		if h, ok := gatewayHold(context.Background(), s.m.opts.Gateway, meta.ID); ok {
			if !h.Until.IsZero() && h.Until.After(now) {
				o.Until = h.Until
			}
			if h.Model != "" {
				o.Model = h.Model
			}
			if len(h.Resting) > 0 {
				o.Provider, o.Account = h.Resting[0].Provider, h.Resting[0].Account
			}
			if o.Reason == "" {
				o.Reason = h.Message
			}
		}
	}
	if o.Provider == "" {
		// Its own sign-in's (a direct session), or nothing the gateway
		// holds: the program's vendor refused.
		o.Provider = meta.Agent
		if meta.SignIn != nil {
			o.Account = meta.SignIn.Email
		}
	}
	return o
}

// exitOutage is the outage of a program that ended by itself saying msg:
// exhausted when it, or the last it printed, was a refusal for want of
// allowance, or the gateway holds the session; else disconnected.
func (s *Session) exitOutage(msg string) *Outage {
	meta := s.Meta()
	said := msg
	if b, err := os.ReadFile(filepath.Join(s.m.store.Dir(meta.ID), "agent.log")); err == nil {
		said += "\n" + lastLines(string(b), 8)
	}
	held := false
	if meta.Gateway {
		if h, ok := gatewayHold(context.Background(), s.m.opts.Gateway, meta.ID); ok && time.Since(h.At) < 2*time.Minute {
			held = true
		}
	}
	if held || quotaError(said) {
		reason := msg
		for _, l := range strings.Split(said, "\n") {
			if quotaError(l) {
				reason = l
			}
		}
		o := s.exhausted(reason, "exit")
		if o.Until.IsZero() {
			o.Until = quotaUntil(said, o.At)
		}
		return o
	}
	return &Outage{Kind: OutageDisconnected, Reason: oneLineOf(msg, 400), At: time.Now().UTC(), From: "exit", Resume: meta.ACPSession}
}

// setOutage records the session's outage and tells it.
func (s *Session) setOutage(o *Outage) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	kept := *o
	s.meta.Outage = &kept
	s.mu.Unlock()
	s.publish(EventOutage, OutageEvent{State: "begun", Outage: o})
}

// clearOutage: the session went on (the turn begun at start ended well).
// An outage seen during that turn stays: a subagent was refused, though
// the turn itself went on.
func (s *Session) clearOutage(start time.Time) {
	s.mu.Lock()
	had := s.meta.Outage != nil && s.meta.Outage.At.Before(start)
	if had {
		s.meta.Outage = nil
	}
	s.mu.Unlock()
	if had {
		s.publish(EventOutage, OutageEvent{State: "cleared"})
	}
}

// subagentRefused looks at a tool call's update: a subagent's call that
// failed for want of allowance is the session's outage too (the program
// goes on, on what its subagent could not do; the person is told whose
// allowance it was).
func (s *Session) subagentRefused(tc acp.ToolCall) {
	if tc.Status != "failed" {
		return
	}
	s.mu.Lock()
	known := s.calls[tc.ToolCallID]
	s.mu.Unlock()
	if !subagentCall(tc) && !subagentCall(known) {
		return
	}
	var text strings.Builder
	for _, c := range tc.Content {
		if c.Content != nil {
			text.WriteString(c.Content.Text + "\n")
		}
	}
	text.Write(tc.RawOutput)
	if !quotaError(text.String()) {
		return
	}
	line := text.String()
	for _, l := range strings.Split(line, "\n") {
		if quotaError(l) {
			line = l
			break
		}
	}
	o := s.exhausted(line, "subagent")
	o.Running = true
	s.setOutage(o)
	s.save()
}

// subagentCall: the tool call runs a subagent (Claude Code's Task or
// Agent, Codex's spawn_agent, any tool whose kind or name says so).
func subagentCall(tc acp.ToolCall) bool {
	name := strings.ToLower(metaToolName(tc.Meta))
	switch name {
	case "task", "agent", "spawn_agent", "subagent", "delegate":
		return true
	}
	t := strings.ToLower(tc.Title)
	return strings.Contains(name, "subagent") || strings.HasPrefix(t, "task:") || strings.Contains(t, "subagent")
}

// lostOutage is the outage of a session found live in the index with no
// process: agentd stopped without stopping it (it crashed, was killed, or
// the machine went down).
func lostOutage(meta Meta) *Outage {
	return &Outage{Kind: OutageDisconnected, Reason: "Paddock stopped while this agent ran", At: meta.Updated, From: "restart", Resume: meta.ACPSession}
}

func oneLineOf(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		s = string(r[:max]) + "…"
	}
	return s
}
