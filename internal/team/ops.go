package team

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/worktree"
)

// Conversation operations (CONCEPTS-愿景-2026-11 (git history) §5). All of them rest on the
// conversation tree in the store and agentd's file checkpoints. The
// checkpoints, worktrees and repository of a session on a node are on
// that node: everything that touches them goes through agentd, which
// forwards to the node's agentd, and new sessions start on the same
// machine.

// ForkRequest branches a session at a message.
type ForkRequest struct {
	// Message to fork at; default the session's head. Forking at a user
	// message re-asks it (history before it, files before its turn);
	// forking at an assistant message continues after it.
	Message string `json:"message,omitempty"`
	// At picks the message by time instead (a page shows events, not the
	// store's message ids): the last one stored at or before it.
	At time.Time `json:"at,omitzero"`
	// Start forks at the session's first message of the person's (its
	// task): the task again, from the files it started with. "Make N
	// more versions" makes its versions so, each in its own worktree.
	Start bool   `json:"start,omitempty"`
	Agent string `json:"agent,omitempty"` // default the same agent
	Model string `json:"model,omitempty"`
	Mode  string `json:"mode,omitempty"`
	// Prompt is the new branch's first instruction.
	Prompt string `json:"prompt,omitempty"`
	Name   string `json:"name,omitempty"`
	Role   string `json:"role,omitempty"`
	// note is more context for the new branch, after the history (a side
	// conversation it goes on from: ContinueSide).
	note string
}

// OpResult is what an operation started.
type OpResult struct {
	Session  string   `json:"session,omitempty"`
	Sessions []string `json:"sessions,omitempty"`
	Branch   string   `json:"branch,omitempty"`
	Worktree string   `json:"worktree,omitempty"`
	Head     string   `json:"head,omitempty"`
	Restored int      `json:"restored,omitempty"`
	Backup   int      `json:"backup,omitempty"`
	Mode     string   `json:"mode,omitempty"`
	Note     string   `json:"note,omitempty"`
}

func (h *Hub) Source(id string) (store.Session, agentd.Meta, error) {
	meta, err := h.m.Session(id)
	if err != nil {
		return store.Session{}, meta, err
	}
	h.Flush()
	return h.EnsureRow(id), meta, nil
}

// NextUser finds the user message that follows msg on the session's
// current branch (its checkpoint holds the files after msg's turn).
func (h *Hub) NextUser(session string, msg store.Message) (store.Message, bool) {
	hist, err := h.db.History(session)
	if err != nil {
		return store.Message{}, false
	}
	after := false
	for _, m := range hist {
		if after && m.Role == "user" {
			return m, true
		}
		if m.ID == msg.ID {
			after = true
		}
	}
	return store.Message{}, false
}

// Fork starts a new session from a point of another: the history up to
// the message (handed over as context), the files as they were there (a
// new worktree from that checkpoint), possibly another agent or model.
// forkMode is the mode a fork starts in: the one asked for, else the
// source's. Forked to another program, the source's permission mode
// (ask, edit…), not its program's own mode id: Codex's "read-only" (its
// ask mode) read as plan for Claude, which then refused every edit.
func forkMode(asked, agent string, src agentd.Meta) string {
	if asked != "" {
		return asked
	}
	if agent != src.Agent {
		return src.PermissionMode
	}
	return src.Mode
}

