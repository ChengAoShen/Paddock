package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// Routes adds the team endpoints to agentd's API (documented in
// PLAN-旧版 (git history) "agentd API"):
//
//	GET  /v1/snapshot                      Snapshot: every project, task and agent (internal/agents)
//	GET  /v1/teams · POST /v1/teams (CreateTeamRequest)
//	GET  /v1/teams/{id}                    TeamStatus (board)
//	GET  /v1/teams/{id}/tree               lead → workers → sub-agents
//	GET  /v1/teams/{id}/messages?since=N   bus messages
//	POST /v1/teams/{id}/messages           {to, text, attachments:[hash]} from the human
//	GET  /v1/teams/{id}/events?since=N     SSE of TeamEvent
//	POST /v1/teams/{id}/delegate           DelegateRequest (on behalf of the lead)
//	POST /v1/sessions/{id}/delegate        DelegateRequest, under the lead of the session's team
//	POST /v1/teams/{id}/merge              MergeRequest
//	POST /v1/teams/{id}/stop               stop every member
//	GET  /v1/inbox?unread=1                     the human's inbox
//	GET  /v1/checkouts?project= · GET /v1/projects/{id}/checkouts   where projects are checked out, per device
//	PUT|DELETE /v1/projects/{id}/checkouts/{device}  CheckoutRequest: record, or clone there
//	GET  /v1/sessions/{id}/messages?all=1  conversation (current branch, or the whole tree)
//	PATCH /v1/sessions/{id}                {name}: the person renames an agent (team event "renamed")
//	GET  /v1/sessions/{id}/tree            the session and everything below it
//	GET  /v1/sessions/{id}/usage
//	POST /v1/sessions/{id}/fork · /split · /handoff · /rewind
//	POST /v1/sessions/{id}/attach {parent} · /detach   move an agent under another, or out of its team (attach.go)
//	POST /v1/sessions/{id}/split/suggest · /split/preview · /rejoin · GET /v1/sessions/{id}/splits
//	GET|POST|DELETE /v1/sessions/{id}/side · POST /v1/sessions/{id}/side/continue   side questions (side.go)
//	POST /v1/merge                         MergeRequest
//	GET  /v1/deliverables?team=&session=&project=&agent=&type=&show=presented|other&q=&sort=time|type|name&hidden=1
//	GET  /v1/deliverables/{id} · /v1/deliverables/{id}/content?version=N
//	PATCH /v1/deliverables/{id}            {label, hidden}: the name shown, removed from the list (the file is never touched)
//	GET|POST /v1/drafts · PUT|DELETE /v1/drafts/{id} · POST /v1/drafts/launch   draft agents (drafts.go)
//	POST /v1/tasks/{id}/accept · /accept/undo   0.0.22 Apps' acceptance: answers, does nothing (accept.go)
//	POST /v1/bus/call                      the `paddock` MCP server's tool calls (session token)
func (h *Hub) Routes(mux *http.ServeMux) {
	h.publishRoutes(mux)
	h.projectSettingsRoutes(mux) // xteam.go: GET|PUT /v1/projects/{id}/settings
	h.recordRoutes(mux)          // records.go: /v1/conversations
	h.reclaimRoutes(mux)         // reclaim.go: idle stop setting, cleaning worktrees
	h.autoMergeRoutes(mux)       // automerge.go: a team's auto-merge setting
	h.versionsRoutes(mux)        // versions.go: compare a versions team's versions, keep one
	h.reportRoutes(mux)          // reports.go: tasks and their reports
	h.reportActionRoutes(mux)    // report_actions.go: send back (0.0.22 Apps)
	h.draftRoutes(mux)           // drafts.go: agents set up on the Graph, not started
	h.seatRoutes(mux)            // seats.go: places on a team, kept across hand-offs
	h.acceptRoutes(mux)          // accept.go: 0.0.22 Apps' accept, a no-op
	h.attentionRoutes(mux)       // attention.go: unified "Needs You" triage queue
	h.memoryRoutes(mux)          // memory.go: project .paddock/MEMORY.md
	h.eventRoutes(mux)           // memory.go: scheduled /v1/events CRUD
	h.timezoneRoutes(mux)        // timezone.go: 我的时区
	for _, fn := range h.hooks.routes {
		fn(mux) // the parts' (parts.go)
	}
	mux.HandleFunc("GET /v1/snapshot", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, h.Snapshot(), nil)
	})
	mux.HandleFunc("GET /v1/teams", func(w http.ResponseWriter, r *http.Request) {
		teams, err := h.db.Teams()
		out := []TeamStatus{}
		for _, t := range teams {
			if t.Status == statusMerged {
				continue // its members moved into another team (attach.go)
			}
			if ts, err := h.TeamStatus(t.ID); err == nil {
				out = append(out, ts)
			}
		}
		Reply(w, out, err)
	})
	mux.HandleFunc("POST /v1/teams", func(w http.ResponseWriter, r *http.Request) {
		var req CreateTeamRequest
		if !Decode(w, r, &req) {
			return
		}
		ts, err := h.CreateTeam(context.WithoutCancel(r.Context()), req)
		Reply(w, ts, err)
	})
	mux.HandleFunc("GET /v1/teams/{id}", func(w http.ResponseWriter, r *http.Request) {
		ts, err := h.TeamStatus(r.PathValue("id"))
		Reply(w, ts, NotFound(err))
	})
	mux.HandleFunc("GET /v1/teams/{id}/tree", func(w http.ResponseWriter, r *http.Request) {
		if _, err := h.db.Team(r.PathValue("id")); err != nil {
			Reply(w, nil, NotFound(fmt.Errorf("no team %s", r.PathValue("id"))))
			return
		}
		v, err := h.TeamTree(r.PathValue("id"))
		Reply(w, v, err)
	})
	mux.HandleFunc("GET /v1/teams/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		v, err := h.db.TeamMessages(r.PathValue("id"), since)
		Reply(w, h.messageViews(v), err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			To          string   `json:"to"`
			Text        string   `json:"text"`
			Attachments []string `json:"attachments"`
		}
		if !Decode(w, r, &req) {
			return
		}
		m, err := h.HumanSend(r.PathValue("id"), req.To, req.Text, req.Attachments)
		Reply(w, m, err)
	})
	mux.HandleFunc("GET /v1/teams/{id}/events", h.serveTeamEvents)
	mux.HandleFunc("POST /v1/teams/{id}/delegate", func(w http.ResponseWriter, r *http.Request) {
		var req DelegateRequest
		if !Decode(w, r, &req) {
			return
		}
		t, err := h.db.Team(r.PathValue("id"))
		if err != nil || t.Lead == "" {
			Reply(w, nil, NotFound(fmt.Errorf("no team %s with a lead", r.PathValue("id"))))
			return
		}
		req.byUser = true
		res, err := h.delegate(context.WithoutCancel(r.Context()), h.EnsureRow(t.Lead), req)
		if err == nil && res.IsError {
			err = errors.New(res.Joined())
		}
		replyText(w, res.Joined(), err)
	})
	// The same for a conversation: under the agent of its team the request
	// names (default its lead); a session in no team becomes the lead of
	// one as it delegates.
	mux.HandleFunc("POST /v1/sessions/{id}/delegate", func(w http.ResponseWriter, r *http.Request) {
		var req DelegateRequest
		if !Decode(w, r, &req) {
			return
		}
		x, err := h.db.Session(r.PathValue("id"))
		if err != nil {
			Reply(w, nil, NotFound(fmt.Errorf("no session %s", r.PathValue("id"))))
			return
		}
		lead := h.EnsureTeam(x)
		if lead.Team == "" {
			Reply(w, nil, errors.New("could not make a team of the conversation"))
			return
		}
		if t, err := h.db.Team(lead.Team); err == nil && t.Lead != "" && t.Lead != lead.ID {
			if lead, err = h.db.Session(t.Lead); err != nil {
				Reply(w, nil, NotFound(err))
				return
			}
		}
		if req.Parent != "" && req.Parent != lead.ID {
			p, err := h.db.Session(req.Parent)
			switch {
			case err != nil:
				Reply(w, nil, NotFound(fmt.Errorf("no session %s", req.Parent)))
				return
			case p.Team != lead.Team:
				Reply(w, nil, BadRequest(fmt.Errorf("%s is not in this team", req.Parent)))
				return
			case p.Kind == store.KindSubagent || p.Role == RoleHistory || p.Status == "handed_off":
				Reply(w, nil, BadRequest(fmt.Errorf("an agent cannot be added under %s", FirstNonEmpty(p.Name, p.ID))))
				return
			}
			lead = p
		}
		req.byUser = true
		res, err := h.delegate(context.WithoutCancel(r.Context()), lead, req)
		if err == nil && res.IsError {
			err = errors.New(res.Joined())
		}
		replyText(w, res.Joined(), err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/merge", func(w http.ResponseWriter, r *http.Request) {
		var req MergeRequest
		if !Decode(w, r, &req) {
			return
		}
		if req.Into == "" {
			if t, err := h.db.Team(r.PathValue("id")); err == nil {
				req.Into = t.Lead
			}
		}
		v, err := h.Merge(context.WithoutCancel(r.Context()), req)
		Reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/teams/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		ms, err := h.Members(r.PathValue("id"))
		for _, x := range ms {
			_ = h.m.Stop(r.Context(), x.ID)
		}
		if c, ok := h.AdvisorOf(r.PathValue("id")); ok {
			_ = h.m.Stop(r.Context(), c.Session) // a later consultation starts it again
		}
		Reply(w, map[string]bool{"ok": true}, err)
	})
	mux.HandleFunc("POST /v1/inbox/read", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			IDs []int64 `json:"ids"`
		}
		if !Decode(w, r, &req) {
			return
		}
		unread, err := h.db.Inbox(store.ToHuman, true)
		if err != nil {
			Reply(w, nil, err)
			return
		}
		through := map[string]int64{}
		for _, m := range unread {
			if slices.Contains(req.IDs, m.ID) && ForPerson(m) {
				through[m.From] = max(through[m.From], m.ID)
			}
		}
		var read []int64
		for _, m := range unread {
			if m.ID <= through[m.From] {
				read = append(read, m.ID)
			}
		}
		Reply(w, map[string]bool{"ok": true}, h.db.MarkRead(store.ToHuman, read))
	})
	mux.HandleFunc("GET /v1/inbox", func(w http.ResponseWriter, r *http.Request) {
		unread := r.URL.Query().Get("unread") != ""
		v, err := h.db.Inbox(store.ToHuman, unread)
		if unread {
			keep := v[:0]
			for _, m := range v {
				if ForPerson(m) {
					keep = append(keep, m)
				}
			}
			v = keep
		}
		Reply(w, v, err)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/messages", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		h.Flush()
		x, err := h.db.Session(id)
		if err != nil {
			Reply(w, nil, NotFound(fmt.Errorf("no session %s", id)))
			return
		}
		var msgs []store.Message
		if r.URL.Query().Get("all") != "" {
			msgs, err = h.db.Messages(id)
		} else {
			msgs, err = h.db.History(id)
		}
		if msgs == nil {
			msgs = []store.Message{}
		}
		Reply(w, map[string]any{"session": id, "head": x.Head, "messages": msgs}, err)
	})
	mux.HandleFunc("PATCH /v1/sessions/{id}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Name *string `json:"name"`
		}
		if !Decode(w, r, &req) {
			return
		}
		if req.Name == nil {
			Reply(w, nil, BadRequest(errors.New("nothing to change (name)")))
			return
		}
		x, err := h.Rename(r.PathValue("id"), *req.Name)
		if err == nil {
			x.Status = shownStatus(x, h.Meta(x.ID))
		}
		Reply(w, x, err)
	})
	mux.HandleFunc("GET /v1/sessions/{id}/tree", func(w http.ResponseWriter, r *http.Request) {
		h.Flush()
		v, err := h.SessionTree(r.PathValue("id"))
		Reply(w, v, NotFound(err))
	})
	mux.HandleFunc("GET /v1/sessions/{id}/usage", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, h.SessionUsage(r.PathValue("id")), nil)
	})
	op := func(name string, fn func(ctx context.Context, id string, body []byte) (OpResult, error)) {
		mux.HandleFunc("POST /v1/sessions/{id}/"+name, func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(io.LimitReader(r.Body, 8<<20))
			if err != nil {
				Reply(w, nil, BadRequest(err))
				return
			}
			if len(body) == 0 {
				body = []byte("{}")
			}
			v, err := fn(context.WithoutCancel(r.Context()), r.PathValue("id"), body)
			Reply(w, v, err)
		})
	}
	op("fork", func(ctx context.Context, id string, b []byte) (OpResult, error) {
		var req ForkRequest
		if err := json.Unmarshal(b, &req); err != nil {
			return OpResult{}, BadRequest(err)
		}
		return h.Fork(ctx, id, req)
	})
	h.sideRoutes(mux) // side questions (side.go)
	op("handoff", func(ctx context.Context, id string, b []byte) (OpResult, error) {
		var req HandoffRequest
		if err := json.Unmarshal(b, &req); err != nil {
			return OpResult{}, BadRequest(err)
		}
		return h.Handoff(ctx, id, req)
	})
	op("attach", func(ctx context.Context, id string, b []byte) (OpResult, error) {
		var req AttachRequest
		if err := json.Unmarshal(b, &req); err != nil {
			return OpResult{}, BadRequest(err)
		}
		return h.AttachSession(ctx, id, req)
	})
	op("detach", func(ctx context.Context, id string, b []byte) (OpResult, error) {
		return h.DetachSession(ctx, id)
	})
	op("rewind", func(ctx context.Context, id string, b []byte) (OpResult, error) {
		var req RewindRequest
		if err := json.Unmarshal(b, &req); err != nil {
			return OpResult{}, BadRequest(err)
		}
		return h.Rewind(ctx, id, req)
	})
	mux.HandleFunc("POST /v1/merge", func(w http.ResponseWriter, r *http.Request) {
		var req MergeRequest
		if !Decode(w, r, &req) {
			return
		}
		v, err := h.Merge(context.WithoutCancel(r.Context()), req)
		Reply(w, v, err)
	})
	mux.HandleFunc("GET /v1/deliverables", func(w http.ResponseWriter, r *http.Request) {
		h.Flush()
		q := r.URL.Query()
		v, err := h.ListDeliverables(store.DeliverableFilter{Team: q.Get("team"), Session: q.Get("session"), Project: q.Get("project"),
			Agent: q.Get("agent"), Type: q.Get("type"), Show: q.Get("show"), Query: q.Get("q"), Sort: q.Get("sort"), Hidden: q.Get("hidden") == "1"})
		if err != nil {
			err = BadRequest(err)
		}
		Reply(w, v, err)
	})
	mux.HandleFunc("GET /v1/deliverables/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.db.Deliverable(r.PathValue("id"))
		if err == nil {
			h.dlv.decorate(&v)
		}
		Reply(w, v, NotFound(err))
	})
	mux.HandleFunc("PATCH /v1/deliverables/{id}", func(w http.ResponseWriter, r *http.Request) {
		var e store.DeliverableEdit
		if !Decode(w, r, &e) {
			return
		}
		v, err := h.db.EditDeliverable(r.PathValue("id"), e)
		if err == nil {
			h.dlv.invalidateMissing(v.Path)
			h.dlv.decorate(&v)
		}
		Reply(w, v, NotFound(err))
	})
	mux.HandleFunc("GET /v1/deliverables/{id}/content", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("version"))
		// Streamed from its file, in ranges when asked (a video player
		// seeking), never read whole.
		v, f, mod, err := h.dlv.open(r.PathValue("id"), n)
		if err != nil {
			Reply(w, nil, NotFound(err))
			return
		}
		defer f.Close()
		if v.Mime != "" {
			w.Header().Set("Content-Type", v.Mime)
		} else {
			w.Header().Set("Content-Type", "application/octet-stream")
		}
		// HTML deliverables are agent-made pages: keep them from running
		// with this origin's rights if opened directly.
		w.Header().Set("Content-Security-Policy", "sandbox")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, "", mod, f)
	})
	mux.HandleFunc("POST /v1/bus/call", func(w http.ResponseWriter, r *http.Request) {
		session := r.Header.Get("X-Paddock-Session")
		if !h.checkToken(session, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")) {
			Reply(w, nil, &HTTPError{http.StatusUnauthorized, errors.New("bad bus token")})
			return
		}
		var req struct {
			Tool      string          `json:"tool"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if !Decode(w, r, &req) {
			return
		}
		if len(req.Arguments) == 0 || string(req.Arguments) == "null" {
			req.Arguments = json.RawMessage("{}")
		}
		res, err := h.Call(r.Context(), session, req.Tool, req.Arguments)
		Reply(w, res, err)
	})
}

// HumanSend posts a message from the person at the board to a team.
func (h *Hub) HumanSend(team, to, text string, hashes []string) (store.BusMessage, error) {
	t, err := h.db.Team(team)
	if err != nil {
		return store.BusMessage{}, NotFound(fmt.Errorf("no team %s", team))
	}
	if strings.TrimSpace(text) == "" && len(hashes) == 0 {
		return store.BusMessage{}, BadRequest(errors.New("empty message"))
	}
	var att []store.AttachmentRef
	for _, hash := range hashes {
		a, _, err := h.m.Attachment(hash)
		if err != nil {
			return store.BusMessage{}, BadRequest(err)
		}
		att = append(att, store.AttachmentRef{Hash: hash, Mime: a.Mime, Size: a.Size})
	}
	if to == "" {
		to = t.Lead
	}
	me := store.Session{ID: store.ToHuman, Team: team, Name: store.ToHuman}
	recips, target, err := h.resolve(me, to)
	if err != nil {
		return store.BusMessage{}, BadRequest(err)
	}
	var keep []string
	for _, r := range recips {
		if r != store.ToHuman {
			keep = append(keep, r)
		}
	}
	m, err := h.Send(store.BusMessage{Team: team, From: store.ToHuman, FromName: store.ToHuman, To: target, Text: text, Attachments: att}, keep)
	if err != nil {
		return m, err
	}
	// The person's message brings a stopped recipient back, whoever or
	// whatever stopped it, as typing in its conversation does (a message
	// between agents leaves one the person stopped stopped: StoppedNote).
	for _, r := range keep {
		h.ResumeForPerson(r)
	}
	return m, nil
}

func (h *Hub) serveTeamEvents(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
	if v := r.Header.Get("Last-Event-ID"); v != "" {
		since, _ = strconv.ParseInt(v, 10, 64)
	}
	ch, err := h.TeamEvents(r.Context(), r.PathValue("id"), since)
	if err != nil {
		Reply(w, nil, NotFound(err))
		return
	}
	fl, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	if fl != nil {
		fl.Flush()
	}
	for e := range ch {
		b, _ := json.Marshal(e)
		if _, err := fmt.Fprintf(w, "id: %d\ndata: %s\n\n", e.Seq, b); err != nil {
			return
		}
		if fl != nil && len(ch) == 0 {
			fl.Flush()
		}
	}
}

type HTTPError struct {
	code int
	err  error
}

func (e *HTTPError) Error() string { return e.err.Error() }

func (e *HTTPError) Unwrap() error { return e.err }

// WithStatus is err answered with HTTP status code.
func WithStatus(code int, err error) error { return &HTTPError{code, err} }

func BadRequest(err error) error {
	if err == nil {
		return nil
	}
	return &HTTPError{http.StatusBadRequest, err}
}

func NotFound(err error) error {
	if err == nil {
		return nil
	}
	return &HTTPError{http.StatusNotFound, err}
}

func Reply(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		code := http.StatusBadRequest
		var he *HTTPError
		if errors.As(err, &he) {
			code = he.code
		} else if errors.Is(err, store.ErrNotFound) || strings.HasPrefix(err.Error(), "no session") {
			code = http.StatusNotFound
		}
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// replyText sends a tool's text: as JSON when it is JSON, else wrapped.
func replyText(w http.ResponseWriter, text string, err error) {
	if err != nil {
		Reply(w, nil, err)
		return
	}
	if json.Valid([]byte(text)) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, text)
		return
	}
	Reply(w, map[string]string{"message": text}, nil)
}

func Decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<20)).Decode(v); err != nil && !errors.Is(err, io.EOF) {
		Reply(w, nil, BadRequest(err))
		return false
	}
	return true
}

var _ agentd.Extension = (*Hub)(nil)
