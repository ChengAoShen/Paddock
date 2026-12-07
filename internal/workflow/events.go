package workflow

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// Event kinds of the workflow stream (GET /v1/workflows/events).
const (
	EvRun      = "run"      // a run started or changed (status, iteration, cost): Run
	EvStep     = "step"     // a step started or finished: {run, step: Step}
	EvApproval = "approval" // a limit was hit: Pending
	EvResolved = "resolved" // a pending item was answered: {id, run, decision}
	EvSchedule = "schedule" // a schedule changed (next run): Schedule
	EvTrigger  = "trigger"  // a trigger changed or fired: Trigger (+ fired)
	EvDeleted  = "deleted"  // {kind: workflow|schedule|trigger, id}
	EvWorkflow = "workflow" // a saved workflow changed: Definition
)

// Event is one event of the stream. Only the most recent ones are kept
// (in memory) for replay with since.
type Event struct {
	Seq  int64           `json:"seq"`
	Time time.Time       `json:"time"`
	Kind string          `json:"kind"`
	Data json.RawMessage `json:"data"`
}

const eventRing = 512

type hub struct {
	mu   sync.Mutex
	seq  int64
	ring []Event
	subs map[chan Event]struct{}
}

func (h *hub) publish(kind string, data any) {
	b, _ := json.Marshal(data)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seq++
	e := Event{Seq: h.seq, Time: time.Now().UTC(), Kind: kind, Data: b}
	h.ring = append(h.ring, e)
	if len(h.ring) > eventRing {
		h.ring = append(h.ring[:0:0], h.ring[len(h.ring)-eventRing:]...)
	}
	for ch := range h.subs {
		select {
		case ch <- e:
		default: // too slow: drop the subscriber (it reconnects with since)
			delete(h.subs, ch)
			close(ch)
		}
	}
}

// subscribe streams events after since until ctx ends.
func (h *hub) subscribe(ctx context.Context, since int64) <-chan Event {
	ch := make(chan Event, 64)
	h.mu.Lock()
	var past []Event
	for _, e := range h.ring {
		if e.Seq > since {
			past = append(past, e)
		}
	}
	if h.subs == nil {
		h.subs = map[chan Event]struct{}{}
	}
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	out := make(chan Event)
	go func() {
		defer close(out)
		defer func() {
			h.mu.Lock()
			if _, ok := h.subs[ch]; ok {
				delete(h.subs, ch)
				close(ch)
			}
			h.mu.Unlock()
		}()
		last := since
		for _, e := range past {
			select {
			case out <- e:
				last = e.Seq
			case <-ctx.Done():
				return
			}
		}
		for {
			select {
			case e, ok := <-ch:
				if !ok {
					return
				}
				if e.Seq <= last {
					continue
				}
				select {
				case out <- e:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// closeAll ends every subscription.
func (h *hub) closeAll() {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		delete(h.subs, ch)
		close(ch)
	}
}