func (h *Hub) Fork(ctx context.Context, id string, r ForkRequest) (OpResult, error) {
	src, meta, err := h.Source(id)
	if err != nil {
		return OpResult{}, err
	}
	at := r.Message
	if at == "" && !r.At.IsZero() {
		at = h.messageAt(id, r.At)
	}
	if at == "" && r.Start {
		if at = h.firstUserMessage(id); at == "" {
			return OpResult{}, BadRequest(errors.New("it has no task to do again yet"))
		}
	}
	if at == "" {
		at = src.Head
	}
	var history []store.Message
	var base string
	prompt := r.Prompt
	var forkedFrom string
	inRepo := h.InRepo(id, meta)
	if at != "" {
		msg, err := h.db.Message(at)
		if err != nil {
			return OpResult{}, err
		}
		if msg.Session != id {
			return OpResult{}, fmt.Errorf("message %s is not in session %s", at, id)
		}
		forkedFrom = msg.ID
		cpN := 0
		if msg.Role == "user" {
			cpN = msg.Checkpoint
			if msg.Parent != "" {
				history, _ = h.db.Chain(msg.Parent)
			}
			if prompt == "" {
				prompt = msg.Text()
			}
		} else {
			history, _ = h.db.Chain(msg.ID)
			if next, ok := h.NextUser(id, msg); ok {
				cpN = next.Checkpoint
			}
		}
		if inRepo {
			if cpN > 0 {
				cp, err := h.Checkpoint(id, cpN)
				if err != nil {
					return OpResult{}, err
				}
				base = cp.Commit
			} else if cp, err := h.SnapshotNow(src, "fork"); err == nil {
				base = cp.Commit
			}
		}
	}
	agent := FirstNonEmpty(r.Agent, meta.Agent)
	model := r.Model
	if model == "" && agent == meta.Agent {
		model = meta.Model
	}
	dir := FirstNonEmpty(meta.Repo, meta.Dir)
	var prefix, copyFrom string
	if len(history) > 0 {
		copyFrom = history[len(history)-1].ID
		prefix = "[Paddock handoff] This conversation is a branch of an earlier one (" + Describe(src) + "). Its history up to the branch point, for context:\n\n" +
			Transcript(history, 60000) + "\n\n[End of earlier conversation. Your working directory holds the files as they were at that point.]"
	}
	if r.note != "" {
		prefix = strings.TrimSpace(prefix + "\n\n" + r.note)
	}
	if prompt == "" {
		prompt = "(This is a forked conversation. Acknowledge briefly and wait for the next instruction.)"
	}
	team, parent := src.Team, src.ID
	name, nameSource := "", store.NameSystem
	if team != "" {
		name = h.UniqueName(team, FirstNonEmpty(r.Name, src.Name+"-fork", "fork"))
		if NormName(r.Name) != "" {
			nameSource = store.NameUser
		}
	}
	create := agentd.CreateRequest{Agent: agent, Dir: dir, Worktree: inRepo, Base: base, Model: model, Node: FirstNonEmpty(meta.Node, "local"),
		Mode: forkMode(r.Mode, agent, meta), AutoApprove: meta.AutoApprove,
		Title: FirstNonEmpty(meta.Title, src.Title) + " (fork)"}
	create.FollowMeta(meta) // the fork reaches its models as the session does
	row, nm, err := h.Spawn(ctx, SpawnRequest{
		Create: create,
		Row: store.Session{Team: team, Parent: parent, Role: FirstNonEmpty(r.Role, "fork"), Name: name, Origin: "fork", ForkedFrom: forkedFrom,
			NameSource: nameSource},
		Prefix:   prefix,
		Prompt:   prompt,
		CopyFrom: copyFrom,
		Strip:    agent != meta.Agent,
	})
	if err != nil {
		return OpResult{}, err
	}
	return OpResult{Session: row.ID, Branch: nm.Branch, Worktree: nm.Worktree, Head: forkedFrom}, nil
}

// Checkpoint finds Checkpoint n of a session, on the machine that runs it.
func (h *Hub) Checkpoint(id string, n int) (worktree.Checkpoint, error) {
	list, err := h.m.Checkpoints(id)
	if err != nil {
		return worktree.Checkpoint{}, err
	}
	for _, cp := range list {
		if cp.N == n {
			return cp, nil
		}
	}
	return worktree.Checkpoint{}, fmt.Errorf("session %s has no checkpoint %d", id, n)
}

func Describe(x store.Session) string {
	s := x.Agent
	if x.Model != "" {
		s += " / " + x.Model
	}
	if x.Name != "" {
		s = x.Name + ", " + s
	}
	return s
}

// HandoffRequest moves a conversation to another agent or model.
type HandoffRequest struct {
	Agent string `json:"agent"`
	Model string `json:"model,omitempty"`
	Mode  string `json:"mode,omitempty"`
	// How: "full" (default; native session/load when it is the same
	// agent, else the history as context), "summary" (a cheap model
	// writes a handoff note through the gateway) or "history" (the
	// history as context in a new session, even of the same agent: a
	// copy, for a conversation its agent will not go on with, as Claude
	// Code's on another sign-in than the one it began on).
	How  string `json:"how,omitempty"`
	Note string `json:"note,omitempty"` // first instruction for the new agent
}

