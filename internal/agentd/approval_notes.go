package agentd

import (
	"fmt"
	"strings"
)

// addNote keeps text for the agent's next turn; an idle session gets it
// right away as a prompt of its own.
func (s *Session) addNote(text string) {
	s.mu.Lock()
	s.notes = append(s.notes, text)
	idle := s.meta.Status == StatusIdle && s.ready && !s.stopped
	s.mu.Unlock()
	if idle {
		s.flushNotes()
	}
}

func (s *Session) takeNotes() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := strings.Join(s.notes, "\n\n")
	s.notes = nil
	return t
}

// flushNotes sends pending notes as a prompt of their own when nothing
// else is queued (a queued prompt carries them anyway).
func (s *Session) flushNotes() {
	s.mu.Lock()
	if len(s.notes) == 0 || len(s.queue) > 0 || s.stopped {
		s.mu.Unlock()
		return
	}
	t := strings.Join(s.notes, "\n\n")
	s.notes = nil
	s.queue = append(s.queue, PromptRecord{Text: t, Origin: "approval"})
	s.mu.Unlock()
	s.poke()
}

func answerNote(a *Approval, by string, denied bool, reason string) string {
	what := a.Command
	if what == "" {
		what = a.ToolCall.Title
	}
	if what == "" {
		what = a.Tool
	}
	if what == "" {
		what = "a tool call"
	}
	if len(what) > 300 {
		what = what[:300] + "…"
	}
	who := "The person"
	switch g := GrantsFor(by); {
	case by == "delegator":
		who = "Your delegator"
	case g.Who != "":
		who = g.Who // a Bot that answers (grants.go)
	}
	if !denied {
		return fmt.Sprintf("[Paddock brief] %s allowed your request (%s). Their note: %s", who, what, reason)
	}
	return fmt.Sprintf("[Paddock brief] %s denied your request (%s). Their reason: %s\nDo not retry it as it was; take a different approach that respects this.", who, what, reason)
}
