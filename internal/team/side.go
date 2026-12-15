package team

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/store"
)

// Side questions ("btw"): the person asks about the work a session is
// doing without disturbing it. The question goes to the session's side
// thread, a session of its own of the same agent and model that:
//
//   - starts with the main conversation as context (like a fork's
//     history), capped, and is told what the main one did since before
//     each later question (a short note, not the whole again);
//   - works in the main session's directory, in read-only planning mode,
//     and every request of it is answered by Paddock (agentd's
//     decideGranted, the side row of its Grants): what only reads goes ahead, the rest is refused, no one
//     is asked;
//   - is in no list (agentd leaves it out of GET /v1/sessions, the store
//     keeps it as kind "side"), has no team and no team tools, so it
//     neither notifies nor counts as running; its usage is recorded;
//   - ends with Clear, when its parent is archived or deleted, or after a
//     day without a question; Continue turns it into a fork of the main
//     conversation that has the side conversation too.
//
// The parent's side thread is remembered in the store's kv table
// (side/<parent>), with the last of the parent's messages it has been told
// of.

const (
	sideKey = "side/"
	// SideIdle is how long a side thread is kept without a question.
	SideIdle = 24 * time.Hour
	// How much of the main conversation a side thread is given: at its
	// start, and as the note of what is new before a later question.
	sideContext = 60000
	sideSince   = 12000
)

// sideRec is what the kv table keeps of a parent's side thread.
type sideRec struct {
	Session   string `json:"session"`
	Mark      string `json:"mark,omitempty"` // the parent's last stored message it has been told of
	Questions int    `json:"questions"`
	Truncated bool   `json:"truncated,omitempty"`
}

// SideRequest is a side question (POST /v1/sessions/{id}/side).
type SideRequest struct {
	Text   string              `json:"text"`
	Images []agentd.ImageInput `json:"images,omitempty"`
	// Files are files of the main session's directory (relative paths).
	Files []string `json:"files,omitempty"`
	// Agent and Model start a new side thread with another agent or model
	// than the main session's (default the same).
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
}

// SideThread is a session's side thread. Its conversation is the events of
// Session (GET /v1/sessions/{session}/events).
type SideThread struct {
	Session string `json:"session"`
	Parent  string `json:"parent"`
	Agent   string `json:"agent"`
	Model   string `json:"model,omitempty"`
	Status  string `json:"status"`
	// State is agents.StateOf of the side thread (internal/agents).
	State     agents.State `json:"state"`
	Questions int          `json:"questions"`
	// Truncated: the main conversation was longer than a side thread is
	// given; it started with its latest part.
	Truncated bool      `json:"truncated,omitempty"`
	Created   time.Time `json:"created"`
	Updated   time.Time `json:"updated"`
}

var errNoSide = errors.New("no side thread")

func (h *Hub) sideRec(parent string) (sideRec, bool) {
	v, err := h.db.GetKV(sideKey + parent)
	if err != nil {
		return sideRec{}, false
	}
	var r sideRec
	if json.Unmarshal([]byte(v), &r) != nil || r.Session == "" {
		return sideRec{}, false
	}
	return r, true
}

func (h *Hub) putSideRec(parent string, r sideRec) error {
	b, _ := json.Marshal(r)
	return h.db.PutKV(sideKey+parent, string(b))
}

// Side is the session's side thread; errNoSide (404) when it has none.
func (h *Hub) Side(parent string) (SideThread, error) {
	r, ok := h.sideRec(parent)
	if !ok {
		return SideThread{}, NotFound(errNoSide)
	}
	meta, err := h.m.Session(r.Session)
	if err != nil {
		_ = h.db.DeleteKV(sideKey + parent) // gone from under us
		return SideThread{}, NotFound(errNoSide)
	}
	return sideThread(parent, r, meta), nil
}

func sideThread(parent string, r sideRec, meta agentd.Meta) SideThread {
	return SideThread{Session: meta.ID, Parent: parent, Agent: meta.Agent, Model: meta.Model, Status: meta.Status,
		Questions: r.Questions, Truncated: r.Truncated, Created: meta.Created, Updated: meta.Updated,
		State: agents.StateOf(signals(store.Session{ID: meta.ID, Kind: store.KindSide}, &meta, 0))}
}