// Handoff stops the session and continues its work in a new session of
// another agent or model, in the same directory.
func (h *Hub) Handoff(ctx context.Context, id string, r HandoffRequest) (OpResult, error) {
	// One hand-off of a conversation at a time: a second one, started
	// while the first runs, would make a second successor (F4).
	if _, busy := handingOff.LoadOrStore(id, true); busy {
		return OpResult{}, Conflict(fmt.Errorf("%s is being handed off already", id))
	}
	defer handingOff.Delete(id)
	src, meta, err := h.Source(id)
	if err != nil {
		return OpResult{}, err
	}
	if err := h.handedOff(src); err != nil {
		return OpResult{}, err
	}
	agent := FirstNonEmpty(r.Agent, meta.Agent)
	how := FirstNonEmpty(r.How, "full")
	if how != "full" && how != "summary" && how != "history" && how != "fresh" {
		return OpResult{}, fmt.Errorf("how must be full, summary, history or fresh")
	}
	h.mu.Lock()
	canLoad := h.caps[id]
	h.mu.Unlock()
	// It carries on in the old one's worktree, of the same repository: an
	// agent added from it gets a worktree beside it, not inside it.
	create := agentd.CreateRequest{Agent: agent, Dir: meta.Dir, Continues: id, Model: r.Model, Mode: FirstNonEmpty(r.Mode, handoffMode(meta, agent)), Node: FirstNonEmpty(meta.Node, "local"),
		AutoApprove: meta.AutoApprove, Title: FirstNonEmpty(meta.Title, src.Title)}
	create.FollowMeta(meta)
	var prefix string
	prompt := r.Note
	mode := how
	if how == "fresh" {
		mode = "fresh"
	} else {
		hist, _ := h.db.History(id)
		if how == "full" && agent == meta.Agent && canLoad && meta.ACPSession != "" {
			create.LoadSession = meta.ACPSession
			mode = "load"
		} else if prefix, mode, err = h.handoffContext(ctx, src, hist, how); err != nil {
			return OpResult{}, err
		}
	}
	// No turn of its own: the handed-over context goes with the person's
	// next message (or the note), so a hand-off spends no request (F6).
	// The old agent must let go of the directory (and of its ACP session
	// when the new one loads it).
	if s, err := h.m.Session(id); err == nil && s.Status != agentd.StatusStopped && s.Status != agentd.StatusExited && s.Status != agentd.StatusError {
		_ = h.m.Stop(ctx, id)
	}
	copyFrom := ""
	if src.Head != "" {
		copyFrom = src.Head
	}
	row, nm, err := h.Spawn(ctx, SpawnRequest{
		Create: create,
		// The new session takes the old one's place (its parent, role and
		// name), not a place under it: one current lead (F3).
		Row: store.Session{Team: src.Team, Parent: src.Parent, Role: src.Role, Name: src.Name, Origin: "handoff", NameSource: src.NameSource,
			DelegatedBy: src.DelegatedBy, TaskText: src.TaskText},
		Prefix:   prefix,
		Prompt:   prompt,
		CopyFrom: copyFrom,
		Strip:    agent != meta.Agent,
	})
	if err != nil {
		return OpResult{}, err
	}
	h.succeed(src, row.ID)
	if src.Team != "" {
		h.TeamEvent(src.Team, "handoff", map[string]string{"from": id, "to": row.ID, "mode": mode})
	}
	return OpResult{Session: row.ID, Mode: mode, Worktree: nm.Worktree, Branch: nm.Branch}, nil
}

// RoleHistory is a session's role once it was handed off: it stays, below
// the session that took its work over (its parent), as hand-off history;
// it is no lead nor teammate, and is not resumed, prompted or handed off
// again.
const RoleHistory = store.RoleHistory

// handingOff holds the ids of the sessions being handed off.
var handingOff sync.Map

// handedOff refuses a session already handed off: its work goes on in the
// session that took it over.
func (h *Hub) handedOff(x store.Session) error {
	if x.Status != "handed_off" && x.Role != RoleHistory {
		return nil
	}
	to := h.Current(x.ID)
	if to == x.ID || to == "" {
		return Conflict(fmt.Errorf("%s was handed off already", Label(x)))
	}
	return Conflict(fmt.Errorf("%s was handed off to %s already: continue there", Label(x), to))
}

