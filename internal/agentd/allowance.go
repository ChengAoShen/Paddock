package agentd

// Waiting for allowance. When no account of the pool can serve a
// session's model until later, the gateway ends the agent's turn (it
// tells the agent in the words it stops on, not waits) and remembers the
// session waits (gateway allowance.go, GET /paddock/holds/{session}).
// When a turn ends, a session through the gateway asks it: held, the
// session waits idle, its queue holds, and at the time the allowance is
// back a short "continue" goes to the agent by itself. The previous turn
// is not sent again. A Stop (cancel) ends the wait; a message the user
// sends meanwhile is tried at once.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"
)

// EventAllowance is the session's wait for allowance: AllowanceEvent.
const EventAllowance = "allowance"

// AllowanceWait is a session waiting for allowance (Meta.Allowance).
type AllowanceWait struct {
	Model   string    `json:"model,omitempty"`
	Until   time.Time `json:"until"`
	Message string    `json:"message,omitempty"`
	// Resting is who cannot serve the model, why and until when (the
	// gateway's Resting).
	Resting []AllowanceRest `json:"resting,omitempty"`
}

// AllowanceRest is one account that cannot serve the model now.
type AllowanceRest struct {
	Provider string    `json:"provider"`
	Account  string    `json:"account"`
	Why      string    `json:"why"`
	Until    time.Time `json:"until,omitzero"`
}

// AllowanceEvent is EventAllowance's data. State is waiting (the turn
// ended for want of allowance; it goes on at Until), resumed (Until came:
// Paddock told the agent to go on), cancelled (the user stopped the wait)
// or cleared (the user sent a message, tried at once).
type AllowanceEvent struct {
	State string `json:"state"`
	AllowanceWait
}

// AllowanceContinue is what Paddock sends the agent when the allowance is
// back: the conversation goes on where it stopped.
const AllowanceContinue = "The model's allowance is back. Continue where you left off."

// allowanceMargin is how long after the allowance is back the session
// goes on: the vendor's clock and ours may differ by a little.
var allowanceMargin = 5 * time.Second

// allowanceFallback is how long a session waits when the gateway names
// no time.
const allowanceFallback = 15 * time.Minute

// gatewayHold asks the gateway whether session waits for allowance.
func gatewayHold(ctx context.Context, base, session string) (*gatewayHoldReply, bool) {
	if base == "" || session == "" {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/paddock/holds/"+url.PathEscape(session), nil)
	if err != nil {
		return nil, false
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, false
	}
	var h gatewayHoldReply
	if json.NewDecoder(resp.Body).Decode(&h) != nil {
		return nil, false
	}
	return &h, true
}

// gatewayHoldReply is the gateway's Hold, as read here.
type gatewayHoldReply struct {
	Model   string    `json:"model"`
	At      time.Time `json:"at"`
	Until   time.Time `json:"until"`
	Message string    `json:"message"`
	Resting []struct {
		Provider string    `json:"provider"`
		Account  string    `json:"account"`
		Why      string    `json:"why"`
		Until    time.Time `json:"until"`
	} `json:"resting"`
}

// allowanceAfter reports whether the turn that started at start ended
// for want of allowance, and the wait if so. Only a session through the
// gateway can be held; the gateway must have held it during the turn.
func (s *Session) allowanceAfter(start time.Time) *AllowanceWait {
	meta := s.Meta()
	if !meta.Gateway {
		return nil
	}
	h, ok := gatewayHold(context.Background(), s.m.opts.Gateway, meta.ID)
	if !ok || h.At.Before(start.Add(-time.Second)) {
		return nil
	}
	w := &AllowanceWait{Model: h.Model, Until: h.Until, Message: h.Message}
	if w.Until.IsZero() || w.Until.Before(time.Now()) {
		w.Until = time.Now().Add(allowanceFallback)
	}
	for _, r := range h.Resting {
		w.Resting = append(w.Resting, AllowanceRest{Provider: r.Provider, Account: r.Account, Why: r.Why, Until: r.Until})
	}
	return w
}

// waitForAllowance holds the session until w.Until, then goes on.
func (s *Session) waitForAllowance(w *AllowanceWait) {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	if s.allowTimer != nil {
		s.allowTimer.Stop()
	}
	s.allow = w
	d := time.Until(w.Until) + allowanceMargin
	var timer *time.Timer
	timer = time.AfterFunc(d, func() { s.allowanceBack(timer) })
	s.allowTimer = timer
	s.mu.Unlock()
	s.publish(EventAllowance, AllowanceEvent{State: "waiting", AllowanceWait: *w})
}

// allowanceBack ends the wait timer t started: the agent is told to go on.
func (s *Session) allowanceBack(t *time.Timer) {
	s.mu.Lock()
	if s.allowTimer != t || s.allow == nil || s.stopped {
		s.mu.Unlock()
		return
	}
	w := *s.allow
	s.allow, s.allowTimer = nil, nil
	s.mu.Unlock()
	s.publish(EventAllowance, AllowanceEvent{State: "resumed", AllowanceWait: w})
	_ = s.enqueue(PromptRecord{Text: AllowanceContinue, Origin: OriginAllowance}, true)
}

// OriginAllowance marks the prompt Paddock sent when the allowance came
// back (PromptRecord.Origin).
const OriginAllowance = "allowance"

// endAllowanceWait ends a wait without going on: state is cancelled (a
// Stop) or cleared (a message sent meanwhile). It reports whether the
// session was waiting.
func (s *Session) endAllowanceWait(state string) bool {
	s.mu.Lock()
	w := s.allow
	if w == nil {
		s.mu.Unlock()
		return false
	}
	if s.allowTimer != nil {
		s.allowTimer.Stop()
	}
	s.allow, s.allowTimer = nil, nil
	s.mu.Unlock()
	s.publish(EventAllowance, AllowanceEvent{State: state, AllowanceWait: *w})
	return true
}

// ErrorKindAllowance is a turn_end's error_kind when the turn ended for
// want of allowance; its "allowance" says until when.
const ErrorKindAllowance = "allowance"
