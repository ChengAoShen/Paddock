package team

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"paddock/internal/acp"
	"paddock/internal/agentd"
	"paddock/internal/store"
	"paddock/internal/subagent"
)

// ingestState is the importer's view of one session between events: the
// assistant message being assembled for the current turn.
type ingestState struct {
	cur        *store.Message
	tools      map[string]int // tool call id -> index of its tool_use block
	results    map[string]int // tool call id -> index of its tool_result block
	checkpoint int            // latest checkpoint seen
	turn       int
	model      string
	asked      string // what the person said last
}

// importAll brings sessions logged by agentd (now or by an earlier run)
// into the store, from the last event imported for each.
func (h *Hub) importAll() {
	list, err := h.m.Sessions()
	if err != nil {
		return
	}
	for _, meta := range list {
		row, err := h.db.Session(meta.ID)
		since := int64(0)
		if err == nil {
			since = row.ImportedSeq
		}
		// The log's last seq is read from the end of the file: a session
		// with nothing new is not read, and one with new events is read
		// from about where the import stopped (the seq index), a line at
		// a time. Reading every log whole here held hundreds of MB at
		// start.
		last, err := h.m.SessionStore().TailSeq(meta.ID)
		if err != nil || last <= since {
			continue
		}
		h.hold.Lock()
		var end int64
		_ = h.EachLog(meta.ID, since, func(e agentd.Event) bool {
			h.ingestEvent(e, true)
			end = e.Seq
			return true
		})
		if end > 0 {
			h.flushTurn(meta.ID, "", end)
		}
		h.hold.Unlock()
	}
}

// ReadLog reads a session's raw events.jsonl, all of it. Prefer EachLog,
// which holds one event at a time.
func (h *Hub) ReadLog(id string) []agentd.Event {
	var out []agentd.Event
	_ = h.EachLog(id, 0, func(e agentd.Event) bool {
		out = append(out, e)
		return true
	})
	return out
}

// EachLog calls fn with each of a session's logged events after since,
// in order, until fn returns false, reading the log a line at a time.
func (h *Hub) EachLog(id string, since int64, fn func(agentd.Event) bool) error {
	return h.m.SessionStore().EachEvent(id, since, fn)
}

func (h *Hub) stateOf(id string, row store.Session) *ingestState {
	h.mu.Lock()
	st := h.state[id]
	h.mu.Unlock()
	if st != nil {
		return st
	}
	st = &ingestState{tools: map[string]int{}, results: map[string]int{}, model: row.Model}
	if row.ImportedSeq > 0 {
		// Rebuild what earlier events told us.
		kinds := []string{agentd.EventCheckpoint, agentd.EventPrompt}
		_ = h.m.SessionStore().EachEventOf(id, 0, kinds, func(e agentd.Event) bool {
			if e.Seq > row.ImportedSeq {
				return false
			}
			switch e.Kind {
			case agentd.EventCheckpoint:
				var c struct{ N int }
				if json.Unmarshal(e.Data, &c) == nil && c.N > 0 {
					st.checkpoint = c.N
				}
			case agentd.EventPrompt:
				var p agentd.PromptRecord
				if _ = json.Unmarshal(e.Data, &p); !p.Steered {
					st.turn++
				}
			}
			return true
		})
	}
	h.mu.Lock()
	h.state[id] = st
	h.mu.Unlock()
	return st
}

// EnsureRow makes sure a session has a store row, filled from its Meta.
func (h *Hub) EnsureRow(id string) store.Session {
	row, err := h.db.Session(id)
	if err == nil {
		return row
	}
	meta, err := h.m.Session(id)
	if err != nil {
		return store.Session{ID: id, Kind: store.KindAgent}
	}
	row, _ = h.db.UpdateSession(id, func(x *store.Session) { fromMeta(x, meta) })
	return row
}

func fromMeta(x *store.Session, meta agentd.Meta) {
	x.Kind = store.KindAgent
	switch g := agentd.GrantsOf(meta); g.Kind {
	case agentd.GrantSide:
		x.Kind, x.Origin, x.Role = store.KindSide, "side", "side" // in no list, of no team (side.go)
	case agentd.RoleSecretary:
		x.Kind, x.Origin, x.Role, x.Name, x.NameSource = store.KindSecretary, "secretary", "secretary", SecretaryName, store.NameSystem // in no list, of no team (internal/team/secretary)
	case agentd.RoleAdvisor:
		x.Kind, x.Origin, x.Role, x.Name, x.NameSource = store.KindAdvisor, "advisor", "advisor", AdvisorName, store.NameSystem // of its team, never a teammate (internal/team/advisor)
	}
	x.Agent, x.Dir, x.Repo, x.Worktree, x.Branch = meta.Agent, meta.Dir, meta.Repo, meta.Worktree, meta.Branch
	if meta.Node != "" {
		x.Device = meta.Node
	}
	if meta.Model != "" {
		x.Model = meta.Model
	}
	if meta.Title != "" {
		x.Title = meta.Title
	}
	if x.Created.IsZero() {
		x.Created = meta.Created
	}
}

