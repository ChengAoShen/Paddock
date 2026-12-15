package agentd

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"paddock/internal/convfold"
)

// The conversation folded on the Hub (docs/DESIGN-代码结构.md 六): the
// app of 0.0.22 reads a session's conversation from here, as patches of
// what changed (convfold.Serve), not as raw events it folds itself. An
// older app goes on with /events.

// foldEvents is a session's log from its start and what comes after, as
// the fold reads it, and the seq where the log ended when it began (-1:
// not known).
func (m *Manager) foldEvents(ctx context.Context, id string) (<-chan convfold.AgentdEvent, int64, error) {
	ch, backlog, err := m.EventsFrom(ctx, id, 0)
	if err != nil {
		return nil, -1, err
	}
	out := make(chan convfold.AgentdEvent, 64)
	go func() {
		defer close(out)
		for e := range ch {
			select {
			case out <- convfold.AgentdEvent(e):
			case <-ctx.Done():
				return
			}
		}
	}()
	return out, backlog, nil
}

func (m *Manager) serveItems(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := r.URL.Query()
	since, _ := strconv.ParseInt(q.Get("since"), 10, 64)
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		since, _ = strconv.ParseInt(v, 10, 64)
	}
	if m.caughtUp(id, since) {
		// A stopped session the app's mirror has to the end: nothing to
		// fold, nothing to send, and the stream ends as the stream of a
		// stopped session does. The app, back to an open conversation
		// that stopped, asked this every 2 s, and the Hub folded the
		// whole log each time.
		w.Header().Set(BacklogHeader, strconv.FormatInt(since, 10))
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		return
	}
	ch, backlog, err := m.foldEvents(r.Context(), id)
	if err != nil {
		reply(w, nil, notFound(err))
		return
	}
	if backlog >= 0 {
		w.Header().Set(BacklogHeader, strconv.FormatInt(backlog, 10))
	}
	m.views.add(id, 1) // a conversation open in an app: not idle (idle.go)
	defer m.views.add(id, -1)
	convfold.Serve(w, r, ch, backlog, since, q.Get("lang"))
}

// caughtUp says the session (this Hub's) is not running and its log ends at since,
// where the app's mirror is (read from the log's end, not folded).
func (m *Manager) caughtUp(id string, since int64) bool {
	if since <= 0 || m.remote(id) != nil || m.get(id) != nil {
		return false // a node's session, or one running: its stream
	}
	last, err := m.store.TailSeq(id)
	return err == nil && last == since
}

// serveOlderItems answers the items before ?before= (an item id) that
// the window let go, the last ?limit= of them (at most convfold.MaxItems).
func (m *Manager) serveOlderItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	end := convfold.ItemSeq(q.Get("before"))
	if end < 0 {
		reply(w, nil, badRequest(errors.New("before: an item id (i42)")))
		return
	}
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > convfold.MaxItems {
		limit = convfold.MaxItems
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	ch, backlog, err := m.foldEvents(ctx, r.PathValue("id"))
	if err != nil {
		reply(w, nil, notFound(err))
		return
	}
	last := func(e convfold.AgentdEvent) bool { return backlog >= 0 && e.Seq >= backlog }
	if backlog < 0 {
		// a node's session: its log is in once it is quiet
		quiet := make(chan convfold.AgentdEvent)
		go func() {
			defer close(quiet)
			t := time.NewTimer(2 * time.Second)
			defer t.Stop()
			for {
				select {
				case e, ok := <-ch:
					if !ok {
						return
					}
					select {
					case quiet <- e:
					case <-ctx.Done():
						return
					}
					t.Reset(300 * time.Millisecond)
				case <-t.C:
					return
				case <-ctx.Done():
					return
				}
			}
		}()
		ch = quiet
	}
	items := convfold.Older(ch, end, convfold.Translator(q.Get("lang")), nil, last)
	if len(items) > limit {
		items = items[len(items)-limit:]
	}
	if items == nil {
		items = []convfold.Item{}
	}
	reply(w, map[string]any{"items": items}, nil)
}
