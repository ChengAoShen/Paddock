package agentd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/worktree"
)

// Handler serves the local API:
//
//	GET  /v1/agents                               known agents
//	GET  /v1/sessions?side=1                      all sessions (side threads only with side=1, the secretary with secretary=1)
//	POST /v1/sessions                             start one (CreateRequest)
//	GET  /v1/sessions/{id}                        one session's Meta
//	POST /v1/sessions/{id}/prompt                 send a message (PromptRequest)
//	GET  /v1/sessions/{id}/events?since=N         event stream (SSE; Last-Event-ID works)
//	GET  /v1/sessions/{id}/items?since=N&lang=zh  the conversation folded (SSE of convfold.Patch; items.go)
//	GET  /v1/sessions/{id}/items/older?before=i42&limit=N&lang=zh  the items a window let go
//	DELETE /v1/sessions/{id}/queue/{qid}          take a waiting message back
//	POST /v1/sessions/{id}/queue/{qid}/send       send a waiting message now (QueueSendRequest)
//	POST /v1/sessions/{id}/queue/{qid}/move       reorder the waiting messages (QueueMoveRequest)
//	POST /v1/sessions/{id}/queue/resume           let a paused queue go on
//	POST /v1/sessions/{id}/config                 set one of the agent's config options (ConfigSetRequest) -> Meta
//	POST /v1/sessions/{id}/cancel                 cancel the current turn (CancelRequest: drop or keep the queue)
//	POST /v1/sessions/{id}/stop                   stop the agent
//	POST /v1/sessions/{id}/resume                 restart a stopped session
//	POST /v1/sessions/{id}/browser                add the browser's tools to it (browser.go)
//	GET  /v1/sessions/{id}/tasks                  the agent's background tasks (BackgroundTask)
//	POST /v1/sessions/{id}/tasks/{tid}/stop       stop one
//	POST /v1/sessions/{id}/goal                   set, pause, resume or stop its goal (GoalRequest, goal.go)
//	GET  /v1/sessions/{id}/checkpoints            list checkpoints
//	GET  /v1/sessions/{id}/checkpoints/{n}/diff   patch from checkpoint n to now
//	POST /v1/sessions/{id}/checkpoints/{n}/restore
//	GET  /v1/defaults                             per-agent defaults (model, mode, effort, direct, device, working settings)
//	PUT  /v1/defaults/{agent}                     replace one agent's defaults
//	POST /v1/attachments                          upload (raw body, Content-Type)
//	GET  /v1/attachments/{hash}                   download
//	GET  /v1/dirs?path=                           folders in a folder under home (names)
//	POST /v1/dirs                                 MakeFolderRequest → {path}: a new project's folder (mkdir, git init or clone)
//
// and the approval queue, rules, guard and mode endpoints (see
// approvalRoutes) and the terminal, git and checkout endpoints (see
// termRoutes).
//
// It only answers requests addressed to a loopback host, from no browser
// origin or a loopback one, so web pages cannot drive it.
func (m *Manager) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/agents", func(w http.ResponseWriter, r *http.Request) { reply(w, m.Agents(), nil) })
	mux.HandleFunc("POST /v1/agents/{id}/install", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Via string `json:"via"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		j, err := m.Install(r.PathValue("id"), req.Via)
		reply(w, j, err)
	})
	mux.HandleFunc("GET /v1/agents/{id}/install", func(w http.ResponseWriter, r *http.Request) {
		j, ok := m.InstallStatus(r.PathValue("id"))
		if !ok {
			reply(w, nil, &httpError{code: http.StatusNotFound, err: errors.New("no install of " + r.PathValue("id"))})
			return
		}
		reply(w, j, nil)
	})
	mux.HandleFunc("GET /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		list, err := m.Sessions()
		// A Hidden Bot (a side thread, the secretary) is in no list unless
		// its kind is asked for (?side=1, ?secretary=1).
		q := r.URL.Query()
		list = slices.DeleteFunc(list, func(x Meta) bool {
			g := GrantsOf(x)
			return g.Hidden && q.Get(g.ListParam) == ""
		})
		if list == nil {
			list = []Meta{}
		}
		markGone(list)
		// The status history goes only to who asks, of the hours asked
		// (?history=24): the list is polled, and the board's timeline is
		// the one that reads it (history.go).
		hours, _ := strconv.Atoi(r.URL.Query().Get("history"))
		for i := range list {
			list[i].History = historySince(list[i].History, time.Now().Add(-time.Duration(hours)*time.Hour), hours > 0)
		}
		reply(w, list, err)
	})
	mux.HandleFunc("POST /v1/sessions", func(w http.ResponseWriter, r *http.Request) {
		var req CreateRequest
		if !decode(w, r, &req) {
			return
		}
		meta, err := m.Create(r.Context(), req)
		reply(w, meta, err)
	})
	mux.HandleFunc("GET /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		meta, err := m.Session(r.PathValue("id"))
		reply(w, meta, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/prompt", func(w http.ResponseWriter, r *http.Request) {
		var req PromptRequest
		if !decode(w, r, &req) {
			return
		}
		ack, err := m.PromptAck(r.Context(), r.PathValue("id"), req)
		reply(w, ack, err)
	})
	mux.HandleFunc("DELETE /v1/sessions/{id}/queue/{qid}", func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok, m.Unqueue(r.Context(), r.PathValue("id"), r.PathValue("qid")))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/queue/{qid}/send", func(w http.ResponseWriter, r *http.Request) {
		var req QueueSendRequest
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req) // no body: send it the best way
		reply(w, ok, m.SendQueued(r.Context(), r.PathValue("id"), r.PathValue("qid"), req.Delivery))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/queue/{qid}/move", func(w http.ResponseWriter, r *http.Request) {
		var req QueueMoveRequest
		if !decode(w, r, &req) {
			return
		}
		reply(w, ok, m.MoveQueued(r.Context(), r.PathValue("id"), r.PathValue("qid"), req.To))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/queue/resume", func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok, m.ResumeQueue(r.Context(), r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/config", func(w http.ResponseWriter, r *http.Request) {
		var req ConfigSetRequest
		if !decode(w, r, &req) {
			return
		}
		meta, err := m.SetConfig(r.Context(), r.PathValue("id"), req)
		reply(w, meta, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/account", func(w http.ResponseWriter, r *http.Request) {
		// {"account": "provider/account" | "auto"}: a direct session's
		// account from the next turn on (accounts.go)
		var req struct {
			Account string `json:"account"`
		}
		if !decode(w, r, &req) {
			return
		}
		meta, err := m.SetAccount(r.Context(), r.PathValue("id"), strings.TrimSpace(req.Account))
		reply(w, meta, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		// No body, or an empty one, is the cancel there always was: the
		// queue goes with the turn.
		var req CancelRequest
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req)
		if req.KeepQueue {
			reply(w, ok, m.StopTurn(r.Context(), r.PathValue("id")))
			return
		}
		reply(w, ok, m.Cancel(r.Context(), r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		var req StopRequest // optional: a reason
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req)
		reply(w, ok, m.stopBy(r.Context(), r.PathValue("id"), req))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/resume", func(w http.ResponseWriter, r *http.Request) {
		meta, err := m.Resume(r.Context(), r.PathValue("id"))
		reply(w, meta, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/browser", func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok, m.AttachBrowser(r.PathValue("id")))
	})
	mux.HandleFunc("GET /v1/sessions/{id}/tasks", func(w http.ResponseWriter, r *http.Request) {
		list, err := m.Tasks(r.Context(), r.PathValue("id"))
		reply(w, list, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/tasks/{tid}/stop", func(w http.ResponseWriter, r *http.Request) {
		reply(w, ok, m.StopTask(r.Context(), r.PathValue("id"), r.PathValue("tid")))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/goal", func(w http.ResponseWriter, r *http.Request) {
		var req GoalRequest
		if !decode(w, r, &req) {
			return
		}
		reply(w, ok, m.Goal(r.Context(), r.PathValue("id"), req))
	})
	mux.HandleFunc("GET /v1/sessions/{id}/events", m.serveEvents)
	mux.HandleFunc("GET /v1/changes", m.serveChanges)
	mux.HandleFunc("GET /v1/sessions/{id}/items", m.serveItems)
	mux.HandleFunc("GET /v1/sessions/{id}/items/older", m.serveOlderItems)
	mux.HandleFunc("GET /v1/sessions/{id}/checkpoints", func(w http.ResponseWriter, r *http.Request) {
		list, err := m.Checkpoints(r.PathValue("id"))
		reply(w, list, err)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/checkpoints/{n}/diff", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil {
			reply(w, nil, badRequest(err))
			return
		}
		diff, err := m.Diff(r.PathValue("id"), n)
		if err != nil {
			reply(w, nil, err)
			return
		}
		w.Header().Set("Content-Type", "text/x-diff; charset=utf-8")
		_, _ = io.WriteString(w, diff)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/rewind/preview", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.URL.Query().Get("n"))
		if err != nil || n < 1 {
			reply(w, nil, badRequest(errors.New("n must be a positive checkpoint number")))
			return
		}
		preview, err := m.PreviewRestore(r.PathValue("id"), n)
		if errors.Is(err, worktree.ErrCheckpointNotFound) {
			err = notFound(err)
		}
		reply(w, preview, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/checkpoints/{n}/restore", func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.PathValue("n"))
		if err != nil {
			reply(w, nil, badRequest(err))
			return
		}
		backup, err := m.Restore(r.PathValue("id"), n)
		reply(w, map[string]any{"backup": backup}, err)
	})
	mux.HandleFunc("GET /v1/defaults", func(w http.ResponseWriter, r *http.Request) {
		d, err := m.Defaults()
		reply(w, d, err)
	})
	mux.HandleFunc("PUT /v1/defaults/{agent}", func(w http.ResponseWriter, r *http.Request) {
		var v agentcfg.Default
		if !decode(w, r, &v) {
			return
		}
		d, err := m.SetDefault(r.PathValue("agent"), v)
		reply(w, d, err)
	})
	m.setupRoutes(mux)
	m.approvalSvc.routes(mux)
	m.recordRoutes(mux)
	mux.HandleFunc("POST /v1/attachments", func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(io.LimitReader(r.Body, MaxAttachment+1))
		if err != nil {
			reply(w, nil, badRequest(err))
			return
		}
		a, err := m.SaveAttachment(data, r.Header.Get("Content-Type"))
		reply(w, a, err)
	})
	mux.HandleFunc("GET /v1/attachments/{hash}", func(w http.ResponseWriter, r *http.Request) {
		a, data, err := m.Attachment(r.PathValue("hash"))
		if err != nil {
			reply(w, nil, notFound(err))
			return
		}
		w.Header().Set("Content-Type", a.Mime)
		_, _ = w.Write(data)
	})
	m.termRoutes(mux)
	m.diagnoseRoutes(mux) // GET /v1/diagnose (diagnose.go)
	m.dirRoutes(mux)
	m.signInRoutes(mux)
	if x := m.extension(); x != nil {
		x.Routes(mux)
	}
	m.mu.Lock()
	routes := m.routes
	m.mu.Unlock()
	for _, f := range routes {
		f(mux)
	}
	return localOnly(m.signalWrites(mux))
}

var ok = map[string]bool{"ok": true}

// serveEvents streams events as Server-Sent Events: each event's id is
// its seq and its data the Event JSON.
func (m *Manager) serveEvents(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		since, _ = strconv.ParseInt(v, 10, 64)
	}
	id := r.PathValue("id")
	ch, backlog, err := m.EventsFrom(r.Context(), id, since)
	if err != nil {
		reply(w, nil, notFound(err))
		return
	}
	if backlog >= 0 {
		// where the past ends: the app shows the conversation once it has it
		w.Header().Set(BacklogHeader, strconv.FormatInt(backlog, 10))
	}
	m.views.add(id, 1) // a conversation open in an app: not idle (idle.go)
	defer m.views.add(id, -1)
	fl, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if fl != nil {
		fl.Flush()
	}
	lean := r.URL.Query().Get("lean") == "1"
	for e := range ch {
		if lean {
			e = leanEvent(e)
		}
		b, _ := json.Marshal(e)
		if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, b); err != nil {
			return
		}
		if fl != nil && len(ch) == 0 {
			fl.Flush()
		}
	}
}

// leanEvent drops from an event what no page shows, for a stream asked
// for lean (?lean=1, the app's): Claude Code's copy of a tool's whole
// result in _meta.claudeCode.toolResponse, which repeats the call's
// output and was a third of a long session's log. The log keeps it.
func leanEvent(e Event) Event {
	if e.Kind != EventUpdate || !bytes.Contains(e.Data, []byte(`"toolResponse"`)) {
		return e
	}
	var d map[string]json.RawMessage
	if json.Unmarshal(e.Data, &d) != nil {
		return e
	}
	var u map[string]json.RawMessage
	if json.Unmarshal(d["update"], &u) != nil {
		return e
	}
	var meta map[string]json.RawMessage
	if json.Unmarshal(u["_meta"], &meta) != nil {
		return e
	}
	var cc map[string]json.RawMessage
	if json.Unmarshal(meta["claudeCode"], &cc) != nil || cc["toolResponse"] == nil {
		return e
	}
	delete(cc, "toolResponse")
	meta["claudeCode"], _ = json.Marshal(cc)
	u["_meta"], _ = json.Marshal(meta)
	d["update"], _ = json.Marshal(u)
	if b, err := json.Marshal(d); err == nil {
		e.Data = b
	}
	return e
}

// BacklogHeader, on an event stream's answer, is the seq of the last
// event logged when it began (EventsFrom).
const BacklogHeader = "X-Paddock-Backlog"

type httpError struct {
	code int
	err  error
}

func (e *httpError) Error() string { return e.err.Error() }

func badRequest(err error) error { return &httpError{http.StatusBadRequest, err} }
func notFound(err error) error   { return &httpError{http.StatusNotFound, err} }

func reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := http.StatusBadRequest
		var he *httpError
		if errors.As(err, &he) {
			code = he.code
		} else if errors.Is(err, ErrNotIdle) {
			code = http.StatusConflict // a refusal, not a failure: the Hub tells them apart
		} else if strings.HasPrefix(err.Error(), "no session") || strings.HasPrefix(err.Error(), "no pending") {
			code = http.StatusNotFound
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(v); err != nil {
		reply(w, nil, badRequest(err))
		return false
	}
	return true
}

// localOnly refuses requests that did not come from this machine's own
// clients: a non-loopback Host (DNS rebinding) or a non-loopback browser
// Origin (cross-site requests).
func localOnly(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !loopback(r.Host) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" {
			u, err := url.Parse(o)
			if err != nil || !loopback(u.Host) {
				http.Error(w, "forbidden origin", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

func loopback(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// Backend is what a client (the CLI, a UI) needs from agentd: the Manager
// in-process, or Remote over the API.
type Backend interface {
	Create(ctx context.Context, req CreateRequest) (Meta, error)
	Prompt(ctx context.Context, id string, req PromptRequest) error
	Events(ctx context.Context, id string, since int64) (<-chan Event, error)
	Answer(ctx context.Context, approvalID, decision string) error
	Cancel(ctx context.Context, id string) error
	Stop(ctx context.Context, id string) error
}

var _ Backend = (*Manager)(nil)
var _ Backend = (*Remote)(nil)