// Current is the conversation in the seat (位置) of session now: session
// itself unless it was handed off, else the one that took its work over
// (store.Seat). Everything that keeps an agent's id for good (who gave a
// task, a parent, a review rule, the Graph's rules) follows it here; ""
// for a session the store does not know.
func (h *Hub) Current(session string) string { return h.db.Current(session) }

// Above is the agent me works under now, in its team: the one in its
// seat's parent seat (else in its parent row's seat), "" when none.
func (h *Hub) Above(me store.Session) string {
	up := ""
	if st, err := h.db.SeatOf(me.ID); err == nil && st.Parent != "" {
		if p, err := h.db.Seat(st.Parent); err == nil {
			up = p.Current
		}
	}
	if up == "" && me.Parent != me.ID {
		up = h.Current(me.Parent)
	}
	if up == "" || up == me.ID {
		return ""
	}
	if p, err := h.db.Session(up); err != nil || p.Team != me.Team || me.Team == "" {
		return ""
	}
	return up
}

// succeed records that session to took old's work over: to sits in old's
// seat, old becomes hand-off history under to, its teammates (sessions of
// its team it delegated to, forked, split) move under to, and to is the
// team's lead if old was.
func (h *Hub) succeed(old store.Session, to string) {
	kids, _ := h.db.Children(old.ID)
	if err := h.db.Succeed(old.ID, to); err != nil {
		h.log.Warn("hand-off seat", "from", old.ID, "to", to, "err", err)
		_, _ = h.db.UpdateSession(old.ID, func(x *store.Session) {
			x.Status, x.Role, x.Parent = "handed_off", RoleHistory, to
		})
	}
	for _, k := range kids {
		if k.ID == to || !movesWith(k, old) {
			continue // sub-agents and side threads belong to old's own conversation; history stays a chain
		}
		_, _ = h.db.UpdateSession(k.ID, func(x *store.Session) { x.Parent = to })
	}
	if old.Team != "" {
		_, _ = h.db.UpdateTeam(old.Team, func(t *store.Team) {
			if t.Lead == old.ID {
				t.Lead = to
			}
		})
	}
}

func Conflict(err error) error { return &HTTPError{http.StatusConflict, err} }

// handoffMode is the mode a hand-off of meta's session to agent starts
// in: the same program keeps its own mode id, another gets Paddock's
// (ask, edit, plan, auto, bypass). Codex's ask is its read-only sandbox, which
// Claude Code took as plan.
func handoffMode(meta agentd.Meta, agent string) string {
	if agent != meta.Agent && meta.PermissionMode != "" {
		return meta.PermissionMode
	}
	return meta.Mode
}

// handoffContext is what a new agent is told before it takes over src's
// conversation hist: a handoff note a cheap model writes (how "summary"),
// or the conversation itself ("full"; mode "history").
func (h *Hub) handoffContext(ctx context.Context, src store.Session, hist []store.Message, how string) (prefix, mode string, err error) {
	if how == "summary" {
		sum, err := h.summarize(ctx, src, hist)
		if err != nil {
			return "", "", fmt.Errorf("summary handoff: %w", err)
		}
		return "[Paddock handoff] You are taking over work another agent (" + Describe(src) + ") started in this working directory. Its handoff note:\n\n" + sum, "summary", nil
	}
	if len(hist) > 0 {
		prefix = "[Paddock handoff] You are taking over a conversation another agent (" + Describe(src) + ") had in this working directory. The conversation so far:\n\n" +
			Transcript(hist, 80000) + "\n\n[End of handed-over conversation.]"
	}
	return prefix, "history", nil
}

// RewindRequest moves a session back to a message.
type RewindRequest struct {
	// Message to go back to. A user message is undone too (the files go
	// back to before its turn); an assistant message is kept (the files go
	// back to the end of its turn).
	Message string `json:"message,omitempty"`
	// Seq names the person's message by the event it came in (Item.Seq),
	// which is what a page knows; At is when it was sent, for a message
	// stored without its event. Neither ever stands for another message:
	// one no longer in the conversation is a conflict.
	Seq int64     `json:"seq,omitempty"`
	At  time.Time `json:"at,omitzero"`
}

