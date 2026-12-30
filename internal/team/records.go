package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/convimport"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// Conversation records (CONCEPTS-愿景-2026-11 (git history) §5.4, API in PLAN-旧版 (git history)
// "Conversations API"): every conversation of every project, agent and
// device in one list with full-text search; taking one out of its tree,
// moving it to another project, continuing it with another agent;
// export; importing the agents' own histories; archive and delete.
//
//	GET    /v1/conversations                    list / search (ConvFilter as query parameters) → ConvPage
//	GET    /v1/conversations/{id}?all=1         {conversation, head, messages}
//	POST   /v1/conversations/{id}/detach        {project?}: a tree of its own
//	POST   /v1/conversations/{id}/move          {project}: to another project (detached first if not a root)
//	POST   /v1/conversations/{id}/attach        {parent}: hang it below another conversation
//	POST   /v1/conversations/{id}/continue      ContinueRequest: carry on with an agent (handoff)
//	POST   /v1/conversations/{id}/archive       {archived?, tree?}
//	POST   /v1/conversations/{id}/unarchive     {tree?}
//	DELETE /v1/conversations/{id}?purge=1       soft delete (purged after 30 days; purge=1 now)
//	POST   /v1/conversations/{id}/restore       undo a soft delete
//	GET    /v1/conversations/{id}/export        ?format=markdown|json|html&tree=1&envelope=1
//	GET    /v1/conversations/importable         ?source=claude,codex&limit=
//	POST   /v1/conversations/import             ImportRequest → ImportPlan (dry_run previews without writing)

// records is the conversation records' state of a Hub.
type records struct {
	once sync.Once
	mu   sync.Mutex
	// tails follow agents' histories while they run in terminal mode.
	tails map[string]*termTail
	// scan caches the importable list briefly (it reads many files).
	scanAt   time.Time
	scanList []convimport.Candidate
}

var recordsOf sync.Map // *Hub -> *records

func (h *Hub) recs() *records {
	v, _ := recordsOf.LoadOrStore(h, &records{tails: map[string]*termTail{}})
	r := v.(*records)
	r.once.Do(func() {
		// Not in h.bg (which waits for name generation): it lives as long
		// as the Hub and ends with h.ctx.
		go h.purgeLoop(r)
	})
	return r
}

// purgeEvery is how often deleted conversations past PurgeAfter are
// purged (also once shortly after start).
var purgeEvery = 6 * time.Hour

// purgeLoop purges expired conversations: once shortly after start, then
// every purgeEvery. It writes only when something expired.
func (h *Hub) purgeLoop(r *records) {
	defer recordsOf.Delete(h)
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			r.stopTails()
			return
		case <-t.C:
		}
		if n, err := h.PurgeExpired(h.ctx, time.Now()); err != nil {
			h.log.Warn("purge deleted conversations", "err", err)
		} else if n > 0 {
			h.log.Info("purged deleted conversations", "count", n)
		}
		t.Reset(purgeEvery)
	}
}

// PurgeExpired purges the conversations deleted more than PurgeAfter
// before now; it returns how many.
func (h *Hub) PurgeExpired(ctx context.Context, now time.Time) (int, error) {
	ids, err := h.db.Expired(now.Add(-store.PurgeAfter))
	if err != nil || len(ids) == 0 {
		return 0, err
	}
	return len(ids), h.Purge(ctx, ids)
}

// Purge removes conversations for good, with agentd's files of them (so
// they are not imported again from the event logs).
func (h *Hub) Purge(ctx context.Context, ids []string) error {
	_, err := h.purgeKeeping(ctx, ids)
	return err
}

// purgeKeeping is purge, returning the worktrees it kept: a purged
// conversation's worktree goes only when it is clean and merged
// (reclaim.go).
func (h *Hub) purgeKeeping(ctx context.Context, ids []string) ([]MemberWorktree, error) {
	h.dropSides(ctx, ids)
	kept := h.purgeWorktrees(ids)
	for _, id := range ids {
		if _, err := h.m.Session(id); err == nil {
			if err := h.m.Remove(ctx, id); err != nil {
				h.log.Warn("remove session files", "session", id, "err", err)
			}
		}
	}
	// What agentd said of them before they went (a last status) is
	// imported first, so no late write brings a purged row back.
	h.Flush()
	for _, id := range ids {
		h.forgetSession(id) // the Hub's memory of it
	}
	_, err := h.db.Purge(ids)
	return kept, err
}

