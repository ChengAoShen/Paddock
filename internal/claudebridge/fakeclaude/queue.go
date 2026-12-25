package fakeclaude

import (
	"os"
	"strings"
	"sync"
)

// A message sent while the fake calls a tool is held, as Claude Code holds
// one: a queue-operation row says so, and the reply after the tool's
// result tells it apart from the result ("the user said: …").
// FAKE_NO_QUEUE=1 holds none.
type queue struct {
	mu   sync.Mutex
	busy bool
	held []string
	row  func(any)
}

// hold takes t when a turn is running; false when none is.
func (q *queue) hold(t string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.busy {
		return false
	}
	if os.Getenv("FAKE_NO_QUEUE") != "1" {
		q.held = append(q.held, t)
		q.row(map[string]any{"type": "queue-operation", "operation": "enqueue", "content": t})
	}
	return true
}

func (q *queue) turn(busy bool) {
	q.mu.Lock()
	q.busy = busy
	q.mu.Unlock()
}

// said is what was held, for the reply.
func (q *queue) said() string {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.held) == 0 {
		return ""
	}
	s := " the user said: " + strings.Join(q.held, " / ")
	q.held = nil
	return s
}