// rewound finds the message to go back to among those of the conversation
// as it is now: what an earlier rewind undid is not.
func rewound(hist []store.Message, r RewindRequest) (store.Message, bool) {
	for _, m := range hist {
		if r.Message != "" && m.ID == r.Message || r.Message == "" && r.Seq > 0 && m.Role == "user" && m.SeqFrom == r.Seq {
			return m, true
		}
	}
	if r.Message == "" && !r.At.IsZero() {
		for _, m := range hist {
			if m.Role == "user" && m.SeqFrom == 0 && m.Created.Sub(r.At).Abs() < 500*time.Millisecond {
				return m, true
			}
		}
	}
	return store.Message{}, false
}

// Rewind restores the files to a point of the conversation and moves the
// session's tree pointer there; the undone branch stays in the tree. The
// agent is told to disregard the undone turns with its next prompt.
func (h *Hub) Rewind(ctx context.Context, id string, r RewindRequest) (OpResult, error) {
	h.rewinds.Lock() // the second of two finds what the first left
	defer h.rewinds.Unlock()
	src, meta, err := h.Source(id)
	if err != nil {
		return OpResult{}, err
	}
	hist, err := h.db.History(id)
	if err != nil {
		return OpResult{}, err
	}
	msg, ok := rewound(hist, r)
	if !ok {
		return OpResult{}, Conflict(errors.New("this message was already taken back"))
	}
	head, cpN := msg.ID, 0
	var undone []store.Message
	if msg.Role == "user" {
		head, cpN = msg.Parent, msg.Checkpoint
		undone = append(undone, msg)
	} else if next, ok := h.NextUser(id, msg); ok {
		cpN = next.Checkpoint
	}
	after, from := false, msg.SeqFrom
	for _, m := range hist {
		if after && m.Role == "user" {
			if len(undone) == 0 {
				from = m.SeqFrom
			}
			undone = append(undone, m)
		}
		if m.ID == msg.ID {
			after = true
		}
	}
	if len(undone) == 0 && msg.Role != "user" {
		return OpResult{Head: src.Head, Note: "nothing after this message to rewind"}, nil
	}
	out := OpResult{Head: head}
	if cpN > 0 && h.InRepo(id, meta) {
		backup, err := h.m.Restore(id, cpN)
		if err != nil {
			return OpResult{}, err
		}
		out.Restored, out.Backup = cpN, backup.N
	} else {
		out.Note = "no checkpoint for that point; files unchanged"
	}
	if err := h.db.SetHead(id, head); err != nil {
		return OpResult{}, err
	}
	var lines []string
	for _, u := range undone {
		lines = append(lines, "- "+FirstLine(u.Text(), 120))
	}
	note := "[Paddock handoff] The person rewound this conversation: disregard the turns that followed these requests, which were undone"
	if out.Restored > 0 {
		note += " (the files are back to how they were before them)"
	}
	note += ":\n" + strings.Join(lines, "\n")
	h.AddPrefix(id, note)
	h.TeamEvent(src.Team, "rewind", map[string]any{"session": id, "head": head, "restored": out.Restored})
	what := "Rewound to the start"
	if len(lines) > 0 {
		what = "Rewound to before: " + FirstLine(undone[0].Text(), 80)
	}
	// The pages take the undone messages away by it (convfold).
	h.m.Publish(id, agentd.EventNotice, map[string]any{"message": what, "rewind": map[string]any{"seq": from, "restored": out.Restored}})
	return out, nil
}

// MergeRequest asks a lead agent to merge sessions' work.
type MergeRequest struct {
	Sessions []string `json:"sessions"`
	// Into is the session that does the merge (on its branch); default
	// the team's lead, else a new session of Agent on a new worktree.
	Into  string `json:"into,omitempty"`
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
	Note  string `json:"note,omitempty"`
}