// ---- operations ----

func (h *Hub) conversation(id string) (store.ConvRow, error) {
	h.Flush()
	if _, err := h.db.Session(id); errors.Is(err, store.ErrNotFound) {
		h.EnsureRow(id)
	}
	x, err := h.db.Conversation(id)
	if err != nil {
		return x, NotFound(fmt.Errorf("no conversation %s", id))
	}
	x.Status = shownStatus(store.Session{ID: x.ID, Kind: x.Kind, Status: x.Status}, h.Meta(id))
	return x, nil
}

// resolveProject takes a project id or a repository path (made a project).
func (h *Hub) resolveProject(p string) (store.Project, error) {
	p = strings.TrimSpace(p)
	if p == "" {
		return store.Project{}, BadRequest(errors.New("give a project (id or repository path)"))
	}
	if pr, err := h.db.ProjectByID(p); err == nil {
		return pr, nil
	}
	if filepath.IsAbs(p) {
		root := p
		if r, err := worktree.MainRoot(p); err == nil && r != "" {
			root = r
		}
		return h.db.ProjectFor(root)
	}
	return store.Project{}, NotFound(fmt.Errorf("no project %s", p))
}

// Detach makes a conversation (with what is below it) a tree of its own,
// in its project or in project.
func (h *Hub) Detach(id, project string) (store.ConvRow, error) {
	x, err := h.conversation(id)
	if err != nil {
		return x, err
	}
	if x.Team != "" {
		if t, err := h.db.Team(x.Team); err == nil && t.Lead == id {
			return x, BadRequest(fmt.Errorf("%s leads team %s: move the whole tree instead", id, x.Team))
		}
	}
	pid := ""
	if project != "" {
		p, err := h.resolveProject(project)
		if err != nil {
			return x, err
		}
		pid = p.ID
	}
	if err := h.db.Detach(id, pid); err != nil {
		return x, err
	}
	h.TeamEvent(x.Team, "detached", map[string]string{"session": id, "project": pid})
	return h.db.Conversation(id)
}

// Move moves a conversation's tree to another project; a conversation
// that is not a root is detached first.
func (h *Hub) Move(id, project string) (store.ConvRow, error) {
	x, err := h.conversation(id)
	if err != nil {
		return x, err
	}
	p, err := h.resolveProject(project)
	if err != nil {
		return x, err
	}
	if x.Parent != "" {
		return h.Detach(id, p.ID)
	}
	if x.Team != "" {
		// A team's tree: the team's task moves, and every member with it.
		if t, err := h.db.Team(x.Team); err == nil && t.Lead == id {
			members, _ := h.db.TeamSessions(x.Team)
			ids := []string{}
			for _, m := range members {
				ids = append(ids, m.ID)
			}
			if err := h.db.SetProject(ids, p.ID); err != nil {
				return x, err
			}
			return h.db.Conversation(id)
		}
		return h.Detach(id, p.ID)
	}
	sub, err := h.db.Subtree(id)
	if err != nil {
		return x, err
	}
	if err := h.db.SetProject(sub, p.ID); err != nil {
		return x, err
	}
	return h.db.Conversation(id)
}

// AttachTo hangs a conversation below parent (into its team and project).
func (h *Hub) AttachTo(id, parent string) (store.ConvRow, error) {
	if _, err := h.conversation(id); err != nil {
		return store.ConvRow{}, err
	}
	p, err := h.conversation(parent)
	if err != nil {
		return store.ConvRow{}, err
	}
	if err := h.db.AttachTo(id, parent); err != nil {
		return store.ConvRow{}, BadRequest(err)
	}
	h.TeamEvent(p.Team, "attached", map[string]string{"session": id, "parent": parent})
	return h.db.Conversation(id)
}

// ContinueRequest carries a conversation on with an agent: the same
// conversation, another agent or vendor (or the same one, when its
// session is gone, as for an imported conversation).
type ContinueRequest struct {
	Agent string `json:"agent"`
	Model string `json:"model,omitempty"`
	Mode  string `json:"mode,omitempty"`
	// How: "summary" (default; a cheap model writes a handoff note),
	// "full" (the conversation itself; for a live session of the same
	// agent its own session is loaded) or "history" (the conversation
	// itself, always as context in a new session: never the agent's own
	// session, which another sign-in may not be allowed to go on with).
	How  string `json:"how,omitempty"`
	Note string `json:"note,omitempty"` // first instruction
	// Dir is where the agent works; default the conversation's directory.
	Dir  string `json:"dir,omitempty"`
	Node string `json:"node,omitempty"`
	Name string `json:"name,omitempty"`
}

