package agentd

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"paddock/internal/acp"
)

// enqueue adds a prompt; it runs once the agent is ready and earlier
// prompts are done. first puts it before those; a paused queue takes the
// person's prompt first too and goes on (a message sent after a Stop is
// what the user wants now, and the prompts held back follow it). A note
// of Paddock's own ("[Paddock review] …") neither jumps ahead of the
// person's held messages nor lets them go: it waits behind them.
func (s *Session) enqueue(p PromptRecord, first bool) error {
	if p.Origin != OriginAllowance {
		s.endAllowanceWait("cleared") // what is sent now is tried now
	}
	s.mu.Lock()
	if s.stopped || s.memberStop != nil {
		s.mu.Unlock()
		return errors.New("session is not running; resume it first")
	}
	if p.ID == "" {
		p.ID, p.Queued = newID(), time.Now().UTC()
	}
	note := !first && paddockNote(p)
	// An idle agent takes it for its turn at once (poke below): the tray
	// is not told of a one-prompt queue that is gone a moment later.
	direct := len(s.queue) == 0 && s.idleLocked()
	if first || s.paused && !s.signInHold && !note { // held for the sign-in, the refused prompt stays first
		s.queue = append([]PromptRecord{p}, s.queue...)
	} else {
		s.queue = append(s.queue, p)
	}
	if !note {
		s.paused = false
	}
	if !direct {
		s.publishQueueLocked()
	}
	s.mu.Unlock()
	s.poke()
	return nil
}

// idleLocked: next() would take a prompt now: the agent is up and has no
// turn, hold, pause, allowance wait or compaction. The caller holds s.mu.
func (s *Session) idleLocked() bool {
	return s.ready && !s.running && !s.stopped && s.memberStop == nil && !s.paused && !s.signInHold && s.allow == nil && !s.compacting && !s.moving
}

// paddockNote: p is a note Paddock sent by itself (its text starts with
// Paddock's mark and no Origin says the person's action set it off, as
// the goal's rounds are).
func paddockNote(p PromptRecord) bool {
	switch p.Origin {
	case OriginAdvisor, OriginReview, OriginTeam, OriginSecretary, OriginTask:
		return true
	case "":
		return strings.HasPrefix(p.Text, "[Paddock ")
	default:
		return false
	}
}

// ErrNotIdle refuses a PromptRequest.IfIdle note: the agent has a turn,
// waiting prompts or a hold. Nothing was taken.
var ErrNotIdle = errors.New("the agent is not idle; the note waits for its next prompt")

// OriginTeam marks a note of Paddock's sent to an idle agent
// (PromptRequest.IfIdle): the team's messages.
const (
	OriginTeam      = "team"
	OriginAdvisor   = "advisor"
	OriginReview    = "review"
	OriginSecretary = "secretary"
	OriginTask      = "task"
)

// enqueueIfIdle takes a note of Paddock's only when the agent has nothing
// to do: no turn, nothing waiting (the person's messages above all), no
// pause, sign-in hold, allowance wait or compaction. Checked under the
// same lock that takes it, so a person's message popped for its turn a
// moment ago is never followed in the tray by the note.
func (s *Session) enqueueIfIdle(p PromptRecord) error {
	s.mu.Lock()
	if s.stopped || s.memberStop != nil {
		s.mu.Unlock()
		return errors.New("session is not running; resume it first")
	}
	// A pause holds back the person's messages; with none left there is
	// nothing to hold, and the note must not wait for them to type.
	if !s.ready || s.running || len(s.queue) > 0 || s.signInHold || s.allow != nil || s.compacting || s.moving {
		s.mu.Unlock()
		return ErrNotIdle
	}
	s.paused = false
	if p.ID == "" {
		p.ID, p.Queued = newID(), time.Now().UTC()
	}
	if p.Origin == "" {
		p.Origin = OriginTeam
	}
	s.queue = append(s.queue, p)
	s.publishQueueLocked()
	s.mu.Unlock()
	s.poke()
	return nil
}

// deliver takes a new prompt the way how says (a Deliver constant).
func (s *Session) deliver(p PromptRecord, how string) error {
	switch how {
	case "", DeliverQueue:
		return s.enqueue(p, false)
	case DeliverSteer:
		if ok, err := s.steerInto(p); ok || err != nil {
			return err
		}
		return s.enqueue(p, true)
	case DeliverInterrupt:
		s.mu.Lock()
		running := s.running
		s.mu.Unlock()
		if err := s.enqueue(p, true); err != nil {
			return err
		}
		if running {
			s.goalYields()
			return s.cancel(cancelKeep)
		}
		return nil
	}
	return fmt.Errorf("unknown delivery %q (queue, steer, interrupt)", how)
}