// Merge merges each session's branch into a target's (mergeInto): Into,
// else the team's lead, else a merger started on a new worktree. What
// Paddock cannot merge (a conflict, no worktree of Paddock's, another
// repository) is checkpointed and handed to the target to resolve; the
// target is told what was merged either way.
func (h *Hub) Merge(ctx context.Context, r MergeRequest) (OpResult, error) {
	if len(r.Sessions) < 1 {
		return OpResult{}, errors.New("give the sessions to merge")
	}
	h.Flush()
	var team, dir, agent, node string
	rows := make([]store.Session, len(r.Sessions))
	metas := make([]agentd.Meta, len(r.Sessions))
	for i, id := range r.Sessions {
		meta, err := h.m.Session(id)
		if err != nil {
			return OpResult{}, err
		}
		// The snapshots are commits in the repository of the sessions'
		// machine: the merge happens there.
		if i > 0 && meta.Node != node {
			return OpResult{}, fmt.Errorf("sessions %s and %s run on different machines (%s, %s); push their branches to a shared remote and merge there",
				r.Sessions[0], id, FirstNonEmpty(node, "local"), FirstNonEmpty(meta.Node, "local"))
		}
		node = meta.Node
		x := h.EnsureRow(id)
		if !h.InRepo(id, meta) {
			return OpResult{}, fmt.Errorf("session %s is not in a git repository", id)
		}
		rows[i], metas[i] = x, meta
		team = FirstNonEmpty(team, x.Team)
		dir = FirstNonEmpty(dir, meta.Repo, meta.Dir)
		agent = FirstNonEmpty(agent, meta.Agent)
	}
	into := r.Into
	if into == "" && team != "" {
		if t, err := h.db.Team(team); err == nil {
			into = t.Lead
			for _, id := range r.Sessions {
				if id == into {
					into = "" // a session does not merge itself into itself
				}
			}
		}
	}
	if into != "" {
		if im, err := h.m.Session(into); err == nil && im.Node != node {
			if r.Into != "" {
				return OpResult{}, fmt.Errorf("session %s runs on %s, the sessions to merge on %s; their snapshots are not there", into, FirstNonEmpty(im.Node, "local"), FirstNonEmpty(node, "local"))
			}
			into = "" // the lead is elsewhere: a merger on the sessions' machine
		}
	}
	out := OpResult{Session: into}
	if into == "" {
		set := h.Settings(team)
		// The merger works in the lead's own mode (a team has none).
		mode := agentd.ModeAsk
		if t, err := h.db.Team(team); err == nil && t.Lead != "" {
			mode = h.ceilingFor(store.Session{ID: t.Lead})
		}
		create := agentd.CreateRequest{Agent: FirstNonEmpty(r.Agent, agent), Dir: dir, Worktree: true, Model: r.Model, Node: FirstNonEmpty(node, "local"),
			Mode: mode, Title: "Merge " + strings.Join(r.Sessions, " + ")}
		set.route(&create)
		row, nm, err := h.Spawn(ctx, SpawnRequest{
			Create: create,
			Row:    store.Session{Team: team, Role: "merger", Name: h.UniqueName(team, "merger"), Origin: "merge", NameSource: store.NameSystem},
		})
		if err != nil {
			return OpResult{}, err
		}
		into = row.ID
		out = OpResult{Session: row.ID, Branch: nm.Branch, Worktree: nm.Worktree}
	}
	target, _ := h.db.Session(into)
	tm, _ := h.m.Session(into)
	var merged []string
	var b strings.Builder
	left := 0
	for i, x := range rows {
		name := FirstNonEmpty(x.Name, x.ID)
		rec, err := h.mergeInto(mergeReq{From: x, FromMeta: metas[i], Into: target, IntoMeta: tm, Commit: !busy(metas[i]),
			Msg: fmt.Sprintf("Merge %s's branch %s (by Paddock)", name, metas[i].Branch)})
		if err == nil && (rec == nil || rec.State == MergeMerged) {
			if rec != nil {
				merged = append(merged, fmt.Sprintf("%s's branch %s", name, rec.Branch))
			}
			continue
		}
		why := ""
		if err != nil {
			why = err.Error()
		} else {
			why = rec.Reason
		}
		cp, err := h.SnapshotNow(x, "merge")
		if err != nil {
			return OpResult{}, err
		}
		if left == 0 {
			b.WriteString("Paddock could not merge these into your branch; resolve them:\n")
		}
		left++
		fmt.Fprintf(&b, "- %s (%s): commit %s", name, Describe(x), cp.Commit)
		if metas[i].Branch != "" {
			fmt.Fprintf(&b, " — a snapshot of branch %s including uncommitted work", metas[i].Branch)
		}
		fmt.Fprintf(&b, " (%s)", why)
		if x.ReportSummary != "" {
			fmt.Fprintf(&b, "\n  their report: %s", x.ReportSummary)
		}
		b.WriteString("\n")
	}
	var text strings.Builder
	text.WriteString("[Paddock team] Merging work into your current branch.\n")
	if len(merged) > 0 {
		text.WriteString("Paddock merged " + strings.Join(merged, ", ") + " into your branch.\n")
	}
	text.WriteString(b.String())
	if left > 0 {
		text.WriteString("Bring in each commit (`git merge --no-ff <commit>`), resolve the conflicts sensibly and make sure it builds and the tests pass. If a conflict needs a human decision, ask \"you\" with the paddock send_message tool. ")
	} else {
		text.WriteString("Make sure it builds and the tests pass. ")
	}
	text.WriteString("Finish with report(status=\"done\", summary) describing what was merged.")
	if r.Note != "" {
		text.WriteString("\n\n" + r.Note)
	}
	if err := h.m.Prompt(ctx, into, agentd.PromptRequest{Origin: agentd.OriginTeam, Text: text.String()}); err != nil {
		return OpResult{}, err
	}
	h.TeamEvent(team, "merge", map[string]any{"into": into, "sessions": r.Sessions})
	return out, nil
}