// Continue starts a new session that carries the conversation on. A
// conversation whose agentd session exists is handed off (Handoff); an
// imported or otherwise session-less one starts a new session with its
// history (copied into the new session's tree) and a handoff note or
// transcript as context.
func (h *Hub) Continue(ctx context.Context, id string, r ContinueRequest) (OpResult, error) {
	x, err := h.conversation(id)
	if err != nil {
		return OpResult{}, err
	}
	how := FirstNonEmpty(r.How, "summary")
	if how != "summary" && how != "full" && how != "history" {
		return OpResult{}, BadRequest(errors.New("how must be summary, full or history"))
	}
	if x.Imported == "" && r.Dir == "" {
		if _, err := h.m.Session(id); err == nil {
			return h.Handoff(ctx, id, HandoffRequest{Agent: r.Agent, Model: r.Model, Mode: r.Mode, How: how, Note: r.Note})
		}
	}
	src, err := h.db.Session(id)
	if err != nil {
		return OpResult{}, err
	}
	agent := FirstNonEmpty(r.Agent, src.Agent)
	if _, ok := FindAgent(h.m.Agents(), agent); !ok && agentd.IsLocalNode(r.Node) {
		return OpResult{}, BadRequest(fmt.Errorf("unknown agent %q (available: %s)", agent, h.AgentList()))
	}
	dir := FirstNonEmpty(r.Dir, src.Dir)
	if dir == "" {
		return OpResult{}, BadRequest(errors.New("the conversation has no directory: give dir"))
	}
	if agentd.IsLocalNode(r.Node) {
		if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
			return OpResult{}, BadRequest(fmt.Errorf("%s is not a directory here: give dir", dir))
		}
	}
	hist, err := h.db.History(id)
	if err != nil {
		return OpResult{}, err
	}
	prefix, mode, err := h.handoffContext(ctx, src, hist, how)
	if err != nil {
		return OpResult{}, err
	}
	prompt := r.Note
	if prompt == "" && prefix != "" {
		prompt = "Continue the work from where it was left off."
	}
	model := r.Model
	if model == "" && agent == src.Agent {
		model = src.Model
	}
	create := agentd.CreateRequest{Agent: agent, Dir: dir, Model: model, Mode: r.Mode, Node: FirstNonEmpty(r.Node, "local"),
		Title: FirstNonEmpty(src.Title, x.Title, "Continued conversation")}
	if meta, err := h.m.Session(id); err == nil {
		create.FollowMeta(meta) // as the session it continues did; else the agent's default
	}
	row, nm, err := h.Spawn(ctx, SpawnRequest{
		Create: create,
		Row: store.Session{Parent: src.ID, Role: src.Role, Name: FirstNonEmpty(NormName(r.Name), src.Name), Origin: "continue",
			NameSource: FirstNonEmpty(src.NameSource, store.NameSystem), TaskText: src.TaskText},
		Prefix:   prefix,
		Prompt:   prompt,
		CopyFrom: src.Head,
		Strip:    agent != src.Agent || src.Agent == "" || x.Imported != "",
	})
	if err != nil {
		return OpResult{}, err
	}
	if x.Project != "" {
		_ = h.db.SetProject([]string{row.ID}, x.Project)
	}
	return OpResult{Session: row.ID, Mode: mode, Worktree: nm.Worktree, Branch: nm.Branch}, nil
}

// subtreeOf is id and what is below it when tree, else just id.
func (h *Hub) subtreeOf(id string, tree bool) ([]string, error) {
	if !tree {
		return []string{id}, nil
	}
	return h.db.Subtree(id)
}

// Archive takes conversations off the board (still listed and found with
// status=archived) or brings them back.
func (h *Hub) Archive(id string, archived, tree bool) (store.ConvRow, error) {
	x, err := h.conversation(id)
	if err != nil {
		return x, err
	}
	ids, err := h.subtreeOf(id, tree)
	if err != nil {
		return x, err
	}
	if err := h.db.SetArchived(ids, archived); err != nil {
		return x, err
	}
	if archived {
		h.dropSides(context.Background(), ids)
	}
	kind := "archived"
	if !archived {
		kind = "unarchived"
	}
	h.TeamEvent(x.Team, kind, map[string]any{"session": id, "sessions": ids})
	return h.db.Conversation(id)
}

