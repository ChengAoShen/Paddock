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

// Conversation operations (docs/archive/CONCEPTS-愿景-2026-11.md §5). All of them rest on the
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
	At    time.Time `json:"at,omitzero"`
	Agent string    `json:"agent,omitempty"` // default the same agent
	Model string    `json:"model,omitempty"`
	Mode  string    `json:"mode,omitempty"`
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

func (h *Hub) source(id string) (store.Session, agentd.Meta, error) {
	meta, err := h.m.Session(id)
	if err != nil {
		return store.Session{}, meta, err
	}
	h.Flush()
	return h.ensureRow(id), meta, nil
}

// nextUser finds the user message that follows msg on the session's
// current branch (its checkpoint holds the files after msg's turn).
func (h *Hub) nextUser(session string, msg store.Message) (store.Message, bool) {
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
	src, meta, err := h.source(id)
	if err != nil {
		return OpResult{}, err
	}
	at := r.Message
	if at == "" && !r.At.IsZero() {
		at = h.messageAt(id, r.At)
	}
	if at == "" {
		at = src.Head
	}
	var history []store.Message
	var base string
	prompt := r.Prompt
	var forkedFrom string
	inRepo := h.inRepo(id, meta)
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
			if next, ok := h.nextUser(id, msg); ok {
				cpN = next.Checkpoint
			}
		}
		if inRepo {
			if cpN > 0 {
				cp, err := h.checkpoint(id, cpN)
				if err != nil {
					return OpResult{}, err
				}
				base = cp.Commit
			} else if cp, err := h.snapshot(src, "fork"); err == nil {
				base = cp.Commit
			}
		}
	}
	agent := firstNonEmpty(r.Agent, meta.Agent)
	model := r.Model
	if model == "" && agent == meta.Agent {
		model = meta.Model
	}
	dir := firstNonEmpty(meta.Repo, meta.Dir)
	var prefix, copyFrom string
	if len(history) > 0 {
		copyFrom = history[len(history)-1].ID
		prefix = "[Paddock handoff] This conversation is a branch of an earlier one (" + describe(src) + "). Its history up to the branch point, for context:\n\n" +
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
		name = h.uniqueName(team, firstNonEmpty(r.Name, src.Name+"-fork", "fork"))
		if normName(r.Name) != "" {
			nameSource = store.NameUser
		}
	}
	create := agentd.CreateRequest{Agent: agent, Dir: dir, Worktree: inRepo, Base: base, Model: model, Node: firstNonEmpty(meta.Node, "local"),
		Mode: forkMode(r.Mode, agent, meta), AutoApprove: meta.AutoApprove,
		Title: firstNonEmpty(meta.Title, src.Title) + " (fork)"}
	create.FollowMeta(meta) // the fork reaches its models as the session does
	row, nm, err := h.spawn(ctx, spawnReq{
		create: create,
		row: store.Session{Team: team, Parent: parent, Role: firstNonEmpty(r.Role, "fork"), Name: name, Origin: "fork", ForkedFrom: forkedFrom,
			NameSource: nameSource},
		prefix:   prefix,
		prompt:   prompt,
		copyFrom: copyFrom,
		strip:    agent != meta.Agent,
	})
	if err != nil {
		return OpResult{}, err
	}
	return OpResult{Session: row.ID, Branch: nm.Branch, Worktree: nm.Worktree, Head: forkedFrom}, nil
}

// checkpoint finds checkpoint n of a session, on the machine that runs it.
func (h *Hub) checkpoint(id string, n int) (worktree.Checkpoint, error) {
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

func describe(x store.Session) string {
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
		return OpResult{}, conflict(fmt.Errorf("%s is being handed off already", id))
	}
	defer handingOff.Delete(id)
	src, meta, err := h.source(id)
	if err != nil {
		return OpResult{}, err
	}
	if err := h.handedOff(src); err != nil {
		return OpResult{}, err
	}
	agent := firstNonEmpty(r.Agent, meta.Agent)
	how := firstNonEmpty(r.How, "full")
	if how != "full" && how != "summary" && how != "history" && how != "fresh" {
		return OpResult{}, fmt.Errorf("how must be full, summary, history or fresh")
	}
	h.mu.Lock()
	canLoad := h.caps[id]
	h.mu.Unlock()
	// It carries on in the old one's worktree, of the same repository: an
	// agent added from it gets a worktree beside it, not inside it.
	create := agentd.CreateRequest{Agent: agent, Dir: meta.Dir, Continues: id, Model: r.Model, Mode: firstNonEmpty(r.Mode, handoffMode(meta, agent)), Node: firstNonEmpty(meta.Node, "local"),
		AutoApprove: meta.AutoApprove, Title: firstNonEmpty(meta.Title, src.Title)}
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
	row, nm, err := h.spawn(ctx, spawnReq{
		create: create,
		// The new session takes the old one's place (its parent, role and
		// name), not a place under it: one current lead (F3).
		row: store.Session{Team: src.Team, Parent: src.Parent, Role: src.Role, Name: src.Name, Origin: "handoff", NameSource: src.NameSource,
			DelegatedBy: src.DelegatedBy, TaskText: src.TaskText},
		prefix:   prefix,
		prompt:   prompt,
		copyFrom: copyFrom,
		strip:    agent != meta.Agent,
	})
	if err != nil {
		return OpResult{}, err
	}
	h.succeed(src, row.ID)
	if src.Team != "" {
		h.teamEvent(src.Team, "handoff", map[string]string{"from": id, "to": row.ID, "mode": mode})
	}
	return OpResult{Session: row.ID, Mode: mode, Worktree: nm.Worktree, Branch: nm.Branch}, nil
}