// Transcript renders history as plain text another agent can read:
// vendor-bound reasoning stripped, tool calls summarized, oldest turns
// dropped first when it is longer than max characters.
func Transcript(msgs []store.Message, max int) string {
	var parts []string
	for _, m := range msgs {
		var b strings.Builder
		who := "User"
		if m.Role == "assistant" {
			who = "Assistant"
			if m.Agent != "" {
				who += " (" + m.Agent
				if m.Model != "" {
					who += " / " + m.Model
				}
				who += ")"
			}
		}
		fmt.Fprintf(&b, "### %s\n", who)
		for _, c := range store.StripVendor(m.Content) {
			switch c.Type {
			case "text":
				b.WriteString(strings.TrimSpace(c.Text) + "\n")
			case "thinking":
				// Readable reasoning stays out of the transcript: it is long
				// and the receiving model does its own.
			case "tool_use":
				fmt.Fprintf(&b, "[tool: %s", c.Name)
				if c.Status != "" {
					b.WriteString(" — " + c.Status)
				}
				if len(c.Paths) > 0 {
					b.WriteString(" — " + strings.Join(c.Paths, ", "))
				}
				b.WriteString("]\n")
			case "tool_result":
				if t := strings.TrimSpace(c.Content); t != "" {
					if len(t) > 1500 {
						t = t[:1500] + "…"
					}
					fmt.Fprintf(&b, "[result: %s]\n", t)
				}
			case "image":
				b.WriteString("[image]\n")
			case "resource":
				fmt.Fprintf(&b, "[file: %s]\n", c.Name)
			}
		}
		parts = append(parts, b.String())
	}
	out := strings.Join(parts, "\n")
	for len(out) > max && len(parts) > 1 {
		parts = parts[1:]
		out = "[…earlier turns omitted…]\n\n" + strings.Join(parts, "\n")
	}
	if len(out) > max {
		out = "…" + out[len(out)-max:]
	}
	return out
}

func (h *Hub) summarize(ctx context.Context, src store.Session, hist []store.Message) (string, error) {
	if len(hist) == 0 {
		return "", errors.New("no conversation to summarize")
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	sys := "You write handoff notes between AI coding agents. Be concrete and brief. Sections: Goal; Done so far; Not done yet / next steps; Files changed; Open questions. Do not invent anything that is not in the conversation."
	return h.Complete(ctx, h.Model("cheap"), sys, "Write the handoff note for this conversation:\n\n"+Transcript(hist, 120000), nil)
}

// messageAt is session id's last message stored at or before t (a page's
// event time; a little later is allowed: the store lags the event).
// firstUserMessage is the id of a session's first message from the
// person (or its delegator): its task. "" when it has none.
func (h *Hub) firstUserMessage(id string) string {
	hist, err := h.db.History(id)
	if err != nil {
		return ""
	}
	for _, m := range hist {
		if m.Role == "user" {
			return m.ID
		}
	}
	return ""
}

func (h *Hub) messageAt(id string, t time.Time) string {
	hist, err := h.db.History(id)
	if err != nil {
		return ""
	}
	at := ""
	for _, m := range hist {
		if m.Created.After(t.Add(500 * time.Millisecond)) {
			break
		}
		at = m.ID
	}
	return at
}
