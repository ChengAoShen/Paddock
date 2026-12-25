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
	me := h.EnsureRow(session)
	if fn := h.hooks.calls[me.Kind]; fn != nil {
		return fn(ctx, me, tool, args) // a part's own tools (parts.go)
	}
	if me.Kind != store.KindAgent {
		return mcpbus.Result{}, fmt.Errorf("no agent session %s", session)
	}
	var a struct {
		ID           string          `json:"id"`
		Decision     string          `json:"decision"`
		To           string          `json:"to"`
		Text         string          `json:"text"`
		Attachments  []string        `json:"attachments"`
		All          bool            `json:"all"`
		Timeout      int             `json:"timeout_seconds"`
		From         string          `json:"from"`
		Task         string          `json:"task"`
		Agent        string          `json:"agent"`
		Model        string          `json:"model"`
		Device       string          `json:"device"`
		Dir          string          `json:"dir"`
		Name         string          `json:"name"`
		Role         string          `json:"role"`
		Question     string          `json:"question"`
		Context      string          `json:"context"`
		Image        string          `json:"image"`
		Status       string          `json:"status"`
		Summary      string          `json:"summary"`
		Asked        string          `json:"asked"`
		Result       string          `json:"result"`
		How          string          `json:"how"`
		Next         string          `json:"next"`
		Path         string          `json:"path"`
		Snippet      string          `json:"snippet"`
		Note         string          `json:"note"`
		URL          string          `json:"url"`
		Title        string          `json:"title"`
		Query        string          `json:"query"`
		Count        int             `json:"count"`
		MaxChars     int             `json:"max_chars"`
		Prompt       string          `json:"prompt"`
		Size         string          `json:"size"`
		Mode         string          `json:"mode"`
		Reason       string          `json:"reason"`
		Duration     json.RawMessage `json:"duration"`
		Keep         bool            `json:"keep"`
		Force        bool            `json:"force"`
		On           bool            `json:"on"`
		Project      string          `json:"project"`
		TaskID       string          `json:"task_id"`
		Files        []string        `json:"files"`
		Deliverables []string        `json:"deliverables"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return mcpbus.Errorf("bad arguments: %v", err), nil
	}
	switch tool {
	case mcpbus.ToolsetCall:
		return h.toolset(session), nil
	case mcpbus.BrowserCall:
		return h.browserState(session, a.On), nil
	case "list_agents", "list_teammates": // list_teammates: its old name
		return h.listAgents(me, a.All, a.Project)
	case "send_message":
		return h.SendFromAgent(me, a.To, a.Text, a.Attachments, "message")
	case "read_inbox":
		return h.readInbox(me, a.All)
	case "wait_for_message":
		return h.waitForMessage(ctx, me, a.Timeout, a.From)
	case "delegate":
		if a.To == "" && h.seatSettingsOf(me.ID).NoDelegate {
			return mcpbus.Errorf("the person did not let you start teammates: do the work yourself, give work to a teammate you have (delegate with to=), or ask the agent you work under"), nil
		}
		return h.delegate(ctx, me, DelegateRequest{Task: a.Task, To: a.To, Agent: a.Agent, Model: a.Model, Device: a.Device, Dir: a.Dir, Name: a.Name, Role: a.Role, Keep: a.Keep, Mode: a.Mode})
	case "dismiss":
		return h.dismiss(ctx, me, a.To, a.Force)
	case "ask", "publish":
		// Gone (an agent resumed from before may still call them).
		return mcpbus.Errorf("%s is no longer a paddock tool: use delegate or send_message for a teammate, consult for the advisor, vision for an image, present for a file", tool), nil
	case "report":
		return h.report(me, ReportIn{TaskID: a.TaskID, Status: a.Status, Summary: a.Summary, Files: a.Files, Deliverables: a.Deliverables})
	case "brief":
		return h.takeBrief(me, Brief{Asked: a.Asked, Result: a.Result, How: a.How, Next: a.Next})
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
	case "answer_approval":
		return h.answerDelegatedApproval(ctx, me.ID, a.ID, a.Decision, a.Reason)
	case "request_mode":
		return h.requestMode(ctx, me, a.Mode, a.Reason, a.Duration)
	}
	return mcpbus.Errorf("unknown tool %q", tool), nil
}

func JSONResult(v any) mcpbus.Result {
	b, _ := json.MarshalIndent(v, "", "  ")
	return mcpbus.Text(string(b))
}

// ---- teammates ----

// LiveStatus is a session's program status (snapshot.go process).
func (h *Hub) LiveStatus(x store.Session) string { return process(x, h.Meta(x.ID)) }

func (h *Hub) listTeammates(me store.Session) (mcpbus.Result, error) {
	out := []Teammate{}
	src := h.sources()
	members := []store.Session{me}
	if me.Team != "" {
		members, _ = h.Members(me.Team)
	}
	for _, x := range members {
		out = append(out, teammateOf(src.agentOf(x, "", ""), x, h.LiveStatus(x), x.ID == me.ID))
	}
	out = append(out, Teammate{Name: store.ToHuman, Role: "human (the person supervising)"})
	return JSONResult(out), nil
}

// Members are a team's agent sessions (not sub-agents, not handed-off).
func (h *Hub) Members(team string) ([]store.Session, error) {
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
		// whose messages it reads (internal/team/secretary).
		return []string{store.ToHuman}, store.ToHuman, nil
	case "*", "all", "everyone", "team":
		var out []string
		if me.Team != "" {
			ms, _ := h.Members(me.Team)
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
		ms, _ := h.Members(me.Team)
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
				return nil, "", fmt.Errorf("%q matches several teammates; use a name from list_agents", t)
			}
		}
	}
	if x, err := h.db.Session(t); err == nil && x.Kind == store.KindAgent && me.Team != "" && x.Team == me.Team {
		return []string{x.ID}, x.ID, nil
	}
	return nil, "", fmt.Errorf("no teammate %q (see list_agents)", t)
}

func (h *Hub) NameOf(id string) string {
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

func (h *Hub) SendFromAgent(me store.Session, to, text string, files []string, kind string) (mcpbus.Result, error) {
	if strings.TrimSpace(text) == "" && len(files) == 0 {
		return mcpbus.Errorf("empty message"), nil
	}
	if me.Team == "" && isEveryone(to) {
		me = h.EnsureTeam(me)
	}
	// xteam.go: a teammate first, then an agent of another team (a solo
	// sender stays solo: it is given no team for that).
	recips, target, cross, err := h.resolveAgent(me, to)
	if err != nil {
		return mcpbus.Errorf("%v", err), nil
	}
	m := store.BusMessage{Team: me.Team, From: me.ID, FromName: me.Name, To: target, Kind: kind}
	if cross != nil {
		// It goes on the recipient's team's record, keeps the sender's team
		// (both feeds show it, also when the recipient is in no team) and
		// reads as from "<task>·<name>" (or "<project>·<name>").
		m.Team, m.FromTeam = cross.Team, me.Team
		if l, ok := h.locate(me.ID); ok {
			m.FromName = l.label()
		}
	}
	att, err := h.attach(me, files)
	if err != nil {
		return mcpbus.Errorf("attachment: %v", err), nil
	}
	m.Text, m.Attachments = text, att
	msg, err := h.Send(m, recips)
	if err != nil {
		return mcpbus.Result{}, err
	}
	names := make([]string, len(recips))
	for i, r := range recips {
		names[i] = h.NameOf(r)
	}
	out := fmt.Sprintf("sent (message %d) to %s", msg.ID, strings.Join(names, ", "))
	if note := h.StoppedNote(recips); note != "" {
		out += ". " + note
	}
	return mcpbus.Text(out), nil
}

func isEveryone(to string) bool {
	switch strings.ToLower(strings.TrimSpace(strings.TrimPrefix(to, "@"))) {
	case "*", "all", "everyone", "team":
		return true
	}
	return false
}

func IsHuman(to string) bool {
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
	view := h.messageViews([]store.BusMessage{m})[0]
	h.TeamEvent(m.Team, "message", view)
	if m.From != store.ToHuman {
		// across teams (xteam.go): the sender's team sees it too
		if x, err := h.db.Session(m.From); err == nil && x.Kind == store.KindAgent && x.Team != "" && x.Team != m.Team {
			h.TeamEvent(x.Team, "message", view)
		}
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
		h.ResumeIdle(id) // reclaim.go: the sweep hands the message over once it is up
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
		} else if strings.Contains(err.Error(), "is not running") {
			// stopped between the check and the prompt: an idle stop is
			// resumed and the sweep hands the messages over; the person's
			// stop leaves them unread
			h.ResumeIdle(id)
			h.log.Debug("bus nudge: not running", "session", id)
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
	// Each message's reply target: its sender's name, or the session id of
	// another team's agent (which cannot be mistaken). With one sender the
	// hint at the end names it; with several, each message names its own.
	type line struct {
		m             store.BusMessage
		from, replyTo string
		cross         bool
	}
	lines := make([]line, len(msgs))
	mixed := false
	for i, m := range msgs {
		l := line{m: m, from: m.FromName}
		if l.from == "" {
			l.from = h.NameOf(m.From)
		}
		l.replyTo, l.cross = l.from, h.crossFrom(recipient, m)
		if l.cross {
			l.replyTo = m.From
		}
		lines[i] = l
		mixed = mixed || l.replyTo != lines[0].replyTo
	}
	for _, l := range lines {
		m := l.m
		fmt.Fprintf(&b, "\n--- %s from %s", m.Kind, l.from)
		if l.cross {
			b.WriteString(" (another team)")
		}
		if m.To == store.ToAll {
			b.WriteString(" (to everyone)")
		}
		if mixed {
			fmt.Fprintf(&b, " (reply to: %q)", l.replyTo)
		}
		fmt.Fprintf(&b, " ---\n%s\n", m.Text)
		for _, a := range m.Attachments {
			if p := h.materialize(recipient, m.ID, a); p != "" {
				fmt.Fprintf(&b, "(attached: %s)\n", p)
			}
		}
	}
	if mixed {
		b.WriteString("\nReply with the paddock send_message tool, to the sender each message names (reply to), when an answer is needed.")
	} else {
		fmt.Fprintf(&b, "\nReply with the paddock send_message tool (to: %q) when an answer is needed.", lines[0].replyTo)
	}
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
	// from names whose message to wait for; one that names no one is an
	// error with whom it may name, not a wait for anyone.
	var fromID string
	if strings.TrimSpace(from) != "" {
		_, id, _, err := h.resolveAgent(me, from)
		if err != nil {
			return mcpbus.Errorf("wait_for_message from %q: %v. %s", from, err, h.waitCandidates(me)), nil
		}
		if id != store.ToAll {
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
	h.TeamEvent(me.Team, "waiting", map[string]string{"session": me.ID, "name": me.Name, "from": from})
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

// waitCandidates says whom wait_for_message's from may name: the
// teammates by name, the person ("you"), another team's agent by session
// id, or nothing for anyone.
func (h *Hub) waitCandidates(me store.Session) string {
	var names []string
	if me.Team != "" {
		ms, _ := h.Members(me.Team)
		for _, x := range ms {
			if x.ID != me.ID {
				names = append(names, fmt.Sprintf("%q", FirstNonEmpty(x.Name, x.ID)))
			}
		}
	}
	names = append(names, `"you"`)
	return "Wait for one of " + strings.Join(names, ", ") + ", an agent of another team by its session id, or leave from out to wait for anyone."
}

// ForPerson says whether a message in the person's inbox is addressed to
// them, not a copy of a member's report to whoever gave it its task
// (doReport puts every report there for the record). A copy is never for
// the person, a blocked or failed one included: a teammate's report and
// its requests go to whoever gave it the task first (0.0.23).
func ForPerson(m store.BusMessage) bool {
	return m.To == store.ToHuman || m.To == ""
}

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
	return h.SendFromAgent(me, to, text, files, "share")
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
	return JSONResult(map[string]any{"deliverable": d.ID, "version": d.Latest, "title": d.Title, "kind": d.Kind,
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
		if t, err := h.db.Team(x.Team); err == nil {
			c.Task = t.TaskID()
			if task, err := h.db.Task(t.TaskID()); err == nil {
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