// ingest folds one agentd event into the store.
func (h *Hub) ingest(e agentd.Event) {
	h.ingestEvent(e, false)
}

func (h *Hub) ingestEvent(e agentd.Event, replay bool) {
	row := h.EnsureRow(e.Session)
	st := h.stateOf(e.Session, row)
	switch e.Kind {
	case agentd.EventPermission:
		var approval agentd.Approval
		if !replay && json.Unmarshal(e.Data, &approval) == nil {
			h.recapSaid(e.Session, st.cur)
			h.notifyApprovalDelegate(row, approval)
		}
	case agentd.EventResolved:
		var res agentd.Resolution
		if !replay && json.Unmarshal(e.Data, &res) == nil && res.ID != "" {
			h.forgetEscalation(res.ID) // escalated or not: nothing to keep once it ended
			h.forgetTold(res.ID)
		}
	case agentd.EventSession:
		var meta agentd.Meta
		if json.Unmarshal(e.Data, &meta) == nil {
			row, _ = h.db.UpdateSession(e.Session, func(x *store.Session) { fromMeta(x, meta) })
			h.recordCheckout(DeviceOf(row), meta)
		}
	case agentd.EventReady:
		var r struct {
			Model        string                `json:"model"`
			Capabilities acp.AgentCapabilities `json:"capabilities"`
		}
		if json.Unmarshal(e.Data, &r) == nil {
			h.mu.Lock()
			h.caps[e.Session] = r.Capabilities.LoadSession
			h.mu.Unlock()
			if r.Model != "" {
				st.model = r.Model
				_, _ = h.db.UpdateSession(e.Session, func(x *store.Session) { x.Model = r.Model })
			}
		}
	case agentd.EventConfig:
		// The model switched in place: the team's member row follows (F5).
		var cf agentd.ConfigEvent
		if json.Unmarshal(e.Data, &cf) == nil && cf.Model != "" {
			st.model = cf.Model
			row, _ = h.db.UpdateSession(e.Session, func(x *store.Session) { x.Model = cf.Model })
			if row.Team != "" {
				h.TeamEvent(row.Team, "member", row)
			}
		}
	case agentd.EventCheckpoint:
		var c struct{ N int }
		if json.Unmarshal(e.Data, &c) == nil && c.N > 0 {
			st.checkpoint = c.N
		}
	case agentd.EventPrompt:
		h.flushTurn(e.Session, "", e.Seq-1)
		var p agentd.PromptRecord
		_ = json.Unmarshal(e.Data, &p)
		if !p.Steered { // a steered prompt belongs to the turn that runs
			st.turn++
		}
		if p.Origin == "" && strings.TrimSpace(p.Text) != "" && !strings.HasPrefix(p.Text, "[Paddock ") {
			st.asked = p.Text
		}
		if !p.Steered && !replay {
			h.recapPrompt(e.Session, st.asked, e.Time)
		}
		msg := store.Message{Session: e.Session, Role: "user", Agent: row.Agent, Model: st.model, Checkpoint: st.checkpoint,
			Turn: st.turn, SeqFrom: e.Seq, SeqTo: e.Seq, Created: e.Time}
		if p.Context != "" {
			msg.Content = append(msg.Content, store.Block{Type: "context", Text: p.Context})
		}
		if p.Text != "" {
			msg.Content = append(msg.Content, store.Block{Type: "text", Text: p.Text})
		}
		for _, img := range p.Images {
			msg.Content = append(msg.Content, store.Block{Type: "image", Source: &store.Source{Type: "attachment", Hash: img.Hash, MediaType: img.Mime}})
			msg.Attachments = append(msg.Attachments, img.Hash)
			_ = h.db.PutAttachment(store.Attachment{Hash: img.Hash, Mime: img.Mime, Size: img.Size})
		}
		for _, f := range p.Files {
			msg.Content = append(msg.Content, store.Block{Type: "resource", Name: f})
		}
		if _, err := h.db.Append(msg); err != nil {
			h.log.Warn("store append", "err", err)
		}
		_, _ = h.db.UpdateSession(e.Session, func(x *store.Session) {
			x.ImportedSeq = e.Seq
			if x.Title == "" {
				x.Title = agentd.PromptTitle(p.Text)
			}
		})
	case agentd.EventUpdate:
		var n acp.SessionNotification
		if json.Unmarshal(e.Data, &n) != nil {
			return
		}
		h.ingestUpdate(e, row, st, n.Update)
	case agentd.EventTurnEnd:
		var end struct {
			StopReason string           `json:"stop_reason"`
			Error      string           `json:"error"`
			Usage      *acp.PromptUsage `json:"usage"`
		}
		_ = json.Unmarshal(e.Data, &end)
		if u := end.Usage; u != nil {
			// All input counts as input; what the cache gave, apart too.
			_ = h.db.AddTokens(e.Session, u.InputTokens+u.CachedReadTokens+u.CachedWriteTokens, u.OutputTokens, u.CachedReadTokens, u.CachedWriteTokens)
		}
		reason := end.StopReason
		if end.Error != "" {
			reason = "error: " + end.Error
		}
		turn := st.cur
		h.recapSaid(e.Session, turn)
		h.flushTurn(e.Session, reason, e.Seq)
		if !replay {
			h.autoReportOf(e.Session, st.asked, turn, reason) // autoreport.go
		}
		go h.afterTurn(e.Session)
	case agentd.EventStatus:
		var s struct {
			Status string `json:"status"`
		}
		if json.Unmarshal(e.Data, &s) == nil && s.Status != "" {
			// agentd keeps the status (docs/DESIGN-代码结构.md 六): the
			// store holds no copy to go stale; this only tells the team.
			h.TeamEvent(row.Team, "status", map[string]string{"session": e.Session, "name": row.Name, "status": s.Status})
			h.statusChanged(e.Session, s.Status)
			if !replay {
				h.tellDelegates() // a delegator free again answers what waited on the person meanwhile
			}
			switch s.Status {
			case agentd.StatusIdle:
				if replay {
					break
				}
				tasks, err := h.m.Tasks(context.Background(), row.ID)
				if err == nil {
					h.backgroundGone(row, tasks)
				} else if _, err := h.m.Session(row.ID); err != nil {
					h.backgroundGone(row, nil)
				}
			case agentd.StatusStopped, agentd.StatusExited, agentd.StatusError:
				h.backgroundGone(row, nil)
			}
		}
	}
}

