package claudebridge

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"
)

// room takes a place for a new process: a free one, else an idle run's,
// else that of a run waiting on tool results for RoomPark or longer, else
// it waits in line for one (magpie's claudeRoom), first come first served,
// for as long as ctx (the request's client) waits. Only a line that hasn't
// moved for RoomWait (no run ended, went idle or could be let go, nobody
// took a place) is answered busy: the bridge is stuck. A conversation whose
// run was let go goes on in a new run told it all, its tool results too
// should they come after all: a client stopped mid-call (a conversation
// stopped, a sub agent let go) never sends them, and its run would hold
// its place for WaitKeep.
func (b *Bridge) room(ctx context.Context) (func(), error) {
	take := func() func() {
		select {
		case b.slots <- struct{}{}:
			var once sync.Once
			return func() { once.Do(func() { <-b.slots; b.nudge() }) }
		default:
			return nil
		}
	}
	b.mu.Lock()
	empty := len(b.line) == 0
	b.mu.Unlock()
	if empty {
		if rel := take(); rel != nil {
			return rel, nil
		}
	}
	me := new(int)
	b.mu.Lock()
	b.line = append(b.line, me)
	ahead := len(b.line) - 1
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.line = slices.DeleteFunc(b.line, func(p *int) bool { return p == me })
		b.mu.Unlock()
		b.nudge() // the next in line may go
	}()
	b.opt.Log.Info("claude bridge: every place is taken; the request waits in line", "most", b.opt.MaxRuns, "ahead", ahead)
	if q := callerOf(ctx).Queued; q != nil {
		done := q()
		defer done()
	}
	stuck := time.NewTimer(b.opt.RoomWait)
	defer stuck.Stop()
	for {
		b.mu.Lock()
		head := b.line[0] == me
		freed := b.freed
		b.mu.Unlock()
		if head {
			if rel := take(); rel != nil {
				return rel, nil
			}
			b.letGo()
		}
		select {
		case <-freed:
			stuck.Reset(b.opt.RoomWait)
		case <-time.After(200 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-stuck.C:
			b.opt.Log.Warn("claude bridge: the line for a place hasn't moved; answering busy", "most", b.opt.MaxRuns, "for", b.opt.RoomWait)
			return nil, fmt.Errorf("%d Claude Code processes are running, as many as may run at once; none ended or could be let go within %s", b.opt.MaxRuns, b.opt.RoomWait)
		}
	}
}

func (b *Bridge) nudge() {
	b.mu.Lock()
	close(b.freed)
	b.freed = make(chan struct{})
	b.mu.Unlock()
}

// letGo ends one run for room: the one idle longest, else the one waiting
// on tool results with the smallest context, if parked for RoomPark or
// longer. Suspended sessions already hold no slot. It lets none go while
// one it let go is still ending, so asks waiting together end no more runs
// than they need (magpie's leaving). The run is marked ended under the
// locks findIdle and findWaiting take a run under, so one taken for a turn
// meanwhile is never the one let go.
func (b *Bridge) letGo() {
	b.mu.Lock()
	var idle, parked *run
	var idleAt, parkedAt time.Time
	var parkedTokens int
	for r := range b.runs {
		r.mu.Lock()
		state, at, tokens := r.state, r.parked, r.contextTokens
		r.mu.Unlock()
		switch {
		case state == stDead:
			b.mu.Unlock()
			return // ending already: its place comes free
		case state == stIdle && (idle == nil || at.Before(idleAt)):
			idle, idleAt = r, at
		case state == stWaiting && time.Since(at) >= b.opt.RoomPark && (parked == nil || tokens < parkedTokens || tokens == parkedTokens && at.Before(parkedAt)):
			parked, parkedAt, parkedTokens = r, at, tokens
		}
	}
	r := idle
	if r == nil {
		r = parked
	}
	var s, e *suspended
	if r != nil {
		r.mu.Lock()
		if r == idle {
			s = r.suspensionLocked() // its conversation resumes its session
		} else {
			e = r.endedLocked() // its tool results branch off its session
		}
		r.state = stDead
		r.stopTimer()
		b.recordStopLocked(r.session, "evicted")
		r.mu.Unlock()
	}
	b.mu.Unlock()
	if r == nil {
		return
	}
	b.addSuspended(s)
	b.keepEnded(e)
	if r == parked {
		b.opt.Log.Info("claude bridge: a run waiting on tool results is let go to make room; its tool results go on in its session, kept",
			"account", accountName(r.dir), "waited", time.Since(parkedAt).Round(time.Second), "context_tokens", parkedTokens, "most", b.opt.MaxRuns)
	}
	r.proc.Kill()
}
