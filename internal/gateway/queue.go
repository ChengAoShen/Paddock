package gateway

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

// StatusCanceled is the status a request the agent itself gave up on is
// logged with (nginx's 499): not a failure, nobody's refusal.
const StatusCanceled = 499

// canceled is the attempt the agent went away from.
func canceled() *attemptErr {
	return &attemptErr{status: StatusCanceled, msg: "cancelled by the agent", canceled: true}
}

// Queued is a request waiting for a Claude Code process: the machine runs
// as many as may run at once (GET /paddock/status "queued").
type Queued struct {
	Session  string    `json:"session,omitempty"`
	Provider string    `json:"provider"`
	Model    string    `json:"model"`
	Since    time.Time `json:"since"`
}

type queuedLog struct {
	mu sync.Mutex
	n  atomic.Int64
	m  map[string]Queued
}

func (q *queuedLog) add(session, provider, model string, since time.Time) string {
	key := fmt.Sprint(q.n.Add(1))
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.m == nil {
		q.m = map[string]Queued{}
	}
	q.m[key] = Queued{Session: session, Provider: provider, Model: model, Since: since}
	return key
}

func (q *queuedLog) remove(key string) {
	q.mu.Lock()
	delete(q.m, key)
	q.mu.Unlock()
}

// list is the waiting requests, longest waiting first.
func (q *queuedLog) list() []Queued {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]Queued, 0, len(q.m))
	for _, x := range q.m {
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b Queued) int { return a.Since.Compare(b.Since) })
	return out
}