// steerInto hands p to the running turn, if there is one and the agent
// steers. The prompt then belongs to that turn: its event is marked
// steered and no turn starts for it. false: nothing was sent.
func (s *Session) steerInto(p PromptRecord) (bool, error) {
	s.mu.Lock()
	ok := s.steer && s.running && !s.compacting && !s.stopped
	c, sid := s.client, s.meta.ACPSession
	s.mu.Unlock()
	if !ok {
		return false, nil
	}
	blocks, err := s.blocks(p, c.Info())
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	outcome, err := c.Steer(ctx, sid, blocks)
	if err != nil {
		s.m.log.Warn("steer failed; the prompt runs next instead", "session", s.meta.ID, "err", err)
		return false, nil
	}
	if outcome != acp.SteerInjected && outcome != acp.SteerStartedNewTurn {
		return false, nil // the turn ended first
	}
	if p.ID == "" {
		p.ID, p.Queued = newID(), time.Now().UTC()
	}
	p.Steered = true
	s.publish(EventPrompt, p)
	return true, nil
}

// sendQueued sends a waiting prompt now: steered into the running turn,
// or (interrupt) next, stopping that turn. An empty how steers when the
// agent can and interrupts otherwise.
func (s *Session) sendQueued(qid, how string) error {
	s.mu.Lock()
	i := s.queuedIndexLocked(qid)
	if i < 0 {
		s.mu.Unlock()
		return fmt.Errorf("no queued prompt %s", qid)
	}
	if how == "" {
		how = DeliverInterrupt
		if s.steer && s.running {
			how = DeliverSteer
		}
	}
	if how != DeliverSteer && how != DeliverInterrupt {
		s.mu.Unlock()
		return fmt.Errorf("unknown delivery %q (steer, interrupt)", how)
	}
	p, running := s.queue[i], s.running
	s.queue = append(s.queue[:i:i], s.queue[i+1:]...)
	if how == DeliverInterrupt {
		s.queue = append([]PromptRecord{p}, s.queue...)
		s.paused = false
		s.publishQueueLocked()
		s.mu.Unlock()
		s.poke()
		if running {
			s.goalYields()
			return s.cancel(cancelKeep)
		}
		return nil
	}
	s.publishQueueLocked()
	s.mu.Unlock()
	ok, err := s.steerInto(p)
	if ok {
		return nil
	}
	// Not sent: it waits where a prompt sent now belongs, at the front.
	if e := s.enqueue(p, true); e != nil {
		return e
	}
	return err
}

// queuedIndexLocked is where the waiting prompt qid is, or -1.
func (s *Session) queuedIndexLocked(qid string) int {
	for i, p := range s.queue {
		if p.ID == qid {
			return i
		}
	}
	return -1
}

// moveQueued moves a waiting prompt to position to (0 runs next; past
// the end is the end).
func (s *Session) moveQueued(qid string, to int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.queuedIndexLocked(qid)
	if i < 0 {
		return fmt.Errorf("no queued prompt %s", qid)
	}
	// The tray gives positions among the person's prompts.
	if s.queue[i].Origin == "" && !strings.HasPrefix(s.queue[i].Text, "[Paddock review]") {
		person := 0
		last := i
		for j, p := range s.queue {
			if p.Origin != "" || strings.HasPrefix(p.Text, "[Paddock review]") {
				continue
			}
			last = j
			if person >= to {
				break
			}
			person++
		}
		to = last
	} else {
		to = max(0, min(to, len(s.queue)-1))
	}
	if to == i {
		return nil
	}
	p := s.queue[i]
	q := append(s.queue[:i:i], s.queue[i+1:]...)
	s.queue = append(q[:to:to], append([]PromptRecord{p}, q[to:]...)...)
	s.publishQueueLocked()
	return nil
}

// resumeQueue lets a paused queue go on.
func (s *Session) resumeQueue() {
	s.mu.Lock()
	if s.paused || s.signInHold {
		s.adopt = s.adopt || s.signInHold
		s.paused, s.signInHold = false, false
		s.publishQueueLocked()
	}
	s.mu.Unlock()
	s.poke()
}

// unqueue takes a waiting prompt back. A prompt whose turn has started is
// no longer in the queue and is left alone.
func (s *Session) unqueue(qid string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.queuedIndexLocked(qid); i >= 0 {
		s.queue = append(s.queue[:i:i], s.queue[i+1:]...)
		s.publishQueueLocked()
		return nil
	}
	return fmt.Errorf("no queued prompt %s", qid)
}

func (s *Session) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Session) next() (PromptRecord, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.ready || s.stopped || s.memberStop != nil || s.paused || s.signInHold || s.allow != nil || s.moving || len(s.queue) == 0 {
		return PromptRecord{}, false
	}
	p := s.queue[0]
	s.queue = s.queue[1:]
	s.beginTurnLocked() // from here, so that nothing sent meanwhile takes the turn for over
	s.publishQueueLocked()
	return p, true
}

// beginTurnLocked marks a turn running, with a context a stop ends.
func (s *Session) beginTurnLocked() {
	s.running = true
	s.turnCtx, s.turnStop = context.WithCancel(context.Background())
}

// endTurnLocked marks the turn ended.
func (s *Session) endTurnLocked() {
	s.running = false
	if s.turnStop != nil {
		s.turnStop()
	}
	s.turnCtx, s.turnStop = nil, nil
}

// promptCtxLocked is the context for the running turn's prompt.
func (s *Session) promptCtxLocked() context.Context {
	if s.turnCtx == nil {
		return context.Background()
	}
	return s.turnCtx
}