// Delete deletes a conversation and everything below it: its agents are
// stopped, and it is kept (status=deleted, restorable) for PurgeAfter,
// or purged now.
func (h *Hub) Delete(ctx context.Context, id string, now bool) (map[string]any, error) {
	x, err := h.conversation(id)
	if err != nil {
		return nil, err
	}
	ids, err := h.db.Subtree(id)
	if err != nil {
		return nil, err
	}
	for _, s := range ids {
		if meta, err := h.m.Session(s); err == nil && meta.Status != agentd.StatusStopped && meta.Status != agentd.StatusExited && meta.Status != agentd.StatusError {
			_ = h.m.Stop(ctx, s)
		}
		h.recs().stopTail(s)
	}
	h.dropSides(ctx, ids)
	if now {
		kept, err := h.purgeKeeping(ctx, ids)
		if err != nil {
			return nil, err
		}
		h.TeamEvent(x.Team, "deleted", map[string]any{"session": id, "sessions": ids, "purged": true})
		res := map[string]any{"deleted": ids, "purged": true}
		if len(kept) > 0 {
			res["kept_worktrees"] = kept // not clean or not merged: left for the person
		}
		return res, nil
	}
	if err := h.db.SoftDelete(ids); err != nil {
		return nil, err
	}
	h.TeamEvent(x.Team, "deleted", map[string]any{"session": id, "sessions": ids})
	return map[string]any{"deleted": ids, "purge_at": time.Now().UTC().Add(store.PurgeAfter)}, nil
}

// Restore undoes a soft delete of a conversation and what is below it.
func (h *Hub) Restore(id string) (store.ConvRow, error) {
	x, err := h.conversation(id)
	if err != nil {
		return x, err
	}
	ids, err := h.db.Subtree(id)
	if err != nil {
		return x, err
	}
	if err := h.db.Undelete(ids); err != nil {
		return x, err
	}
	return h.db.Conversation(id)
}

// ---- HTTP ----