// RoleHistory is a session's role once it was handed off: it stays, below
// the session that took its work over (its parent), as hand-off history;
// it is no lead nor teammate, and is not resumed, prompted or handed off
// again.
const RoleHistory = "history"

// handingOff holds the ids of the sessions being handed off.
var handingOff sync.Map

// handedOff refuses a session already handed off: its work goes on in the
// session that took it over.
func (h *Hub) handedOff(x store.Session) error {
	if x.Status != "handed_off" && x.Role != RoleHistory {
		return nil
	}
	to := h.successor(x)
	if to == "" {
		return conflict(fmt.Errorf("%s was handed off already", label(x)))
	}
	return conflict(fmt.Errorf("%s was handed off to %s already: continue there", label(x), to))
}

// successor is the session that took x's work over ("" when none is known):
// its parent once x is history, else (as hand-offs were recorded before
// 0.0.7) a child that began as its hand-off.
func (h *Hub) successor(x store.Session) string {
	if x.Role == RoleHistory && x.Parent != "" {
		return x.Parent
	}
	kids, _ := h.db.Children(x.ID)
	for _, k := range kids {
		if k.Origin == "handoff" {
			return k.ID
		}
	}
	return ""
}

// succeed records that session to took old's work over: old becomes
// hand-off history under to, its teammates (sessions of its team it
// delegated to, forked, split) move under to, and to is the team's lead
// if old was.
func (h *Hub) succeed(old store.Session, to string) {
	if kids, err := h.db.Children(old.ID); err == nil {
		for _, k := range kids {
			if k.ID == to || !movesWith(k, old) {
				continue // sub-agents and side threads belong to old's own conversation; history stays a chain
			}
			_, _ = h.db.UpdateSession(k.ID, func(x *store.Session) { x.Parent = to })
		}
	}
	_, _ = h.db.UpdateSession(old.ID, func(x *store.Session) {
		x.Status, x.Role, x.Parent = "handed_off", RoleHistory, to
	})
	if old.Team != "" {
		_, _ = h.db.UpdateTeam(old.Team, func(t *store.Team) {
			if t.Lead == old.ID {
				t.Lead = to
			}
		})
	}
}

func conflict(err error) error { return &httpError{http.StatusConflict, err} }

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
		return "[Paddock handoff] You are taking over work another agent (" + describe(src) + ") started in this working directory. Its handoff note:\n\n" + sum, "summary", nil
	}
	if len(hist) > 0 {
		prefix = "[Paddock handoff] You are taking over a conversation another agent (" + describe(src) + ") had in this working directory. The conversation so far:\n\n" +
			Transcript(hist, 80000) + "\n\n[End of handed-over conversation.]"
	}
	return prefix, "history", nil
}

// RewindRequest moves a session back to a message.
type RewindRequest struct {
	// Message to go back to. A user message is undone too (the files go
	// back to before its turn); an assistant message is kept (the files go
	// back to the end of its turn).
	Message string `json:"message"`
}