func (h *Hub) cur(e agentd.Event, row store.Session, st *ingestState) *store.Message {
	if st.cur == nil {
		st.cur = &store.Message{Session: e.Session, Role: "assistant", Agent: row.Agent, Model: st.model, Turn: st.turn,
			SeqFrom: e.Seq, Created: e.Time}
		st.tools, st.results = map[string]int{}, map[string]int{}
	}
	st.cur.SeqTo = e.Seq
	return st.cur
}

func appendChunk(m *store.Message, typ, text string) {
	if n := len(m.Content); n > 0 && m.Content[n-1].Type == typ {
		if typ == "thinking" {
			m.Content[n-1].Thinking += text
		} else {
			m.Content[n-1].Text += text
		}
		return
	}
	b := store.Block{Type: typ}
	if typ == "thinking" {
		b.Thinking = text
	} else {
		b.Text = text
	}
	m.Content = append(m.Content, b)
}

func (h *Hub) ingestUpdate(e agentd.Event, row store.Session, st *ingestState, u acp.SessionUpdate) {
	switch u.Kind {
	case acp.UpdateAgentMessage:
		if u.Content != nil && u.Content.Type == acp.BlockText {
			appendChunk(h.cur(e, row, st), "text", u.Content.Text)
		} else if u.Content != nil && u.Content.Type == acp.BlockImage {
			m := h.cur(e, row, st)
			if a, err := h.dlv.saveB64(u.Content.Data, u.Content.MimeType); err == nil {
				m.Content = append(m.Content, store.Block{Type: "image", Source: &store.Source{Type: "attachment", Hash: a.Hash, MediaType: a.Mime}})
				m.Attachments = append(m.Attachments, a.Hash)
			}
		}
	case acp.UpdateAgentThought:
		if u.Content != nil {
			appendChunk(h.cur(e, row, st), "thinking", u.Content.Text)
		}
	case acp.UpdatePlan:
		done := 0
		for _, p := range u.Plan {
			if p.Status == "completed" {
				done++
			}
		}
		if len(u.Plan) == 0 {
			planNow.Delete(busKey{h, e.Session})
		} else {
			planNow.Store(busKey{h, e.Session}, [2]int{done, len(u.Plan)}) // the snapshot's Task.Step/Of (accept.go)
		}
	case acp.UpdateToolCall, acp.UpdateToolCallUpdate:
		tc := u.ToolCall
		if tc == nil || tc.ToolCallID == "" {
			return
		}
		m := h.cur(e, row, st)
		i, ok := st.tools[tc.ToolCallID]
		if !ok {
			m.Content = append(m.Content, store.Block{Type: "tool_use", ID: tc.ToolCallID})
			i = len(m.Content) - 1
			st.tools[tc.ToolCallID] = i
		}
		b := &m.Content[i]
		if tc.Title != "" {
			b.Name = tc.Title
			stepNow.Store(busKey{h, e.Session}, FirstLine(tc.Title, 80)) // the board's current step (accept.go)
		}
		if tc.Kind != "" {
			b.Kind = tc.Kind
		}
		if tc.Status != "" {
			b.Status = tc.Status
		}
		if len(tc.RawInput) > 0 {
			b.Input = tc.RawInput
		}
		for _, l := range tc.Locations {
			b.Paths = AddUnique(b.Paths, l.Path)
		}
		for _, c := range tc.Content {
			if c.Type == "diff" && c.Path != "" {
				b.Paths = AddUnique(b.Paths, c.Path)
				if b.Kind == "" {
					b.Kind = "edit" // a diff is a file written, whatever the agent called it
				}
			}
		}
		var images []acp.ContentBlock
		if text, imgs := toolText(tc.Content, tc.RawOutput); text != "" || len(imgs) > 0 {
			images = imgs
			for _, img := range imgs {
				_, _ = h.dlv.saveB64(img.Data, img.MimeType) // shown in the conversation whatever the call's end
			}
			j, ok := st.results[tc.ToolCallID]
			if !ok {
				m.Content = append(m.Content, store.Block{Type: "tool_result", ToolUseID: tc.ToolCallID})
				j = len(m.Content) - 1
				st.results[tc.ToolCallID] = j
				b = &m.Content[i]
			}
			if text != "" {
				if appended(tc.Meta) {
					text = m.Content[j].Content + text
					if len(text) > 16000 {
						text = "…" + strings.ToValidUTF8(text[len(text)-16000:], "")
					}
				}
				m.Content[j].Content = text
			}
			m.Content[j].IsError = b.Status == acp.ToolFailed
		}
		blk := *b
		if sub, ok := subagentOf(u.Raw, blk); ok {
			h.subagentNode(row, blk, sub, m)
		}
		if blk.Status == acp.ToolCompleted {
			h.dlv.detect(row, blk, images)
		}
	case acp.UpdateSubagent:
		if u.SessionID != "" {
			id := row.ID + ":" + u.SessionID
			prev, _ := h.db.Session(id)
			name, source := h.subagentNaming(row, id, prev, subagentName(subagentInfo{Description: u.Title}))
			_, _ = h.db.UpdateSession(id, func(x *store.Session) {
				x.Kind, x.Parent, x.Team, x.Role, x.Agent, x.Dir = store.KindSubagent, row.ID, row.Team, "subagent", row.Agent, row.Dir
				x.DelegatedBy = row.ID
				if name != "" {
					x.Name, x.NameSource = name, source
				}
				if u.Title != "" {
					x.Title = u.Title
				}
				if x.Status == "" {
					x.Status = "running"
				}
			})
			h.TeamEvent(row.Team, "subagent", map[string]string{"session": id, "parent": row.ID, "title": u.Title})
		}
	case acp.UpdateAsyncTaskSpawned, acp.UpdateAsyncTaskProgress, acp.UpdateAsyncTaskState:
		h.backgroundSubagent(row, u.Task)
	case acp.UpdateUsage:
		if u.Usage != nil {
			_ = h.db.SetUsage(store.Usage{Session: row.ID, Used: u.Usage.Used, Size: u.Usage.Size, Cost: u.Usage.Cost})
		}
	case acp.UpdateSessionInfo:
		// A title given to the session (a team agent's, after its task) is
		// not replaced by the agent's own.
		if meta, err := h.m.Session(row.ID); agentd.PromptTitle(u.Title) != "" && (err != nil || !meta.TitleKept) {
			_, _ = h.db.UpdateSession(row.ID, func(x *store.Session) { x.Title = u.Title })
		}
	}
}