// AskSide asks the session's side thread a question, starting the thread
// when there is none (or it is gone). The main session is not touched.
func (h *Hub) AskSide(ctx context.Context, parent string, req SideRequest) (SideThread, error) {
	if strings.TrimSpace(req.Text) == "" && len(req.Images) == 0 {
		return SideThread{}, BadRequest(errors.New("ask a question"))
	}
	h.sideMu.Lock()
	defer h.sideMu.Unlock()
	src, meta, err := h.Source(parent)
	if err != nil {
		return SideThread{}, NotFound(err)
	}
	if meta.SideOf != "" {
		return SideThread{}, BadRequest(errors.New("a side thread has no side thread of its own"))
	}
	prompt := agentd.PromptRequest{Text: req.Text, Images: req.Images, Files: req.Files}
	hist, working := h.MainSoFar(parent)
	if r, ok := h.sideRec(parent); ok {
		sm, err := h.m.Session(r.Session)
		if err == nil && !agents.ProcessAlive(sm.Status) {
			sm, err = h.m.Resume(ctx, r.Session)
		}
		if err == nil {
			if note, mark := sinceNote(hist, r.Mark, working); note != "" {
				h.AddPrefix(r.Session, note)
				r.Mark = mark
			}
			if err := h.m.Prompt(ctx, r.Session, prompt); err != nil {
				return SideThread{}, err
			}
			r.Questions++
			if err := h.putSideRec(parent, r); err != nil {
				return SideThread{}, err
			}
			return sideThread(parent, r, sm), nil
		}
		h.dropSide(ctx, parent) // it cannot go on: a new one
	}
	agent := FirstNonEmpty(req.Agent, meta.Agent)
	model := req.Model
	if model == "" && agent == meta.Agent {
		model = meta.Model
	}
	prefix, truncated := sidePreface(src, meta, hist, working)
	title := FirstNonEmpty(meta.Title, src.Title)
	_, nm, err := h.Spawn(ctx, SpawnRequest{
		Create: agentd.CreateRequest{Agent: agent, Dir: meta.Dir, Model: model, Node: FirstNonEmpty(meta.Node, "local"),
			Mode: agentd.ModePlan, Direct: !meta.Gateway, Pool: meta.Gateway && meta.Only == "", Only: meta.Only, Title: strings.TrimSpace("Side question · " + title), SideOf: parent},
		Row:    store.Session{Role: "side", Origin: "side"},
		Prefix: prefix,
	})
	if err != nil {
		return SideThread{}, err
	}
	r := sideRec{Session: nm.ID, Mark: lastStored(hist), Questions: 1, Truncated: truncated}
	if err := h.putSideRec(parent, r); err != nil {
		return SideThread{}, err
	}
	if err := h.m.Prompt(ctx, nm.ID, prompt); err != nil {
		return SideThread{}, err
	}
	if m, err := h.m.Session(nm.ID); err == nil {
		nm = m
	}
	return sideThread(parent, r, nm), nil
}

// MainSoFar is the main conversation: what the store has, and the turn
// the agent is in the middle of (working), which it has not yet.
func (h *Hub) MainSoFar(id string) (hist []store.Message, working bool) {
	hist, _ = h.db.History(id)
	h.hold.Lock() // the importer is not inside an event
	h.mu.Lock()
	st := h.state[id]
	h.mu.Unlock()
	if st != nil && st.cur != nil {
		cur := *st.cur
		cur.Content = slices.Clone(cur.Content)
		hist, working = append(hist, cur), true
	}
	h.hold.Unlock()
	return hist, working
}

// lastStored is the id of the last stored message of hist (the turn in
// progress has none yet).
func lastStored(hist []store.Message) string {
	for i := len(hist) - 1; i >= 0; i-- {
		if hist[i].ID != "" {
			return hist[i].ID
		}
	}
	return ""
}

// sidePreface is what a new side thread is told before its first
// question, and whether the main conversation had to be cut for it.
func sidePreface(src store.Session, meta agentd.Meta, hist []store.Message, working bool) (string, bool) {
	var b strings.Builder
	fmt.Fprintf(&b, "[Paddock handoff] The person is asking you a side question about work in progress in another conversation (%s, working in %s). "+
		"You are not that conversation's agent and it keeps working without you: only answer the question. "+
		"Do not change anything: no edits, and no commands that write, install, commit, push or otherwise change files, the repository or the system. "+
		"You may read files and run read-only commands in the working directory, which is that conversation's; anything else is refused. "+
		"Answer briefly and to the point.", Describe(src), meta.Dir)
	truncated := false
	if len(hist) > 0 {
		full := Transcript(hist, 1<<30)
		t := full
		if len(full) > sideContext {
			t, truncated = Transcript(hist, sideContext), true
		}
		b.WriteString("\n\nThe conversation so far")
		if truncated {
			b.WriteString(" (it is long: only its latest part is here)")
		}
		b.WriteString(":\n\n" + t + "\n\n[End of the conversation.")
		if working {
			b.WriteString(" Its agent is still in the middle of the last turn shown.")
		}
		b.WriteString("]")
	} else {
		b.WriteString("\n\nThat conversation has no messages yet.")
	}
	return b.String(), truncated
}

// sinceNote is what is new in the main conversation after its message
// mark ("" when nothing is), and the new mark.
func sinceNote(hist []store.Message, mark string, working bool) (string, string) {
	i := -1
	for j, m := range hist {
		if m.ID != "" && m.ID == mark {
			i = j
		}
	}
	var fresh []store.Message
	lead := "Since your last answer, the main conversation went on"
	switch {
	case mark == "" || i >= 0:
		fresh = hist[i+1:]
	default:
		// The mark is not on the current branch: the person rewound or
		// moved the conversation. Its latest part, as it is now.
		fresh, lead = hist, "The main conversation changed since your last answer (it was rewound); as it is now"
	}
	if len(fresh) == 0 {
		return "", mark
	}
	note := "[Paddock handoff] " + lead + ":\n\n" + Transcript(fresh, sideSince) + "\n\n[End of what is new."
	if working {
		note += " Its agent is still in the middle of the last turn shown."
	}
	return note + "]", lastStored(hist)
}

