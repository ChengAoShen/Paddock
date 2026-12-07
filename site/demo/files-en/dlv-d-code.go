package pool

import (
	"context"
	"sync"
	"time"
)

// Poller asks a provider for its quota windows, one poll at a time.
type Poller struct {
	mu   sync.Mutex // serializes polls: two at once raced on plan
	last time.Time
	poll func(context.Context) (Plan, error)
}

// Poll refreshes the plan unless one was read in the last minute.
func (p *Poller) Poll(ctx context.Context) (Plan, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Since(p.last) < time.Minute {
		return p.cached, nil
	}
	plan, err := p.poll(ctx)
	if err != nil {
		return Plan{}, err
	}
	p.last, p.cached = time.Now(), plan
	return plan, nil
}