// flushTurn stores the assistant message being assembled.
func (h *Hub) flushTurn(id, stop string, seq int64) {
	h.mu.Lock()
	st := h.state[id]
	h.mu.Unlock()
	if st == nil || st.cur == nil {
		return
	}
	m := *st.cur
	st.cur = nil
	m.StopReason = stop
	if seq > m.SeqTo {
		m.SeqTo = seq
	}
	if _, err := h.db.Append(m); err != nil {
		h.log.Warn("store append", "err", err)
		return
	}
	_, _ = h.db.UpdateSession(id, func(x *store.Session) {
		if seq > x.ImportedSeq {
			x.ImportedSeq = seq
		}
	})
	if row, err := h.db.Session(id); err == nil {
		h.deliverMessageImages(row, m)
	}
}

// toolText is the readable output of a tool call and any images in it.
func toolText(content []acp.ToolCallContent, raw json.RawMessage) (string, []acp.ContentBlock) {
	var parts []string
	var imgs []acp.ContentBlock
	for _, c := range content {
		switch c.Type {
		case "content":
			if c.Content == nil {
				continue
			}
			switch c.Content.Type {
			case acp.BlockText:
				parts = append(parts, c.Content.Text)
			case acp.BlockImage:
				imgs = append(imgs, *c.Content)
			case acp.BlockResource:
				if c.Content.Resource != nil {
					parts = append(parts, c.Content.Resource.Text)
				}
			}
		case "diff":
			parts = append(parts, "edited "+c.Path)
		case "terminal":
			parts = append(parts, "terminal "+c.TerminalID)
		}
	}
	if len(parts) == 0 && len(raw) > 0 && string(raw) != "null" {
		var s string
		if json.Unmarshal(raw, &s) == nil {
			parts = append(parts, s)
		} else {
			parts = append(parts, string(raw))
		}
	}
	text := strings.Join(parts, "\n")
	if len(text) > 16000 {
		text = text[:16000] + "\n…(truncated)"
	}
	return text, imgs
}

