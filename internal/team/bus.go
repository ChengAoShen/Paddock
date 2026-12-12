package team

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// Call runs a `paddock` MCP tool for session.
func (h *Hub) Call(ctx context.Context, session, tool string, args json.RawMessage) (mcpbus.Result, error) {
	me := h.ensureRow(session)
	if me.Kind == store.KindSecretary {
		return h.sec.secretaryCall(ctx, me, tool, args)
	}
	if me.Kind != store.KindAgent {
		return mcpbus.Result{}, fmt.Errorf("no agent session %s", session)
	}
	var a struct {
		To          string          `json:"to"`
		Text        string          `json:"text"`
		Attachments []string        `json:"attachments"`
		All         bool            `json:"all"`
		Timeout     int             `json:"timeout_seconds"`
		From        string          `json:"from"`
		Task        string          `json:"task"`
		Agent       string          `json:"agent"`
		Model       string          `json:"model"`
		Device      string          `json:"device"`
		Dir         string          `json:"dir"`
		Name        string          `json:"name"`
		Role        string          `json:"role"`
		Question    string          `json:"question"`
		Context     string          `json:"context"`
		Image       string          `json:"image"`
		Status      string          `json:"status"`
		Summary     string          `json:"summary"`
		Path        string          `json:"path"`
		Snippet     string          `json:"snippet"`
		Note        string          `json:"note"`
		URL         string          `json:"url"`
		Title       string          `json:"title"`
		Query       string          `json:"query"`
		Count       int             `json:"count"`
		MaxChars    int             `json:"max_chars"`
		Prompt      string          `json:"prompt"`
		Size        string          `json:"size"`
		Mode        string          `json:"mode"`
		Reason      string          `json:"reason"`
		Duration    json.RawMessage `json:"duration"`
		Keep        bool            `json:"keep"`
		Force       bool            `json:"force"`
		On          bool            `json:"on"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return mcpbus.Errorf("bad arguments: %v", err), nil
	}
	switch tool {
	case mcpbus.ToolsetCall:
		return h.toolset(session), nil
	case mcpbus.BrowserCall:
		return h.browserState(session, a.On), nil
	case "list_teammates":
		return h.listTeammates(me)
	case "send_message":
		return h.sendFromAgent(me, a.To, a.Text, a.Attachments, "message")
	case "read_inbox":
		return h.readInbox(me, a.All)
	case "wait_for_message":
		return h.waitForMessage(ctx, me, a.Timeout, a.From)
	case "delegate":
		if a.To == "" && h.rulesOf(me.ID).NoDelegate {
			return mcpbus.Errorf("the person did not let you start teammates: do the work yourself, give work to a teammate you have (delegate with to=), or ask the agent you work under"), nil
		}
		return h.delegate(ctx, me, DelegateRequest{Task: a.Task, To: a.To, Agent: a.Agent, Model: a.Model, Device: a.Device, Dir: a.Dir, Name: a.Name, Role: a.Role, Keep: a.Keep})
	case "dismiss":
		return h.dismiss(ctx, me, a.To, a.Force)
	case "ask", "publish":
		// Gone (an agent resumed from before may still call them).
		return mcpbus.Errorf("%s is no longer a paddock tool: use delegate or send_message for a teammate, consult for the advisor, vision for an image, present for a file", tool), nil
	case "report":
		return h.report(me, a.Status, a.Summary)
	case "consult":
		return h.consult(me, a.Question, a.Context)
	case "share":
		return h.share(me, a.To, a.Path, a.Snippet, a.Note)
	case "present":
		return h.present(me, a.Path, a.URL, a.Title, "present")
	case "web_search":
		return h.webSearch(ctx, a.Query, a.Count)
	case "web_fetch":
		return h.webFetch(ctx, a.URL, a.MaxChars)
	case "generate_image":
		return h.generateImage(ctx, me, a.Prompt, a.Size, a.Path)
	case "vision":
		return h.vision(ctx, me, a.Image, a.Question)
	case "request_mode":
		return h.requestMode(ctx, me, a.Mode, a.Reason, a.Duration)
	}
	return mcpbus.Errorf("unknown tool %q", tool), nil
}

func jsonResult(v any) mcpbus.Result {
	b, _ := json.MarshalIndent(v, "", "  ")
	return mcpbus.Text(string(b))
}

// ---- teammates ----

// Teammate is how list_teammates shows a member.
type Teammate struct {
	Name     string `json:"name"`
	Session  string `json:"session,omitempty"`
	Role     string `json:"role,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Model    string `json:"model,omitempty"`
	Status   string `json:"status,omitempty"`
	Device   string `json:"device,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Report   string `json:"report,omitempty"`
	You      bool   `json:"you,omitempty"`
}

func (h *Hub) liveStatus(x store.Session) string {
	if x.Kind != store.KindAgent {
		return x.Status
	}
	if meta, err := h.m.Session(x.ID); err == nil {
		return meta.Status
	}
	return x.Status
}

func (h *Hub) listTeammates(me store.Session) (mcpbus.Result, error) {
	out := []Teammate{}
	members := []store.Session{me}
	if me.Team != "" {
		members, _ = h.members(me.Team)
	}
	for _, x := range members {
		t := Teammate{Name: x.Name, Session: x.ID, Role: x.Role, Agent: x.Agent, Model: x.Model, Status: h.liveStatus(x),
			Device: x.Device, Branch: x.Branch, Worktree: x.Worktree, You: x.ID == me.ID}
		if t.Name == "" {
			t.Name = x.ID
		}
		if x.ReportStatus != "" {
			t.Report = x.ReportStatus + ": " + x.ReportSummary
		}
		out = append(out, t)
	}
	out = append(out, Teammate{Name: store.ToHuman, Role: "human (the person supervising)"})
	return jsonResult(out), nil
}

// members are a team's agent sessions (not sub-agents, not handed-off).
func (h *Hub) members(team string) ([]store.Session, error) {
	all, err := h.db.TeamSessions(team)
	if err != nil {
		return nil, err
	}
	var out []store.Session
	for _, x := range all {
		if x.Kind == store.KindAgent && x.Status != "handed_off" {
			out = append(out, x)
		}
	}
	return out, nil
}

// resolve finds recipients for "to": "you", "*", a name, a role or a
// session id.
func (h *Hub) resolve(me store.Session, to string) ([]string, string, error) {
	t := strings.TrimSpace(strings.TrimPrefix(to, "@"))
	switch strings.ToLower(t) {
	case "you", "human", "user", "me", "secretary", "secretary bot", "秘书", "秘书 bot":
		// The secretary is the person's: an answer to it reaches the person,
		// whose messages it reads (secretary.go).
		return []string{store.ToHuman}, store.ToHuman, nil
	case "*", "all", "everyone", "team":
		var out []string
		if me.Team != "" {
			ms, _ := h.members(me.Team)
			for _, x := range ms {
				if x.ID != me.ID {
					out = append(out, x.ID)
				}
			}
		}
		return append(out, store.ToHuman), store.ToAll, nil
	case "":
		return nil, "", errors.New("say who the message is for (a teammate's name, \"*\" or \"you\")")
	}
	if me.Team != "" {
		ms, _ := h.members(me.Team)
		for _, pass := range []func(store.Session) bool{
			func(x store.Session) bool { return x.ID == t || strings.EqualFold(x.Name, t) },
			func(x store.Session) bool { return strings.EqualFold(x.Role, t) },
			func(x store.Session) bool { return strings.EqualFold(x.Agent, t) },
		} {
			var hits []string
			for _, x := range ms {
				if x.ID != me.ID && pass(x) {
					hits = append(hits, x.ID)
				}
			}
			if len(hits) == 1 {
				return hits, hits[0], nil
			}
			if len(hits) > 1 {
				return nil, "", fmt.Errorf("%q matches several teammates; use a name from list_teammates", t)
			}
		}
	}
	if x, err := h.db.Session(t); err == nil && x.Kind == store.KindAgent && (x.Team == me.Team || me.Team == "") {
		return []string{x.ID}, x.ID, nil
	}
	return nil, "", fmt.Errorf("no teammate %q (see list_teammates)", t)
}

func (h *Hub) nameOf(id string) string {
	if id == store.ToHuman {
		return store.ToHuman
	}
	if x, err := h.db.Session(id); err == nil && x.Name != "" {
		return x.Name
	}
	return id
}

// attach stores files from the sender's directory as attachments.
func (h *Hub) attach(me store.Session, paths []string) ([]store.AttachmentRef, error) {
	var out []store.AttachmentRef
	for _, p := range paths {
		full, data, err := h.readSessionFile(me, p)
		if err != nil {
			return nil, err
		}
		a, err := h.m.SaveAttachment(data, mimeOf(full, data))
		if err != nil {
			return nil, err
		}
		_ = h.db.PutAttachment(store.Attachment{Hash: a.Hash, Mime: a.Mime, Size: a.Size})
		out = append(out, store.AttachmentRef{Hash: a.Hash, Mime: a.Mime, Size: a.Size, Name: filepath.Base(full)})
	}
	return out, nil
}

func (h *Hub) sendFromAgent(me store.Session, to, text string, files []string, kind string) (mcpbus.Result, error) {
	if strings.TrimSpace(text) == "" && len(files) == 0 {
		return mcpbus.Errorf("empty message"), nil
	}
	if me.Team == "" && !isHuman(to) {
		me = h.ensureTeam(me)
	}
	recips, target, err := h.resolve(me, to)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	att, err := h.attach(me, files)
	if err != nil {
		return mcpbus.Errorf("attachment: %v", err), nil
	}
	msg, err := h.Send(store.BusMessage{Team: me.Team, From: me.ID, FromName: me.Name, To: target, Kind: kind, Text: text, Attachments: att}, recips)
	if err != nil {
		return mcpbus.Result{}, err
	}
	names := make([]string, len(recips))
	for i, r := range recips {
		names[i] = h.nameOf(r)
	}
	return mcpbus.Text(fmt.Sprintf("sent (message %d) to %s", msg.ID, strings.Join(names, ", "))), nil
}

func isHuman(to string) bool {
	switch strings.ToLower(strings.TrimSpace(to)) {
	case "you", "human", "user", "me":
		return true
	}
	return false
}

// Send puts a message on the bus: stored, in each recipient's inbox,
// shown in the sender's and recipients' event streams and the team's, and
// handed to recipients that are waiting or idle.
func (h *Hub) Send(m store.BusMessage, recipients []string) (store.BusMessage, error) {
	m, err := h.db.Send(m, recipients)
	if err != nil {
		return m, err
	}
	h.teamEvent(m.Team, "message", h.messageViews([]store.BusMessage{m})[0])
	if m.From != store.ToHuman {
		h.m.Publish(m.From, agentd.EventBus, map[string]any{"direction": "out", "message": m})
	}
	for _, r := range recipients {
		if r == store.ToHuman {
			continue
		}
		h.m.Publish(r, agentd.EventBus, map[string]any{"direction": "in", "message": m})
		h.wake(r)
	}
	return m, nil
}

// wake hands new messages to a recipient: a pending wait_for_message
// gets them; otherwise an idle agent is prompted with them. A busy agent
// gets them with its next prompt (PromptPrefix) or after its turn.
func (h *Hub) wake(id string) {
	h.mu.Lock()
	ws := h.waiters[id]
	for _, ch := range ws {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	h.mu.Unlock()
	if len(ws) > 0 {
		return
	}
	if meta, err := h.m.Session(id); err == nil && meta.Status == agentd.StatusIdle {
		h.nudge(id)
	} else {
		h.resumeIdle(id) // reclaim.go: the sweep hands the message over once it is up
	}
}

// afterTurn runs once a turn's events are in: messages that arrived
// during the turn are handed over now.
func (h *Hub) afterTurn(id string) {
	h.mu.Lock()
	waiting := len(h.waiters[id]) > 0
	h.mu.Unlock()
	if waiting {
		return
	}
	if !h.nudge(id) {
		h.closeCompletedMember(id)
	}
}

func (h *Hub) nudge(id string) bool {
	// A session on a disconnected node keeps its messages queued: they
	// are handed over when it is back (the sweep, or its turn's end).
	// Only an agent with nothing to do is prompted with them: a notice put
	// in the queue would sit among (or, in a paused queue, ahead of) the
	// person's own messages, and the tray showed it in their place. A
	// busy agent gets them with its next prompt (PromptPrefix), after its
	// turn (afterTurn) or from the sweep.
	if meta, err := h.m.Session(id); err != nil || meta.Offline || meta.Status != agentd.StatusIdle || len(meta.Queue) > 0 || meta.QueuePaused {
		return false
	}
	text, taken := h.takeUnreadIDs(id)
	if text == "" {
		return false
	}
	// IfIdle: checked again by agentd under the queue's own lock.
	if err := h.m.Prompt(context.Background(), id, agentd.PromptRequest{Text: text, IfIdle: true}); err != nil {
		// Not delivered (busy after all, or the node went away): unread again.
		_ = h.db.MarkUnread(id, taken)
		if errors.Is(err, agentd.ErrNotIdle) {
			h.log.Debug("bus nudge: busy", "session", id)
		} else {
			h.log.Warn("bus nudge", "session", id, "err", err)
		}
		return false
	}
	return true
}

// takeUnread renders a session's unread messages for its agent and marks
// them read; "" when there are none.
func (h *Hub) takeUnread(id string) string {
	text, _ := h.takeUnreadIDs(id)
	return text
}

func (h *Hub) takeUnreadIDs(id string) (string, []int64) {
	h.inboxMu.Lock()
	defer h.inboxMu.Unlock()
	msgs, err := h.db.Inbox(id, true)
	if err != nil || len(msgs) == 0 {
		return "", nil
	}
	taken := ids(msgs)
	_ = h.db.MarkRead(id, taken)
	return h.render(id, msgs), taken
}

func (h *Hub) render(recipient string, msgs []store.BusMessage) string {
	var b strings.Builder
	if len(msgs) == 1 {
		b.WriteString("[Paddock team] You have a new message.\n")
	} else {
		fmt.Fprintf(&b, "[Paddock team] You have %d new messages.\n", len(msgs))
	}
	var lastFrom string
	for _, m := range msgs {
		from := m.FromName
		if from == "" {
			from = h.nameOf(m.From)
		}
		lastFrom = from
		fmt.Fprintf(&b, "\n--- %s from %s", m.Kind, from)
		if m.To == store.ToAll {
			b.WriteString(" (to everyone)")
		}
		fmt.Fprintf(&b, " ---\n%s\n", m.Text)
		for _, a := range m.Attachments {
			if p := h.materialize(recipient, m.ID, a); p != "" {
				fmt.Fprintf(&b, "(attached: %s)\n", p)
			}
		}
	}
	fmt.Fprintf(&b, "\nReply with the paddock send_message tool (to: %q) when an answer is needed.", lastFrom)
	return b.String()
}

// materialize copies an attachment into the recipient's working directory
// (.paddock/inbox) so its agent can open it; returns the relative path.
func (h *Hub) materialize(recipient string, msgID int64, a store.AttachmentRef) string {
	x, err := h.db.Session(recipient)
	if err != nil || x.Dir == "" {
		return ""
	}
	_, data, err := h.m.Attachment(a.Hash)
	if err != nil {
		return ""
	}
	name := a.Name
	if name == "" {
		name = a.Hash[:12]
	}
	rel := filepath.Join(".paddock", "inbox", fmt.Sprintf("%d-%s", msgID, filepath.Base(name)))
	if remote(x) {
		if h.m.WriteFile(x.ID, filepath.ToSlash(rel), data) != nil {
			return ""
		}
		return rel
	}
	full := filepath.Join(x.Dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return ""
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return ""
	}
	return rel
}

func (h *Hub) readInbox(me store.Session, all bool) (mcpbus.Result, error) {
	if all {
		msgs, err := h.db.Inbox(me.ID, false)
		if err != nil {
			return mcpbus.Result{}, err
		}
		if len(msgs) == 0 {
			return mcpbus.Text("Your inbox is empty."), nil
		}
		_ = h.db.MarkRead(me.ID, ids(msgs))
		return mcpbus.Text(h.render(me.ID, msgs)), nil
	}
	if text := h.takeUnread(me.ID); text != "" {
		return mcpbus.Text(text), nil
	}
	return mcpbus.Text("No new messages."), nil
}

func ids(msgs []store.BusMessage) []int64 {
	out := make([]int64, len(msgs))
	for i, m := range msgs {
		out[i] = m.ID
	}
	return out
}

func (h *Hub) waitForMessage(ctx context.Context, me store.Session, timeout int, from string) (mcpbus.Result, error) {
	if timeout <= 0 {
		timeout = 50
	}
	if timeout > 600 {
		timeout = 600
	}
	var fromID string
	if from != "" {
		if _, id, err := h.resolve(me, from); err == nil {
			fromID = id
		}
	}
	ch := make(chan struct{}, 1)
	h.mu.Lock()
	h.waiters[me.ID] = append(h.waiters[me.ID], ch)
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		ws := h.waiters[me.ID]
		for i, w := range ws {
			if w == ch {
				h.waiters[me.ID] = append(ws[:i], ws[i+1:]...)
				break
			}
		}
		if len(h.waiters[me.ID]) == 0 {
			delete(h.waiters, me.ID)
		}
		h.mu.Unlock()
	}()
	h.teamEvent(me.Team, "waiting", map[string]string{"session": me.ID, "name": me.Name, "from": from})
	deadline := time.NewTimer(time.Duration(timeout) * time.Second)
	defer deadline.Stop()
	for {
		msgs, err := h.db.Inbox(me.ID, true)
		if err != nil {
			return mcpbus.Result{}, err
		}
		var pick []store.BusMessage
		for _, m := range msgs {
			if fromID == "" || m.From == fromID {
				pick = append(pick, m)
			}
		}
		if len(pick) > 0 {
			if ctx.Err() != nil {
				// The caller is gone (e.g. its node disconnected): leave
				// the messages unread for the next delivery.
				return mcpbus.Result{}, ctx.Err()
			}
			_ = h.db.MarkRead(me.ID, ids(pick))
			return mcpbus.Text(h.render(me.ID, pick)), nil
		}
		select {
		case <-ch:
		case <-deadline.C:
			return mcpbus.Text(fmt.Sprintf("No message after %d seconds. Call wait_for_message again to keep waiting, or carry on.", timeout)), nil
		case <-ctx.Done():
			return mcpbus.Result{}, ctx.Err()
		}
	}
}

func (h *Hub) report(me store.Session, status, summary string) (mcpbus.Result, error) {
	status = strings.ToLower(strings.TrimSpace(status))
	switch status {
	case "working", "blocked", "done", "failed":
	case "":
		status = "working"
	default:
		return mcpbus.Errorf("status must be working, blocked, done or failed"), nil
	}
	if status == "done" {
		// Repeating a filed report must not restart its review.
		if current, err := h.db.Session(me.ID); err == nil && current.ReportStatus == "done" && current.ReportSummary == summary {
			return mcpbus.Text("Reported done."), nil
		}
		// A team with an advisor may review a done report first (advisor.go).
		note, held, mark := h.reviewGate(me, summary)
		if held {
			return note, nil
		}
		res, err := h.doReport(me, status, summary, mark)
		if n := note.Joined(); n != "" && err == nil && !res.IsError {
			res = mcpbus.Text(res.Joined() + " " + n)
		}
		return res, err
	}
	return h.doReport(me, status, summary, "")
}

// doReport records and sends a report; mark says how it went through
// (over the advisor's objection).
func (h *Hub) doReport(me store.Session, status, summary, mark string) (mcpbus.Result, error) {
	me, _ = h.db.UpdateSession(me.ID, func(x *store.Session) { x.ReportStatus, x.ReportSummary = status, summary })
	ev := map[string]string{"session": me.ID, "name": me.Name, "status": status, "summary": summary}
	if mark != "" {
		ev["advisor"] = mark
	}
	h.teamEvent(me.Team, "report", ev)
	h.splits.lineReported(me, status, summary) // a split line: card status, result back in the original conversation
	// Tell whoever gave the task: the delegating session, else the lead,
	// else the human.
	to := store.ToHuman
	if me.Team != "" {
		if t, err := h.db.Team(me.Team); err == nil {
			if me.Parent != "" && me.Origin != "fork" && me.Parent != me.ID {
				if p, err := h.db.Session(me.Parent); err == nil && p.Team == me.Team && p.Status != "handed_off" {
					to = p.ID
				}
			}
			if to == store.ToHuman && t.Lead != "" && t.Lead != me.ID {
				to = t.Lead
			}
			if status == "done" || status == "failed" {
				// The task is over: a temporary mode (e.g. bypass) ends.
				go h.m.EndTask(context.Background(), me.ID)
			}
			if t.Lead == me.ID && (status == "done" || status == "failed") {
				_, _ = h.db.UpdateTeam(t.ID, func(t *store.Team) { t.Status = status })
				if t.Task != "" {
					_ = h.db.UpdateTask(t.Task, status, "")
				}
				h.teamEvent(t.ID, "team", map[string]string{"status": status})
			}
		}
	}
	recips := []string{to}
	if to != store.ToHuman {
		recips = append(recips, store.ToHuman) // the board's inbox sees reports too
	}
	text := reportHead(status) + summary
	if mark != "" {
		text += "\n(" + mark + ")"
	}
	if me.Branch != "" {
		text += fmt.Sprintf("\n(branch %s, worktree %s)", me.Branch, me.Worktree)
	}
	if status == "done" {
		// automerge.go: its branch into the target's, or why not
		if rec, into := h.autoMerge(me); rec != nil {
			if into == to {
				text += "\n" + rec.note(firstNonEmpty(me.Name, me.ID))
			} else {
				_, _ = h.Send(store.BusMessage{Team: me.Team, From: me.ID, FromName: me.Name, To: into, Kind: "message",
					Text: rec.note(firstNonEmpty(me.Name, me.ID))}, []string{into})
			}
		}
	}
	msg, err := h.Send(store.BusMessage{Team: me.Team, From: me.ID, FromName: me.Name, To: to, Kind: "report", Text: text}, recips)
	if err != nil {
		return mcpbus.Result{}, err
	}
	if to != store.ToHuman && !forPerson(msg) {
		_ = h.db.MarkRead(store.ToHuman, []int64{msg.ID}) // the record's copy: the lead answers for it
	}
	return mcpbus.Text(fmt.Sprintf("Reported %s to %s.", status, h.nameOf(to))), nil
}

// forPerson says whether a message in the person's inbox is addressed to
// them, not a copy of a member's report to whoever gave it its task
// (doReport puts every report there for the record). A copy's blocked or
// failed report still is: the person may be the one to unblock it.
func forPerson(m store.BusMessage) bool {
	if m.To == store.ToHuman || m.To == store.ToAll || m.To == "" {
		return true
	}
	return m.Kind == "report" && (strings.HasPrefix(m.Text, reportHead("blocked")) || strings.HasPrefix(m.Text, reportHead("failed")))
}

// reportHead begins a report's text; forPerson reads the status back.
func reportHead(status string) string { return "Report (" + status + "): " }

func (h *Hub) share(me store.Session, to, path, snippet, note string) (mcpbus.Result, error) {
	if path == "" && snippet == "" {
		return mcpbus.Errorf("give a path or a snippet"), nil
	}
	text := note
	var files []string
	if path != "" {
		files = []string{path}
		if text == "" {
			text = "Shared " + filepath.Base(path)
		}
	}
	if snippet != "" {
		if text != "" {
			text += "\n"
		}
		text += "```\n" + snippet + "\n```"
	}
	return h.sendFromAgent(me, to, text, files, "share")
}

func (h *Hub) present(me store.Session, path, url, title, source string) (mcpbus.Result, error) {
	var d store.Deliverable
	switch {
	case path != "":
		full, err := path, error(nil)
		if remote(me) {
			if !filepath.IsAbs(full) {
				full = filepath.Join(me.Dir, full) // checked on the session's machine
			}
		} else if full, err = acp.Confine(me.Dir, path); err != nil {
			return mcpbus.Errorf("%s: %v", path, err), nil
		}
		d, err = h.dlv.deliverFile(me, full, title, source)
		if err != nil {
			return mcpbus.Errorf("%v", err), nil
		}
	case url != "":
		if title == "" {
			title = url
		}
		d = h.dlv.deliver(store.Deliverable{Team: me.Team, Session: me.ID, URL: url, Title: title, Kind: "url"}, store.Version{Source: source, PresentedBy: me.ID})
	default:
		return mcpbus.Errorf("give a path or a url"), nil
	}
	return jsonResult(map[string]any{"deliverable": d.ID, "version": d.Latest, "title": d.Title, "kind": d.Kind,
		"view": h.dlv.url(d.ID)}), nil
}

// imageArg loads an image given as a path in the session's directory, an
// attachment hash, a data: URL or an http(s) URL (returned as URL).
func (h *Hub) imageArg(me store.Session, image string) (data []byte, mimeType, url string, err error) {
	switch {
	case strings.HasPrefix(image, "http://") || strings.HasPrefix(image, "https://"):
		return nil, "", image, nil
	case strings.HasPrefix(image, "data:"):
		head, b64, ok := strings.Cut(strings.TrimPrefix(image, "data:"), ",")
		if !ok {
			return nil, "", "", errors.New("bad data URL")
		}
		data, err = base64.StdEncoding.DecodeString(b64)
		return data, strings.TrimSuffix(head, ";base64"), "", err
	case len(image) == 64 && strings.Trim(image, "0123456789abcdef") == "":
		a, d, err := h.m.Attachment(image)
		return d, a.Mime, "", err
	}
	full, data, err := h.readSessionFile(me, image)
	if err != nil {
		return nil, "", "", err
	}
	mt := mimeOf(full, data)
	if mt == "" {
		mt = "image/png"
	}
	return data, mt, "", nil
}

// requestModeWait is how long request_mode waits for the person.
var requestModeWait = 15 * time.Minute

// requestMode asks the person to switch the agent's session to a
// permission mode (ask, edit, plan, auto, bypass), for a while or until the
// task is done; it waits for the answer.
func (h *Hub) requestMode(ctx context.Context, me store.Session, mode, reason string, rawDur json.RawMessage) (mcpbus.Result, error) {
	dur := ""
	if len(rawDur) > 0 && string(rawDur) != "null" {
		var s string
		var n float64
		switch {
		case json.Unmarshal(rawDur, &s) == nil:
			dur = s
		case json.Unmarshal(rawDur, &n) == nil:
			dur = fmt.Sprintf("%gm", n)
		default:
			return mcpbus.Errorf("duration: give minutes (a number) or a string like \"30m\""), nil
		}
	}
	if strings.TrimSpace(reason) == "" {
		return mcpbus.Errorf("say why you need the mode (reason)"), nil
	}
	ctx, cancel := context.WithTimeout(ctx, requestModeWait)
	defer cancel()
	res, err := h.m.RequestMode(ctx, me.ID, agentd.ModeAskRequest{Mode: mode, Reason: reason, Duration: dur})
	if err != nil {
		if ctx.Err() != nil {
			return mcpbus.Text("No answer yet; the request was withdrawn. Carry on in your current mode, or ask again later."), nil
		}
		return mcpbus.Errorf("%v", err), nil
	}
	if !res.Approved {
		msg := "Denied: the session stays in " + res.Mode + " mode."
		if res.Reason != "" {
			msg += " Reason: " + res.Reason
		}
		return mcpbus.Text(msg), nil
	}
	if res.Reason == "already in this mode" {
		msg := "You are already in " + res.Mode + " mode: go ahead."
		if res.Mode == agentd.ModeEdit || res.Mode == agentd.ModeBypass {
			msg += " Paddock approves your edits inside your workspace itself, even where your own sandbox says it is read-only: make them."
		}
		return mcpbus.Text(msg), nil
	}
	msg := "Approved: the session is now in " + res.Mode + " mode"
	if res.Until != nil {
		msg += " until " + res.Until.Local().Format("15:04")
	} else {
		msg += " until your task is done (report done) or the person revokes it"
	}
	msg += ". Dangerous operations (deleting outside the workspace, force pushes, secrets, credentials) still need the person's approval."
	if res.Reason != "" && res.Approved {
		msg += " (" + res.Reason + ")"
	}
	return mcpbus.Text(msg), nil
}

// ApprovalContext implements agentd.ApprovalContexter: a session's
// project, task, team and name, for grouping approvals and scoping rules.
func (h *Hub) ApprovalContext(session string) agentd.ApprovalContext {
	var c agentd.ApprovalContext
	x, err := h.db.Session(session)
	if err != nil {
		return c
	}
	c.Team, c.Name = x.Team, x.Name
	if x.Team != "" {
		if t, err := h.db.Team(x.Team); err == nil && t.Task != "" {
			c.Task = t.Task
			if task, err := h.db.Task(t.Task); err == nil {
				c.TaskTitle, c.Project = task.Title, task.Project
			}
		}
	}
	if ps, err := h.db.Projects(); err == nil {
		for _, p := range ps {
			if (c.Project != "" && p.ID == c.Project) || (c.Project == "" && x.Repo != "" && p.Repo == x.Repo) {
				c.Project, c.ProjectName = p.ID, p.Name
				break
			}
		}
	}
	return c
}
