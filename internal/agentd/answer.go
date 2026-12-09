package agentd

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"paddock/internal/acp"
)

// acceptWait is how long a request that may start a turn of the agent's
// own is waited for before it is answered as taken: long enough for an
// agent's refusal, short of the turn.
var acceptWait = 3 * time.Second

// callAccepted sends one of Paddock's requests to the agent that the agent
// may answer only when the turn it starts ends (the Claude adapter answers
// _session/goal "set" when the goal's turn is over, minutes later): it
// waits acceptWait for an answer and, with none by then, says the agent
// took it; the call goes on without the HTTP request, and what it does
// comes as the session's events. An agent without the request answers at
// once that it does not support it (unsupported).
func (s *Session) callAccepted(what string, call func(ctx context.Context) error) error {
	done := make(chan error, 1)
	go func() { done <- call(context.WithoutCancel(context.Background())) }()
	select {
	case err := <-done:
		return s.unsupported(err, what)
	case <-time.After(acceptWait):
		go func() {
			if err := <-done; err != nil {
				s.m.log.Info("agent request ended", "session", s.Meta().ID, "what", what, "err", err)
			}
		}()
		return nil
	}
}

// unsupported is err, or for an agent that has no such request (method not
// found) a clear 501: "<agent> does not support <what>".
func (s *Session) unsupported(err error, what string) error {
	if acp.IsCode(err, acp.CodeMethodNotFound) {
		return &httpError{http.StatusNotImplemented, fmt.Errorf("%s does not support %s", s.agent.Name, what)}
	}
	return err
}