// EndSide ends the session's side thread for good (Clear).
func (h *Hub) EndSide(ctx context.Context, parent string) error {
	h.sideMu.Lock()
	defer h.sideMu.Unlock()
	if _, ok := h.sideRec(parent); !ok {
		return NotFound(errNoSide)
	}
	h.dropSide(ctx, parent)
	return nil
}

// dropSide stops and removes the parent's side thread, if it has one.
func (h *Hub) dropSide(ctx context.Context, parent string) {
	r, ok := h.sideRec(parent)
	if !ok {
		return
	}
	_ = h.db.DeleteKV(sideKey + parent)
	if meta, err := h.m.Session(r.Session); err == nil && agents.ProcessAlive(meta.Status) {
		_ = h.m.Stop(ctx, r.Session)
	}
	h.Flush()
	if err := h.Purge(ctx, []string{r.Session}); err != nil {
		h.log.Warn("remove side thread", "session", r.Session, "err", err)
	}
}

// dropSides ends the side threads of sessions (archived, deleted).
func (h *Hub) dropSides(ctx context.Context, ids []string) {
	for _, id := range ids {
		if _, ok := h.sideRec(id); ok {
			h.dropSide(ctx, id)
		}
	}
}

// ContinueSide turns the side thread into a conversation of its own: a
// fork of the main conversation at its end (a new worktree, by the fork's
// rules) that has the side conversation too. The side thread ends.
func (h *Hub) ContinueSide(ctx context.Context, parent string) (OpResult, error) {
	h.sideMu.Lock()
	defer h.sideMu.Unlock()
	r, ok := h.sideRec(parent)
	if !ok {
		return OpResult{}, NotFound(errNoSide)
	}
	h.Flush()
	side, _ := h.db.History(r.Session)
	note := ""
	if len(side) > 0 {
		note = "[Paddock handoff] The person also asked about this work in a side conversation, which this conversation goes on from:\n\n" +
			Transcript(side, sideContext/2) + "\n\n[End of the side conversation.]"
	}
	res, err := h.Fork(ctx, parent, ForkRequest{Name: "side", note: note,
		Prompt: "(This conversation goes on from the side conversation above. Acknowledge briefly and wait for the next instruction.)"})
	if err != nil {
		return res, err
	}
	h.dropSide(ctx, parent)
	return res, nil
}

// ReapSides ends the side threads no question has been asked of for
// SideIdle (and forgets those that are gone); it reports how many ended.
func (h *Hub) ReapSides(ctx context.Context, now time.Time) int {
	h.sideMu.Lock()
	defer h.sideMu.Unlock()
	list, err := h.db.KVPrefix(sideKey)
	if err != nil {
		return 0
	}
	n := 0
	for _, kv := range list {
		parent := strings.TrimPrefix(kv[0], sideKey)
		var r sideRec
		_ = json.Unmarshal([]byte(kv[1]), &r)
		meta, err := h.m.Session(r.Session)
		if err != nil {
			_ = h.db.DeleteKV(kv[0])
			continue
		}
		if meta.Status == agentd.StatusRunning || meta.Status == agentd.StatusWaiting || now.Sub(meta.Updated) < SideIdle {
			continue
		}
		h.dropSide(ctx, parent)
		n++
	}
	return n
}

// reapSides runs ReapSides regularly until the Hub closes.
func (h *Hub) reapSides() {
	defer close(h.reaped)
	t := time.NewTicker(15 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case now := <-t.C:
			h.ReapSides(h.ctx, now)
		}
	}
}

// sideRoutes are the side thread's endpoints:
//
//	GET    /v1/sessions/{id}/side            SideThread (404 when there is none)
//	POST   /v1/sessions/{id}/side            SideRequest: ask (starts or continues it)
//	DELETE /v1/sessions/{id}/side            end it
//	POST   /v1/sessions/{id}/side/continue   make it a conversation of its own (OpResult)
func (h *Hub) sideRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/sessions/{id}/side", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.Side(r.PathValue("id"))
		Reply(w, v, err)
	})
	mux.HandleFunc("POST /v1/sessions/{id}/side", func(w http.ResponseWriter, r *http.Request) {
		var req SideRequest
		if !Decode(w, r, &req) {
			return
		}
		v, err := h.AskSide(context.WithoutCancel(r.Context()), r.PathValue("id"), req)
		Reply(w, v, err)
	})
	mux.HandleFunc("DELETE /v1/sessions/{id}/side", func(w http.ResponseWriter, r *http.Request) {
		Reply(w, map[string]bool{"ok": true}, h.EndSide(context.WithoutCancel(r.Context()), r.PathValue("id")))
	})
	mux.HandleFunc("POST /v1/sessions/{id}/side/continue", func(w http.ResponseWriter, r *http.Request) {
		v, err := h.ContinueSide(context.WithoutCancel(r.Context()), r.PathValue("id"))
		Reply(w, v, err)
	})
}
