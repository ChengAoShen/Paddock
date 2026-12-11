package agentd

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// Feed event kinds.
const (
	FeedSnapshot    = "snapshot"     // first: the pending list
	FeedApproval    = "approval"     // a new pending item: Approval
	FeedResolved    = "resolved"     // an item was answered or withdrawn: Resolution (+ session): drop its card
	FeedMode        = "mode"         // a session's permission mode changed: ModeEvent
	FeedRule        = "rule"         // a rule was made or changed: Rule
	FeedRuleDeleted = "rule_deleted" // {id}
)

// FeedEvent is one event of the approvals feed.
type FeedEvent struct {
	Seq     int64           `json:"seq"`
	Time    time.Time       `json:"time"`
	Kind    string          `json:"kind"`
	Session string          `json:"session,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type feed struct {
	mu   sync.Mutex
	seq  int64
	subs map[chan FeedEvent]struct{}
}

// feed sends an event to the feed's subscribers (never blocks: a
// subscriber that falls behind is dropped).
func (svc *approvalSvc) feed(kind, session string, data any) {
	raw, ok := data.(json.RawMessage)
	if !ok {
		raw, _ = json.Marshal(data)
	}
	svc.fd.mu.Lock()
	defer svc.fd.mu.Unlock()
	svc.fd.seq++
	e := FeedEvent{Seq: svc.fd.seq, Time: time.Now().UTC(), Kind: kind, Session: session, Data: raw}
	for ch := range svc.fd.subs {
		select {
		case ch <- e:
		default:
			delete(svc.fd.subs, ch)
			close(ch)
		}
	}
}

// feedEvent forwards a session event that clients of the queue care about.
func (svc *approvalSvc) feedEvent(e Event) {
	switch e.Kind {
	case EventPermission:
		svc.feed(FeedApproval, e.Session, e.Data)
	case EventResolved:
		svc.feed(FeedResolved, e.Session, e.Data)
	case EventMode:
		svc.feed(FeedMode, e.Session, e.Data)
	}
}

func (svc *approvalSvc) ApprovalFeed(ctx context.Context) <-chan FeedEvent {
	ch := make(chan FeedEvent, 256)
	svc.fd.mu.Lock()
	if svc.fd.subs == nil {
		svc.fd.subs = map[chan FeedEvent]struct{}{}
	}
	svc.fd.subs[ch] = struct{}{}
	seq := svc.fd.seq
	svc.fd.mu.Unlock()
	out := make(chan FeedEvent, 16)
	go func() {
		defer close(out)
		defer func() {
			svc.fd.mu.Lock()
			if _, ok := svc.fd.subs[ch]; ok {
				delete(svc.fd.subs, ch)
				close(ch)
			}
			svc.fd.mu.Unlock()
		}()
		snap, _ := json.Marshal(svc.Approvals())
		select {
		case out <- FeedEvent{Seq: seq, Time: time.Now().UTC(), Kind: FeedSnapshot, Data: snap}:
		case <-ctx.Done():
			return
		}
		for {
			select {
			case e, ok := <-ch:
				if !ok {
					return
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

// ApprovalFeed streams the queue's changes: a snapshot of the pending
// items first, then new items, resolutions (drop the card), mode changes
// and rule changes. The channel closes when ctx ends or the reader falls
// behind.
func (m *Manager) ApprovalFeed(ctx context.Context) <-chan FeedEvent {
	return m.approvalSvc.ApprovalFeed(ctx)
}
