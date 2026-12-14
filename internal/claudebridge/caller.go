package claudebridge

import "context"

// Caller is what the gateway tells the bridge of a request beside its turn.
type Caller struct {
	// Session is the Paddock session the request is for: Drop ends the
	// runs kept for it.
	Session string
	// Queued is called when the request starts waiting in line for a
	// place (every Claude Code process the bridge may run is taken); the
	// function it returns is called when it stops waiting.
	Queued func() (done func())
}

type callerKey struct{}

// WithCaller tells the bridge of the request served with ctx.
func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

func callerOf(ctx context.Context) Caller {
	c, _ := ctx.Value(callerKey{}).(Caller)
	return c
}

// Drop ends the runs kept for a Paddock session whose conversation is over
// (stopped, cancelled, handed off): those waiting on its tool results and
// those idle for its next turn, so their places are free at once rather
// than when room runs short. A run mid-reply ends with its request. It
// says how many runs it ended. A run is marked ended under the locks
// findIdle and findWaiting take a run under, as letGo does.
func (b *Bridge) Drop(session string) int {
	if session == "" {
		return 0
	}
	var ended []*run
	var kept []*suspended
	b.mu.Lock()
	for r := range b.runs {
		r.mu.Lock()
		if r.session == session && (r.state == stWaiting || r.state == stIdle) {
			kept = append(kept, r.endedLocked()) // results that come after all branch off it
			r.state = stDead
			r.stopTimer()
			ended = append(ended, r)
		}
		r.mu.Unlock()
	}
	b.mu.Unlock()
	for _, s := range kept {
		b.keepEnded(s)
	}
	for _, r := range ended {
		r.proc.Kill()
	}
	if len(ended) > 0 {
		b.opt.Log.Info("claude bridge: the conversation is over; its runs end", "session", session, "runs", len(ended))
	}
	return len(ended)
}

// Keep recent stop reasons even after a process and its transcript are gone.
type runStop struct {
	session string
	reason  string
}

func (b *Bridge) recordStopLocked(session, reason string) {
	if session == "" {
		return
	}
	b.recentStops[b.nextStop] = runStop{session, reason}
	b.nextStop = (b.nextStop + 1) % len(b.recentStops)
}

func (b *Bridge) startReason(t Turn, session, fallback string) string {
	if session == "" {
		return fallback
	}
	said, _ := nextTurn(t)
	tools, web := toolsKey(t.Req.Tools), webSearchTool(t.Req.Tools)
	b.mu.Lock()
	defer b.mu.Unlock()
	for r := range b.runs {
		r.mu.Lock()
		differ := r.state == stIdle && r.session == session && said != "" && said == r.reply &&
			(r.toolsHash != tools || r.web != web)
		r.mu.Unlock()
		if differ {
			return "tools differ"
		}
	}
	for i := 1; i <= len(b.recentStops); i++ {
		stop := b.recentStops[(b.nextStop+len(b.recentStops)-i)%len(b.recentStops)]
		if stop.session == session {
			return stop.reason
		}
	}
	return fallback
}
