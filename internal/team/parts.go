package team

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// A Part is a piece of the team layer outside its core, in a package of
// its own under internal/team (the Secretary, splitting, checkouts, the
// advisor and reviews). The core never imports a part: Options.Parts
// lists them, Attach gives each the Hub, and a part hooks itself in with
// the Handle and On methods below. internal/team/parts lists them all.
type Part interface {
	// Attach installs the part on h. It runs while Attach sets the Hub
	// up, before the Hub starts its own work (OnStart is for that).
	Attach(h *Hub) error
}

// CallFunc runs a `paddock` MCP tool for a session (Hub.Call).
type CallFunc func(ctx context.Context, me store.Session, tool string, args json.RawMessage) (mcpbus.Result, error)

// hooks are what the parts installed.
type hooks struct {
	routes   []func(*http.ServeMux)
	calls    map[string]CallFunc // session kind -> its tools
	start    []func()
	close    []func()
	status   []func(id, status string)
	reported []func(me store.Session, status, summary string)
	forget   []func(id string)
	archive  func(ctx context.Context, id string, confirm bool) error
	advising Advising
}

// PartOf is the part of type T installed on h (the zero T when none is).
func PartOf[T Part](h *Hub) T {
	for _, p := range h.opts.Parts {
		if t, ok := p.(T); ok {
			return t
		}
	}
	var zero T
	return zero
}

// HandleRoutes adds a part's endpoints to the API (Routes).
func (h *Hub) HandleRoutes(fn func(mux *http.ServeMux)) { h.hooks.routes = append(h.hooks.routes, fn) }

// HandleCalls runs the `paddock` MCP tools of the sessions of a kind of
// their own (store.KindSecretary) instead of the team's.
func (h *Hub) HandleCalls(kind string, fn CallFunc) {
	if h.hooks.calls == nil {
		h.hooks.calls = map[string]CallFunc{}
	}
	h.hooks.calls[kind] = fn
}

// OnStart runs fn once the Hub is set up, before Attach returns.
func (h *Hub) OnStart(fn func()) { h.hooks.start = append(h.hooks.start, fn) }

// OnClose runs fn as the Hub closes, after its own work has stopped and
// before the store closes: fn waits for what the part runs.
func (h *Hub) OnClose(fn func()) { h.hooks.close = append(h.hooks.close, fn) }

// OnStatus calls fn as a session's live status changes (the importer).
func (h *Hub) OnStatus(fn func(id, status string)) { h.hooks.status = append(h.hooks.status, fn) }

// OnReport calls fn as an agent reports on its task (a report not stale).
func (h *Hub) OnReport(fn func(me store.Session, status, summary string)) {
	h.hooks.reported = append(h.hooks.reported, fn)
}

// OnForget calls fn as the Hub forgets a session it deleted: a part drops
// what it keeps of it.
func (h *Hub) OnForget(fn func(id string)) { h.hooks.forget = append(h.hooks.forget, fn) }

func (h *Hub) statusChanged(id, status string) {
	for _, fn := range h.hooks.status {
		fn(id, status)
	}
}

func (h *Hub) reportedHook(me store.Session, status, summary string) {
	for _, fn := range h.hooks.reported {
		fn(me, status, summary)
	}
}

// HandleArchive is how a conversation's worktree is archived (the
// checkout part): a versions team keeping one version archives the rest.
func (h *Hub) HandleArchive(fn func(ctx context.Context, id string, confirm bool) error) {
	h.hooks.archive = fn
}

func (h *Hub) archiveWorktree(ctx context.Context, id string, confirm bool) error {
	if h.hooks.archive == nil {
		return errors.New("worktrees cannot be archived here")
	}
	return h.hooks.archive(ctx, id, confirm)
}