func splitList(v string) []string {
	var out []string
	for _, s := range strings.Split(v, ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// parseDay reads an RFC 3339 time or a date (YYYY-MM-DD, local midnight).
func parseDay(v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, v); err == nil {
		return t, nil
	}
	return time.ParseInLocation("2006-01-02", v, time.Local)
}

// convFilter reads a ConvFilter from query parameters.
func convFilter(r *http.Request) (store.ConvFilter, error) {
	q := r.URL.Query()
	f := store.ConvFilter{Query: FirstNonEmpty(q.Get("q"), q.Get("query")), Projects: splitList(q.Get("project")),
		Agents: splitList(FirstNonEmpty(q.Get("agent"), q.Get("vendor"))), Devices: splitList(q.Get("device")),
		Models: splitList(q.Get("model")), Status: q.Get("status"), State: splitList(q.Get("state")), Kind: q.Get("kind"),
		Team: q.Get("team"), Imported: q.Get("imported"), Cursor: q.Get("cursor")}
	var err error
	if f.Since, err = parseDay(q.Get("since")); err != nil {
		return f, fmt.Errorf("since: %w", err)
	}
	if f.Until, err = parseDay(q.Get("until")); err != nil {
		return f, fmt.Errorf("until: %w", err)
	}
	if v := q.Get("limit"); v != "" {
		if f.Limit, err = strconv.Atoi(v); err != nil {
			return f, fmt.Errorf("limit: %w", err)
		}
	}
	return f, nil
}

func boolParam(v string, def bool) bool {
	switch strings.ToLower(v) {
	case "1", "true", "yes":
		return true
	case "0", "false", "no":
		return false
	}
	return def
}

// recordRoutes adds the conversation records API.
func (h *Hub) recordRoutes(mux *http.ServeMux) {
	h.recs()
	mux.HandleFunc("GET /v1/conversations", func(w http.ResponseWriter, r *http.Request) {
		f, err := convFilter(r)
		if err != nil {
			Reply(w, nil, BadRequest(err))
			return
		}
		h.Flush()
		f.Live, f.Absent = h.liveStatuses(), agentd.StatusExited
		pg, err := h.db.ListConversationsCtx(r.Context(), f) // a search the app replaced ends with its request
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			err = BadRequest(err)
		}
		Reply(w, pg, err)
	})
	mux.HandleFunc("GET /v1/conversations/hidden", func(w http.ResponseWriter, r *http.Request) {
		// The ids off the lists (archived or deleted), all of them, for the
		// workspace to leave out on every read.
		h.Flush()
		ids, err := h.db.Hidden()
		Reply(w, map[string]any{"ids": ids}, err)
	})
	mux.HandleFunc("GET /v1/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		x, err := h.conversation(id)
		if err != nil {
			Reply(w, nil, err)
			return
		}
		var msgs []store.Message
		if boolParam(r.URL.Query().Get("all"), false) {
			msgs, err = h.db.Messages(id)
		} else {
			msgs, err = h.db.History(id)
		}
		if msgs == nil {
			msgs = []store.Message{}
		}
		Reply(w, map[string]any{"conversation": x, "head": x.Head, "messages": msgs}, err)
	})
	type body struct {
		Project  string `json:"project"`
		Parent   string `json:"parent"`
		Archived *bool  `json:"archived"`
		Tree     *bool  `json:"tree"`
	}
	post := func(path string, fn func(r *http.Request, id string, b body) (any, error)) {
		mux.HandleFunc("POST /v1/conversations/{id}/"+path, func(w http.ResponseWriter, r *http.Request) {
			var b body
			if !Decode(w, r, &b) {
				return
			}
			v, err := fn(r, r.PathValue("id"), b)
			Reply(w, v, err)
		})
	}
	tree := func(b body) bool { return b.Tree == nil || *b.Tree }
	post("detach", func(r *http.Request, id string, b body) (any, error) { return h.Detach(id, b.Project) })
	post("move", func(r *http.Request, id string, b body) (any, error) { return h.Move(id, b.Project) })
	post("attach", func(r *http.Request, id string, b body) (any, error) {
		if b.Parent == "" {
			return nil, BadRequest(errors.New("give the parent conversation (to continue with an agent, use /continue)"))
		}
		return h.AttachTo(id, b.Parent)
	})
	post("archive", func(r *http.Request, id string, b body) (any, error) {
		return h.Archive(id, b.Archived == nil || *b.Archived, tree(b))
	})
	post("unarchive", func(r *http.Request, id string, b body) (any, error) { return h.Archive(id, false, tree(b)) })
	post("restore", func(r *http.Request, id string, b body) (any, error) { return h.Restore(id) })
	mux.HandleFunc("POST /v1/conversations/{id}/continue", func(w http.ResponseWriter, r *http.Request) {
		var req ContinueRequest
		if !Decode(w, r, &req) {
			return
		}
		v, err := h.Continue(context.WithoutCancel(r.Context()), r.PathValue("id"), req)
		Reply(w, v, err)
	})
	mux.HandleFunc("DELETE /v1/conversations/{id}", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.Delete(context.WithoutCancel(r.Context()), r.PathValue("id"), boolParam(r.URL.Query().Get("purge"), false))
		Reply(w, v, err)
	})
	mux.HandleFunc("GET /v1/conversations/{id}/export", h.serveExport)
	mux.HandleFunc("GET /v1/conversations/importable", func(w http.ResponseWriter, r *http.Request) {
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		list, err := h.Importable(splitList(r.URL.Query().Get("source")), boolParam(r.URL.Query().Get("refresh"), false), limit)
		Reply(w, list, err)
	})
	mux.HandleFunc("POST /v1/conversations/import", func(w http.ResponseWriter, r *http.Request) {
		var req ImportRequest
		if !Decode(w, r, &req) {
			return
		}
		p, err := h.Import(r.Context(), req)
		Reply(w, p, err)
	})
}

// jsonBody is v as indented JSON (exports).
func jsonBody(v any) []byte {
	b, _ := json.MarshalIndent(v, "", "  ")
	return b
}

// forgetSession drops what the Hub keeps in memory for a session removed
// for good (records.go purge).
func (h *Hub) forgetSession(id string) {
	h.mu.Lock()
	delete(h.state, id)
	delete(h.prefix, id)
	delete(h.caps, id)
	h.mu.Unlock()
	for _, fn := range h.hooks.forget {
		fn(id)
	}
	busSet.Delete(busKey{h, id})
	stepNow.Delete(busKey{h, id})
	_ = h.db.DeleteKV(mergeKey + id)
	_ = h.db.DeleteKV(recapKey + id)
	_ = h.db.DeleteKV(seenKey + id)
}