// appended reports whether a tool call update's text is more output to
// add (_meta.paddock.append, as the native Codex driver streams a
// command's) instead of all of it.
func appended(meta json.RawMessage) bool {
	var m struct {
		Paddock struct {
			Append bool `json:"append"`
		} `json:"paddock"`
	}
	return len(meta) > 0 && json.Unmarshal(meta, &m) == nil && m.Paddock.Append
}

func AddUnique(list []string, s string) []string {
	for _, x := range list {
		if x == s {
			return list
		}
	}
	return append(list, s)
}

// subagentInfo describes a sub-agent an agent opened itself.
type subagentInfo = subagent.Call

// subagentOf recognizes a tool call that runs a sub-agent by the rule the
// conversation's cards use too (internal/subagent).
func subagentOf(raw json.RawMessage, b store.Block) (subagentInfo, bool) {
	var meta struct {
		Meta struct {
			ClaudeCode struct {
				ToolName string `json:"toolName"`
			} `json:"claudeCode"`
		} `json:"_meta"`
	}
	_ = json.Unmarshal(raw, &meta)
	return subagent.Of(b.Name, b.Input, meta.Meta.ClaudeCode.ToolName)
}

func (h *Hub) subagentNode(row store.Session, b store.Block, info subagentInfo, m *store.Message) {
	id := row.ID + ":" + b.ID
	status := "running"
	switch b.Status {
	case acp.ToolCompleted:
		status = "done"
	case acp.ToolFailed:
		status = "error"
	}
	var result string
	if j, ok := h.stateResult(row.ID, b.ID); ok && j < len(m.Content) {
		result = m.Content[j].Content
	}
	prev, err := h.db.Session(id)
	isNew := errors.Is(err, store.ErrNotFound)
	if subagent.Launched(result) || prev.Origin == "background" {
		// sent to the background: its call returns at once, saying only
		// that it started; it runs on until its task ends
		// (backgroundSubagent)
		result = ""
		if b.Status != acp.ToolFailed {
			status = FirstNonEmpty(prev.Status, "running")
		}
	}
	status = settledStatus(prev.Status, status)
	name, source := h.subagentNaming(row, id, prev, subagentName(info))
	x, _ := h.db.UpdateSession(id, func(x *store.Session) {
		x.Kind, x.Parent, x.Team, x.Role, x.Agent, x.Model, x.Dir = store.KindSubagent, row.ID, row.Team, "subagent", row.Agent, row.Model, row.Dir
		x.Title, x.ToolCall, x.Status = info.Description, b.ID, status
		if x.Origin != "background" {
			x.Origin = "subagent"
		}
		if name != "" {
			x.Name, x.NameSource = name, source
		}
		x.DelegatedBy = row.ID
		if t := info.Prompt; t != "" || !info.Placeholder {
			x.TaskText = Truncate(FirstNonEmpty(t, info.Description), 4000)
		}
		if result != "" {
			x.ReportSummary = FirstLine(result, 400)
		}
	})
	if name != "" && !isNew && prev.Name != name {
		h.TeamEvent(row.Team, "renamed", map[string]string{"session": id, "name": name, "previous": prev.Name, "name_source": source})
	}
	if isNew || prev.Status != x.Status {
		h.TeamEvent(row.Team, "subagent", map[string]string{"session": id, "parent": row.ID, "name": x.Name, "title": info.Description, "status": status})
	}
}

