package agentd

// Waiting for allowance. When no account of the pool can serve a
// session's model until later, the gateway ends the agent's turn (it
// tells the agent in the words it stops on, not waits) and remembers the
// session waits (gateway allowance.go, GET /paddock/holds/{session}).
// When a turn ends, a session through the gateway asks it: held, the
// session waits idle, its queue holds, and at the time the allowance is
// back a short "continue" goes to the agent by itself. The previous turn
// is not sent again. A Stop (cancel) ends the wait; a message the user
// sends meanwhile is tried at once. The wait is saved with the session
// (Meta.Allowance): after a restart of agentd it shows as waiting, and at
// its time the session is resumed and goes on (keepWaits).

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"paddock/internal/netproxy"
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
	resp, err := netproxy.Local.Do(req) // the gateway: never through a proxy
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
	kept := *w
	s.meta.Allowance = &kept // saved: the wait outlives a restart (keepWaits)
	d := time.Until(w.Until) + allowanceMargin
	var timer *time.Timer
	timer = time.AfterFunc(d, func() { s.allowanceBack(timer) })
	s.allowTimer = timer
	s.mu.Unlock()
	s.save()
	s.publish(EventAllowance, AllowanceEvent{State: "waiting", AllowanceWait: *w})
}

// keepWaitGrace is how soon after agentd starts a kept wait whose time
// has passed goes on: the rest of the Hub (its gateway) starts first.
var keepWaitGrace = 10 * time.Second

// keepWaits takes up the waits for allowance saved before agentd last
// stopped (a Hub restart): at each one's time its session is resumed and
// told to go on, as it would have been. Until then it shows as waiting.
func (m *Manager) keepWaits() {
	all, err := m.store.Index()
	if err != nil {
		return
	}
	for _, meta := range all {
		if meta.Allowance == nil || !IsLocalNode(meta.Node) {
			continue
		}
		id := meta.ID
		d := max(time.Until(meta.Allowance.Until)+allowanceMargin, keepWaitGrace)
		t := time.AfterFunc(d, func() { m.wakeKeptWait(id) })
		m.mu.Lock()
		m.waitTimers = append(m.waitTimers, t)
		m.mu.Unlock()
	}
}

// wakeKeptWait resumes a session whose kept wait's time has come (Resume
// takes the wait up and, its time being past, sends the go-on).
func (m *Manager) wakeKeptWait(id string) {
	m.saveMu.RLock()
	closed := m.closed
	m.saveMu.RUnlock()
	if closed || m.get(id) != nil {
		return // stopped, or resumed meanwhile: the live session has the wait
	}
	meta, err := m.store.Load(id)
	if err != nil || meta.Allowance == nil {
		return // the wait was ended meanwhile
	}
	if _, err := m.Resume(context.Background(), id); err != nil {
		m.log.Warn("resuming after allowance failed", "session", id, "err", err)
	}
}

// dropKeptWait ends the kept wait of a session that is not running (the
// person stopped it after a restart). It reports whether there was one.
func (m *Manager) dropKeptWait(id string) bool {
	if m.get(id) != nil {
		return false
	}
	meta, err := m.store.Load(id)
	if err != nil || meta.Allowance == nil {
		return false
	}
	w := *meta.Allowance
	meta.Allowance = nil
	if err := m.store.Save(meta); err != nil {
		return false
	}
	m.publishStored(id, EventAllowance, AllowanceEvent{State: "cancelled", AllowanceWait: w})
	return true
}

// publishStored adds an event to the log of a session that is not
// running, after its last one, and to the feed.
func (m *Manager) publishStored(id, kind string, data any) {
	raw, _ := json.Marshal(data)
	f, last, err := m.store.openLog(id)
	if err != nil {
		return
	}
	f.Close()
	e := Event{Seq: last + 1, Time: time.Now().UTC(), Session: id, Kind: kind, Data: raw}
	if m.store.Append(id, e) != nil {
		return
	}
	if x := m.extension(); x != nil {
		x.Event(e)
	}
	m.feedEvent(e)
}

// allowanceBack ends the wait timer t started: the agent is told to go on.
func (s *Session) allowanceBack(t *time.Timer) {
	s.mu.Lock()
	if s.allowTimer != t || s.allow == nil || s.stopped {
		s.mu.Unlock()
		return
	}
	w := *s.allow
	s.allow, s.allowTimer, s.meta.Allowance = nil, nil, nil
	s.mu.Unlock()
	s.save()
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
	s.allow, s.allowTimer, s.meta.Allowance = nil, nil, nil
	s.mu.Unlock()
	s.save()
	s.publish(EventAllowance, AllowanceEvent{State: state, AllowanceWait: *w})
	return true
}

// ErrorKindAllowance is a turn_end's error_kind when the turn ended for
// want of allowance; its "allowance" says until when.
const ErrorKindAllowance = "allowance"