// Rewind restores the files to a point of the conversation and moves the
// session's tree pointer there; the undone branch stays in the tree. The
// agent is told to disregard the undone turns with its next prompt.
func (h *Hub) Rewind(ctx context.Context, id string, r RewindRequest) (OpResult, error) {
	src, meta, err := h.source(id)
	if err != nil {
		return OpResult{}, err
	}
	msg, err := h.db.Message(r.Message)
	if err != nil {
		return OpResult{}, err
	}
	if msg.Session != id {
		return OpResult{}, fmt.Errorf("message %s is not in session %s", r.Message, id)
	}
	head, cpN := msg.ID, 0
	var undone []store.Message
	if msg.Role == "user" {
		head, cpN = msg.Parent, msg.Checkpoint
		undone = append(undone, msg)
	} else if next, ok := h.nextUser(id, msg); ok {
		cpN = next.Checkpoint
	}
	hist, _ := h.db.History(id)
	after := false
	for _, m := range hist {
		if after && m.Role == "user" {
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
	if cpN > 0 && h.inRepo(id, meta) {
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
		lines = append(lines, "- "+firstLine(u.Text(), 120))
	}
	note := "[Paddock handoff] The person rewound this conversation: disregard the turns that followed these requests, which were undone"
	if out.Restored > 0 {
		note += " (the files are back to how they were before them)"
	}
	note += ":\n" + strings.Join(lines, "\n")
	h.addPrefix(id, note)
	h.teamEvent(src.Team, "rewind", map[string]any{"session": id, "head": head, "restored": out.Restored})
	what := "Rewound to the start"
	if len(lines) > 0 {
		what = "Rewound to before: " + firstLine(undone[0].Text(), 80)
	}
	h.m.Publish(id, agentd.EventNotice, map[string]string{"message": what})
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

// Merge checkpoints each session's files and hands the commits to a lead
// agent with instructions to compare and merge them into its branch.
func (h *Hub) Merge(ctx context.Context, r MergeRequest) (OpResult, error) {
	if len(r.Sessions) < 1 {
		return OpResult{}, errors.New("give the sessions to merge")
	}
	h.Flush()
	var b strings.Builder
	b.WriteString("[Paddock team] Merge the work of these branches into your current branch:\n")
	var team, dir, agent, node string
	for i, id := range r.Sessions {
		meta, err := h.m.Session(id)
		if err != nil {
			return OpResult{}, err
		}
		// The snapshots are commits in the repository of the sessions'
		// machine: the merge happens there.
		if i > 0 && meta.Node != node {
			return OpResult{}, fmt.Errorf("sessions %s and %s run on different machines (%s, %s); push their branches to a shared remote and merge there",
				r.Sessions[0], id, firstNonEmpty(node, "local"), firstNonEmpty(meta.Node, "local"))
		}
		node = meta.Node
		x := h.ensureRow(id)
		if !h.inRepo(id, meta) {
			return OpResult{}, fmt.Errorf("session %s is not in a git repository", id)
		}
		cp, err := h.snapshot(x, "merge")
		if err != nil {
			return OpResult{}, err
		}
		fmt.Fprintf(&b, "- %s (%s): commit %s", firstNonEmpty(x.Name, id), describe(x), cp.Commit)
		if meta.Branch != "" {
			fmt.Fprintf(&b, " — a snapshot of branch %s including uncommitted work", meta.Branch)
		}
		if x.ReportSummary != "" {
			fmt.Fprintf(&b, "\n  their report: %s", x.ReportSummary)
		}
		b.WriteString("\n")
		team = firstNonEmpty(team, x.Team)
		dir = firstNonEmpty(dir, meta.Repo, meta.Dir)
		agent = firstNonEmpty(agent, meta.Agent)
	}
	b.WriteString("Compare the changes (e.g. `git diff HEAD...<commit>`), merge them (`git merge --no-ff <commit>` or cherry-pick the parts you want), resolve conflicts sensibly and make sure it builds and the tests pass. If a conflict needs a human decision, ask \"you\" with the paddock send_message tool. Finish with report(status=\"done\", summary) describing what you merged.")
	if r.Note != "" {
		b.WriteString("\n\n" + r.Note)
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
				return OpResult{}, fmt.Errorf("session %s runs on %s, the sessions to merge on %s; their snapshots are not there", into, firstNonEmpty(im.Node, "local"), firstNonEmpty(node, "local"))
			}
			into = "" // the lead is elsewhere: a merger on the sessions' machine
		}
	}
	if into != "" {
		if err := h.m.Prompt(ctx, into, agentd.PromptRequest{Origin: agentd.OriginTeam, Text: b.String()}); err != nil {
			return OpResult{}, err
		}
		h.teamEvent(team, "merge", map[string]any{"into": into, "sessions": r.Sessions})
		return OpResult{Session: into}, nil
	}
	set := h.settings(team)
	create := agentd.CreateRequest{Agent: firstNonEmpty(r.Agent, agent), Dir: dir, Worktree: true, Model: r.Model, Node: firstNonEmpty(node, "local"),
		AutoApprove: set.AutoApprove, Title: "Merge " + strings.Join(r.Sessions, " + ")}
	set.route(&create)
	row, nm, err := h.spawn(ctx, spawnReq{
		create: create,
		row:    store.Session{Team: team, Role: "merger", Name: h.uniqueName(team, "merger"), Origin: "merge", NameSource: store.NameSystem},
		prompt: b.String(),
	})
	if err != nil {
		return OpResult{}, err
	}
	h.teamEvent(team, "merge", map[string]any{"into": row.ID, "sessions": r.Sessions})
	return OpResult{Session: row.ID, Branch: nm.Branch, Worktree: nm.Worktree}, nil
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
	return h.complete(ctx, h.model("cheap"), sys, "Write the handoff note for this conversation:\n\n"+Transcript(hist, 120000), nil)
}

// messageAt is session id's last message stored at or before t (a page's
// event time; a little later is allowed: the store lags the event).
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