// settledStatus is the status a sub-agent takes: one that has ended
// (done, error, stopped) is never running again, so its parent's
// conversation played once more (a resume, a reconnect) leaves it ended.
func settledStatus(prev, next string) string {
	if next == "running" && subagentEnded(prev) {
		return prev
	}
	return next
}

func subagentEnded(status string) bool {
	return status == "done" || status == "error" || status == "stopped"
}

// backgroundSubagent follows a sub-agent sent to the background (Claude
// Code's Agent tool with run_in_background) by the async task its call
// started: running until the task ends, then done or failed with the
// task's summary as its report.
func (h *Hub) backgroundSubagent(row store.Session, t *acp.AsyncTask) {
	if t == nil || t.ToolCallID == "" {
		return
	}
	id := row.ID + ":" + t.ToolCallID
	prev, err := h.db.Session(id)
	if err != nil || prev.Kind != store.KindSubagent {
		return
	}
	status := "running"
	switch t.State {
	case acp.TaskCompleted:
		status = "done"
	case acp.TaskFailed:
		status = "error"
	case acp.TaskStopped:
		status = "stopped"
	}
	status = settledStatus(prev.Status, status)
	x, _ := h.db.UpdateSession(id, func(x *store.Session) {
		x.Origin, x.Status = "background", status
		if t.Summary != "" {
			x.ReportSummary = FirstLine(t.Summary, 400)
		}
	})
	if prev.Status != x.Status {
		h.TeamEvent(row.Team, "subagent", map[string]string{"session": id, "parent": row.ID, "name": x.Name, "title": x.Title, "status": status})
	}
}

// backgroundGone stops unfinished children without a live background task.
func (h *Hub) backgroundGone(row store.Session, tasks []agentd.BackgroundTask) {
	live := make(map[string]bool)
	for _, task := range tasks {
		if task.Status == agentd.TaskRunning || task.Status == agentd.TaskPaused {
			if task.ToolCall == "" {
				return // cannot tell which child this task belongs to
			}
			live[task.ToolCall] = true
		}
	}
	kids, _ := h.db.Children(row.ID)
	for _, k := range kids {
		if k.Kind != store.KindSubagent || k.Status != "running" || live[k.ToolCall] {
			continue
		}
		_, _ = h.db.UpdateSession(k.ID, func(x *store.Session) { x.Status = "stopped" })
		h.TeamEvent(row.Team, "subagent", map[string]string{"session": k.ID, "parent": row.ID, "name": k.Name, "title": k.Title, "status": "stopped"})
	}
}

func (h *Hub) stateResult(session, tool string) (int, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.state[session]
	if st == nil {
		return 0, false
	}
	j, ok := st.results[tool]
	return j, ok
}

// taskLine is a task from its first line that says something: Paddock's
// own markers ("[Paddock workflow … · event 1]") are skipped.
func taskLine(task string) string {
	t := strings.TrimSpace(task)
	for strings.HasPrefix(t, "[Paddock") {
		_, rest, ok := strings.Cut(t, "\n")
		if !ok || strings.TrimSpace(rest) == "" {
			return t
		}
		t = strings.TrimSpace(rest)
	}
	return t
}

func FirstLine(s string, max int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > max {
		s = string(r[:max]) + "…"
	}
	return s
}
