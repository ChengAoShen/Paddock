package agentd

import (
	"fmt"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
)

// AutoCompact is Paddock's own auto-compaction of a session: for a
// program with no threshold of its own (agentcfg.NativeCompact), agentd
// watches the session's context use and, when a turn ends at or above
// the threshold, runs the agent's compact command before the next prompt.
type AutoCompact struct {
	// At is the share of the window (0.8 is 80%) and Tokens a token count;
	// either reached triggers it.
	At     float64 `json:"at,omitempty"`
	Tokens int64   `json:"tokens,omitempty"`
	// Command is what is sent as a "/command" prompt.
	Command string `json:"command"`
}

// over reports whether used of a window of size is at the threshold.
func (a AutoCompact) over(used, size int64) bool {
	if used <= 0 {
		return false
	}
	if a.Tokens > 0 && used >= a.Tokens {
		return true
	}
	return a.At > 0 && size > 0 && float64(used) >= a.At*float64(size)
}

// autoCompactLocked is the session's Paddock-side auto-compaction, nil
// where there is none: the settings ask for no threshold or turn it off,
// the program has a threshold of its own, or the agent lists no compact
// command. The caller holds s.mu.
func (s *Session) autoCompactLocked() *AutoCompact {
	st := s.meta.Settings
	if st == nil || st.Compact == nil {
		return nil
	}
	c := st.Compact
	if (c.Auto != nil && !*c.Auto) || (c.At <= 0 && c.Tokens <= 0) {
		return nil
	}
	if agentcfg.NativeCompact(s.meta.Agent) || s.compactCmd == "" {
		return nil
	}
	return &AutoCompact{At: c.At, Tokens: c.Tokens, Command: s.compactCmd}
}

// noteCommands keeps the compact command among the agent's listed ones,
// and for the defaults editor in reported.json.
func (s *Session) noteCommands(cmds []acp.AvailableCommand) {
	names := make([]string, len(cmds))
	for i, c := range cmds {
		names[i] = c.Name
	}
	name := agentcfg.CompactCommand(names)
	s.mu.Lock()
	s.compactCmd = name
	meta := s.meta
	s.mu.Unlock()
	if name != "" {
		go s.m.noteCompact(meta, name) // the read loop must not wait for a file
	}
}

// compactDueLocked says whether the turn that just ended asks for a
// compaction, and at what share of the window the context is. It also
// keeps the rule against a loop: after a compaction that freed nothing, it
// waits until the use has changed materially. The caller holds s.mu.
func (s *Session) compactDueLocked() (ac *AutoCompact, pct int, ok bool) {
	ac = s.autoCompactLocked()
	if ac == nil || !ac.over(s.ctxUsed, s.ctxSize) {
		s.compactStuck = 0
		return nil, 0, false
	}
	if s.compactStuck > 0 {
		d := s.ctxUsed - s.compactStuck
		if d < 0 {
			d = -d
		}
		if d <= max(s.ctxSize/20, 1) {
			return nil, 0, false
		}
		s.compactStuck = 0
	}
	return ac, usePercent(s.ctxUsed, s.ctxSize), true
}

func usePercent(used, size int64) int {
	if size <= 0 {
		return 0
	}
	return int(float64(used)*100/float64(size) + .5)
}

// autoCompact runs the agent's compact command as a turn of Paddock's own
// when the last turn ended at or above the threshold. It runs between
// turns, so never in the middle of one, before the next queued prompt, and
// not while a permission request or question waits (it runs once that is
// answered).
func (s *Session) autoCompact() {
	s.mu.Lock()
	if !s.compactCheck || s.stopped || !s.ready {
		s.mu.Unlock()
		return
	}
	if s.pending > 0 {
		s.mu.Unlock()
		return // the answer pokes the loop
	}
	s.compactCheck = false
	ac, pct, ok := s.compactDueLocked()
	if !ok {
		s.mu.Unlock()
		return
	}
	s.beginTurnLocked()
	s.compacting = true // what is sent meanwhile queues
	if len(s.queue) > 0 {
		s.publishQueueLocked() // a prompt taken straight (enqueue) was not told
	}
	c, sid, ctx := s.client, s.meta.ACPSession, s.promptCtxLocked()
	s.mu.Unlock()

	msg := fmt.Sprintf("Compacting at %d%% of the context", pct)
	if pct == 0 {
		msg = fmt.Sprintf("Compacting at %d tokens of context", ac.Tokens)
	}
	s.publish(EventNotice, map[string]any{"compact": "start", "percent": pct, "command": ac.Command, "message": msg})
	s.setStatus(StatusRunning, "")
	res, err := c.Prompt(ctx, sid, []acp.ContentBlock{acp.TextBlock("/" + ac.Command)})
	s.mu.Lock()
	s.endTurnLocked()
	s.compacting = false
	stopped := s.stopped
	s.mu.Unlock()
	if !stopped {
		s.setStatus(StatusIdle, "")
	}
	s.publish(EventNotice, map[string]any{"compact": "end", "message": "Context compacted"})
	if err != nil || res.StopReason != acp.StopEndTurn {
		return
	}
	s.mu.Lock()
	still := ac.over(s.ctxUsed, s.ctxSize)
	if still {
		s.compactStuck = s.ctxUsed
	} else {
		s.compactStuck = 0
	}
	s.mu.Unlock()
	if still {
		s.publish(EventNotice, map[string]any{"compact": "failed", "message": "Could not free context"})
	}
	s.save()
}
