package agentd

import "slices"

// PromptAck is the answer to a prompt the Hub took (POST
// /v1/sessions/{id}/prompt): which prompt, and what became of it. A
// prompt refused gets an error answer instead (4xx/5xx with "error").
// From there the session's events say the rest: the queue event while
// it waits, the prompt event (with the same id) when the agent has it.
type PromptAck struct {
	OK bool `json:"ok"` // always true: older clients read only this
	// ID is the prompt's id as the client gave it ("" when it gave none).
	ID string `json:"id,omitempty"`
	// State is PromptSent, PromptQueued or PromptDuplicate; "" from a
	// node that does not say.
	State string `json:"state,omitempty"`
}

// PromptAck states.
const (
	// PromptSent: nothing was ahead of it; the agent has it or is about
	// to (steered into the running turn, or starting a turn).
	PromptSent = "sent"
	// PromptQueued: it waits for the running turn, the prompts before it,
	// or a hold (paused queue, a sign-in, allowance, the agent starting).
	PromptQueued = "queued"
	// PromptDuplicate: a prompt with this id was taken before; this one
	// was not taken again.
	PromptDuplicate = "duplicate"
)

// maxTook is how many of the clients' prompt ids a session remembers.
const maxTook = 128

// tookPrompt reports whether a prompt with the client's id was taken
// already, and remembers it as taken if not.
func (s *Session) tookPrompt(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.Contains(s.took, id) {
		return true
	}
	s.took = append(s.took, id)
	if len(s.took) > maxTook {
		s.took = s.took[len(s.took)-maxTook:]
	}
	return false
}

// forgetPrompt drops an id tookPrompt remembered (the prompt was refused:
// sending it again is a new try).
func (s *Session) forgetPrompt(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := slices.Index(s.took, id); i >= 0 {
		s.took = slices.Delete(s.took, i, i+1)
	}
}

// promptState is what became of a prompt just taken: queued while it is
// in the queue with something ahead of it or holding it, else sent.
func (s *Session) promptState(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.queue, func(p PromptRecord) bool { return p.ID == id })
	if i < 0 {
		return PromptSent
	}
	if i > 0 || s.running || !s.ready || s.paused || s.signInHold || s.allow != nil || s.compacting {
		return PromptQueued
	}
	return PromptSent
}
