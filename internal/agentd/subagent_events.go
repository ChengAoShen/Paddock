package agentd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/native/claude"
	"paddock/internal/providers"
	"paddock/internal/subagent"
)

// A sub-agent's own conversation. A sub-agent an agent's program runs
// itself (Claude Code's Task and Agent tools, Codex's spawned agents, any
// program's spawn tool: internal/subagent) has no session of its own: it
// is the tool call of its parent that started it, and the Hub names it
// "<parent>:<tool call>" (internal/team ingest.go). Its events are served
// as if it had a session (GET /v1/sessions/<parent>:<call>/events), made
// from what its parent's program keeps of it:
//
//   - Claude Code writes each sub-agent's whole conversation to a file of
//     its own (native/claude transcript.go): its prompt, replies, thinking,
//     tool calls and their results. That file is read, as it grows.
//   - Every other program (and Claude Code when that file is not found)
//     sends the sub-agent's tool calls in its parent's stream, linked to
//     the call that started it (_meta.claudeCode.parentToolUseId,
//     _meta.paddock.parentToolCallId), and its words as subagent_update
//     (Codex's spawned agents, from their threads; Claude Code's when it
//     forwards them). Those are taken out of the parent's events.
//
// Either way it reads as a conversation: a prompt (its task), what it did
// and said, its final message (the call's result) and the turn's end once
// the sub-agent has ended. The events are made again for each reader, in
// the same order and with the same numbers, so a reader goes on from the
// last one it has (?since=). Nothing is stored twice: the parent's log and
// the program's file are the record; the sub-agent's row in the Hub's
// store (its name, status, summary) stays the one place it is listed.

// subagentFileWait is how long a running Claude Code sub-agent's
// conversation waits for its file before it is made from the parent's
// stream instead.
const subagentFileWait = 10 * time.Second

// subagentPoll is how often a running sub-agent's file is read again.
var subagentPoll = time.Second

// claudeHomes are the Claude Code homes a session's sub-agents' files may
// be in: the account's it runs on, and the default one, which every
// account's shares its projects with (providers.ShareHistory).
var claudeHomes = func(meta Meta) []string {
	var homes []string
	if a := meta.Account; a != nil && a.Home != "" {
		homes = append(homes, a.Home)
	}
	return append(homes, providers.DefaultHome("claude"))
}

// SubagentID is the id the Hub gives the sub-agent that tool call call of
// session parent runs.
func SubagentID(parent, call string) string { return parent + ":" + call }

// subagentOf splits a sub-agent's id into its parent session and call;
// false for any other id. Session ids have no ":" (a call's id may: a
// Codex thread's item is "<thread>:<item>").
func (m *Manager) subagentOf(id string) (parent, call string, ok bool) {
	parent, call, ok = strings.Cut(id, ":")
	if !ok || parent == "" || call == "" {
		return "", "", false
	}
	if m.get(parent) != nil || m.remote(parent) != nil {
		return parent, call, true
	}
	if _, err := m.store.Load(parent); err == nil {
		return parent, call, true
	}
	return "", "", false
}

// subagentEvents is EventsFrom for a sub-agent: its conversation's events
// after since, then the new ones while its parent runs.
func (m *Manager) subagentEvents(ctx context.Context, parent, call string, since int64) (<-chan Event, int64, error) {
	id := SubagentID(parent, call)
	if r := m.remote(parent); r != nil {
		ch, err := r.Events(ctx, id, since)
		return ch, -1, err
	}
	meta, err := m.Session(parent)
	if err != nil {
		return nil, -1, err
	}
	f := newSubFeed(id, call, meta)
	s := m.get(parent)
	// The parent's log is read a line at a time (it is tens of MB at
	// times): what was logged up to upTo, outside its lock; then, while
	// it runs, subscribe gives what came after, with nothing lost.
	upTo, err := m.store.LastSeq(parent)
	if err != nil {
		return nil, -1, err
	}
	if err := m.store.EachEvent(parent, 0, func(e Event) bool {
		if e.Seq > upTo {
			return false
		}
		f.parentEvent(e)
		return true
	}); err != nil {
		return nil, -1, err
	}
	var live chan Event
	if s != nil {
		var past []Event
		past, live, _, err = s.subscribe(upTo)
		if err != nil {
			return nil, -1, err
		}
		for _, e := range past {
			f.parentEvent(e)
		}
	}
	if live == nil {
		f.parentGone()
	}
	f.step(time.Now(), true)
	first := f.take()
	backlog := since
	if n := len(first); n > 0 {
		backlog = max(backlog, first[n-1].Seq)
	}
	out := make(chan Event, 64)
	go func() {
		defer close(out)
		if live != nil {
			defer s.unsubscribe(live)
		}
		send := func(evs []Event) bool {
			for _, e := range evs {
				if e.Seq <= since {
					continue
				}
				select {
				case out <- e:
				case <-ctx.Done():
					return false
				}
			}
			return true
		}
		if !send(first) || live == nil {
			return
		}
		tick := time.NewTicker(subagentPoll)
		defer tick.Stop()
		for {
			poll := false
			select {
			case e, ok := <-live:
				if !ok {
					f.parentGone()
					f.step(time.Now(), true)
					send(f.take())
					return
				}
				f.parentEvent(e)
			case <-tick.C:
				poll = true
			case <-ctx.Done():
				return
			}
			f.step(time.Now(), poll)
			if !send(f.take()) {
				return
			}
		}
	}()
	return out, backlog, nil
}

// How a sub-agent's conversation is made: not decided yet (a Claude Code
// sub-agent whose file is not there yet), from its file, or from its
// parent's stream.
const (
	feedWait = iota
	feedFile
	feedStream
)

// subFeed makes one sub-agent's events from its parent's and its file.
type subFeed struct {
	id, call string
	meta     Meta
	claude   bool // its parent is Claude Code: look for its file
	mode     int

	// what the parent's events tell of the call
	seen       bool
	started    time.Time
	title      string
	input      json.RawMessage
	toolName   string
	background bool
	ended      bool
	endState   string // done, error, stopped
	final      string // the call's result: the sub-agent's last message
	endTime    time.Time

	// the events made from the parent's stream, kept until the mode is
	// known; children are the calls that are the sub-agent's (or theirs)
	stream   []Event
	children map[string]bool
	said     int // messages it said (their ids)
	prompted bool

	// its file
	file string
	off  int64
	tr   *claude.Transcript

	seq      int64
	out      []Event
	emitted  int    // of stream, in feedStream
	lastSaid string // the text said since its last tool call (feedFile and feedStream)
	closed   bool   // its end is told
	lastTime time.Time
}

func newSubFeed(id, call string, meta Meta) *subFeed {
	return &subFeed{id: id, call: call, meta: meta, claude: meta.Agent == "claude", children: map[string]bool{}}
}

// take hands out the events made since the last take.
func (f *subFeed) take() []Event {
	out := f.out
	f.out = nil
	return out
}

// emit numbers an event and puts it out.
func (f *subFeed) emit(e Event) {
	f.seq++
	e.Seq, e.Session = f.seq, f.id
	if e.Time.IsZero() {
		e.Time = f.lastTime
	}
	f.lastTime = e.Time
	if e.Kind == EventUpdate {
		f.track(e.Data)
	}
	f.out = append(f.out, e)
}

// track keeps the text said since the last tool call: the final message
// is not told again when the sub-agent said it already.
func (f *subFeed) track(data json.RawMessage) {
	var n struct {
		Update struct {
			Kind    string `json:"sessionUpdate"`
			Content struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	_ = json.Unmarshal(data, &n)
	switch n.Update.Kind {
	case acp.UpdateAgentMessage:
		f.lastSaid += n.Update.Content.Text
	case acp.UpdateToolCall:
		f.lastSaid = ""
	}
}

// update is an update event's data: the ACP notification of raw.
func (f *subFeed) update(raw json.RawMessage) json.RawMessage {
	b, _ := json.Marshal(map[string]any{"sessionId": f.id, "update": raw})
	return b
}

// parentEvent takes one of the parent's events.
func (f *subFeed) parentEvent(e Event) {
	switch e.Kind {
	case EventUpdate:
		var n struct {
			Update json.RawMessage `json:"update"`
		}
		if json.Unmarshal(e.Data, &n) != nil || len(n.Update) == 0 {
			return
		}
		f.parentUpdate(e, n.Update)
	case EventTurnEnd:
		// A call still going when its parent's turn ended was cut off,
		// unless it went on in the background.
		if f.seen && !f.background {
			f.end(e.Time, "stopped", "")
		}
	case EventStatus:
		var s struct {
			Status string `json:"status"`
		}
		_ = json.Unmarshal(e.Data, &s)
		switch s.Status {
		case StatusStopped, StatusExited, StatusError:
			if f.seen {
				f.end(e.Time, "stopped", "")
			}
		}
	}
}

// parentGone: the parent no longer runs, nor does any sub-agent of it.
func (f *subFeed) parentGone() {
	if f.seen {
		f.end(f.lastSeen(), "stopped", "")
	}
}

func (f *subFeed) lastSeen() time.Time {
	if !f.lastTime.IsZero() {
		return f.lastTime
	}
	return f.started
}

// parentUpdate takes one of the parent's session updates.
func (f *subFeed) parentUpdate(e Event, raw json.RawMessage) {
	var u struct {
		Kind       string          `json:"sessionUpdate"`
		ToolCallID string          `json:"toolCallId"`
		Title      string          `json:"title"`
		Status     string          `json:"status"`
		RawInput   json.RawMessage `json:"rawInput"`
		Content    []struct {
			Type    string `json:"type"`
			Content *struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"content"`
		Meta    json.RawMessage `json:"_meta"`
		Message string          `json:"message"`
		Thought string          `json:"thought"`
		// async tasks
		AsyncTaskID string `json:"asyncTaskId"`
		State       string `json:"state"`
		Summary     string `json:"summary"`
	}
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	switch u.Kind {
	case acp.UpdateToolCall, acp.UpdateToolCallUpdate:
		if u.ToolCallID == f.call {
			f.callUpdate(e.Time, u.Title, u.Status, u.RawInput, u.Meta, func() string {
				var parts []string
				for _, c := range u.Content {
					if c.Content != nil && c.Content.Type == acp.BlockText {
						parts = append(parts, c.Content.Text)
					}
				}
				return strings.Join(parts, "\n")
			}())
			return
		}
		p := parentLink(u.Meta)
		if p != f.call && !f.children[p] && !f.children[u.ToolCallID] {
			return
		}
		f.children[u.ToolCallID] = true
		f.seenAt(e.Time)
		f.promptFirst(e.Time)
		if p == f.call {
			raw = unlinked(raw)
		}
		f.stream = append(f.stream, Event{Time: e.Time, Kind: EventUpdate, Data: f.update(raw)})
	case acp.UpdateSubagent:
		if u.ToolCallID != f.call {
			return
		}
		f.seenAt(e.Time)
		f.promptFirst(e.Time)
		if t := strings.TrimSpace(u.Thought); t != "" {
			b, _ := json.Marshal(map[string]any{"sessionUpdate": acp.UpdateAgentThought, "content": acp.TextBlock(t)})
			f.stream = append(f.stream, Event{Time: e.Time, Kind: EventUpdate, Data: f.update(b)})
		}
		if t := strings.TrimSpace(u.Message); t != "" {
			f.said++
			b, _ := json.Marshal(map[string]any{"sessionUpdate": acp.UpdateAgentMessage, "content": acp.TextBlock(t),
				"_meta": map[string]any{"paddock": map[string]any{"message": "said-" + strconv.Itoa(f.said)}}})
			f.stream = append(f.stream, Event{Time: e.Time, Kind: EventUpdate, Data: f.update(b)})
		}
	case acp.UpdateAsyncTaskSpawned, acp.UpdateAsyncTaskProgress, acp.UpdateAsyncTaskState:
		if u.ToolCallID != f.call || !f.seen {
			return
		}
		f.background = true
		if st := u.State; acp.TaskEnded(st) {
			end := "done"
			switch st {
			case acp.TaskFailed:
				end = "error"
			case acp.TaskStopped:
				end = "stopped"
			}
			f.end(e.Time, end, u.Summary)
		}
	}
}

// callUpdate takes an update of the call that runs the sub-agent.
func (f *subFeed) callUpdate(t time.Time, title, status string, input, meta json.RawMessage, result string) {
	f.seenAt(t)
	if title != "" {
		f.title = title
	}
	if len(input) > 0 && string(input) != "null" {
		f.input = input
	}
	if name := toolNameOf(meta); name != "" {
		f.toolName = name
	}
	f.promptFirst(t)
	switch status {
	case acp.ToolCompleted, acp.ToolFailed:
		if subagent.Launched(result) {
			f.background = true // its task ends it
			return
		}
		end := "done"
		if status == acp.ToolFailed {
			end = "error"
		}
		f.end(t, end, result)
	}
}

func (f *subFeed) seenAt(t time.Time) {
	if !f.seen {
		f.seen, f.started = true, t
	}
}

// promptFirst puts the sub-agent's task first among the events made from
// the parent's stream, once.
func (f *subFeed) promptFirst(t time.Time) {
	if f.prompted {
		return
	}
	call, _ := subagent.Of(f.title, f.input, f.toolName)
	text := strings.TrimSpace(call.Prompt)
	if text == "" && !call.Placeholder {
		text = call.Description
	}
	if text == "" {
		return // its input is not complete yet
	}
	f.prompted = true
	b, _ := json.Marshal(PromptRecord{Text: text})
	f.stream = append(f.stream, Event{Time: t, Kind: EventPrompt, Data: b})
}

// end records how the sub-agent ended, once.
func (f *subFeed) end(t time.Time, state, final string) {
	if f.ended {
		return
	}
	f.ended, f.endState, f.endTime = true, state, t
	f.final = finalText(final)
	f.promptFirst(t)
}

// step makes what is known now into events: the mode once it can be
// told, the file's new lines when poll is set (reading it is kept to once
// a poll), and the end once all before it is out.
func (f *subFeed) step(now time.Time, poll bool) {
	if f.mode == feedWait && f.seen {
		switch {
		case !f.claude:
			f.mode = feedStream
		case poll:
			if path := claude.SubagentFile(claudeHomes(f.meta), f.meta.Dir, f.meta.ACPSession, f.call); path != "" {
				f.mode, f.file, f.tr = feedFile, path, claude.NewTranscript(f.meta.Dir)
			} else if f.ended || now.Sub(f.started) > subagentFileWait {
				f.mode = feedStream
			}
		}
	}
	switch f.mode {
	case feedStream:
		for ; f.emitted < len(f.stream); f.emitted++ {
			f.emit(f.stream[f.emitted])
		}
	case feedFile:
		if poll || f.ended {
			f.readFile()
		}
		if poll && !f.ended && f.finished() {
			// sent to the background where nothing tells its end (Claude
			// Code's ACP adapter): its file says it finished
			f.readFile()
			f.end(f.lastSeen(), "done", "")
		}
	}
	if f.ended && !f.closed && f.mode != feedWait {
		f.closed = true
		f.tell()
	}
}

// tell tells the sub-agent's end: its final message, unless it said it
// already, and the end of its turn.
func (f *subFeed) tell() {
	t := f.endTime
	if f.seq == 0 {
		// nothing came of it: its task, at least
		f.promptFirst(t)
		for _, e := range f.stream {
			if e.Kind == EventPrompt {
				f.emit(e)
			}
		}
	}
	said := strings.TrimSpace(f.lastSaid)
	if f.final != "" && (said == "" || !strings.Contains(f.final, said)) {
		b, _ := json.Marshal(map[string]any{"sessionUpdate": acp.UpdateAgentMessage, "content": acp.TextBlock(f.final),
			"_meta": map[string]any{"paddock": map[string]any{"message": "final"}}})
		f.emit(Event{Time: t, Kind: EventUpdate, Data: f.update(b)})
	}
	end := map[string]any{"stop_reason": "end_turn"}
	switch f.endState {
	case "stopped":
		end["stop_reason"] = "cancelled"
	case "error":
		end["error"] = "The sub-agent failed"
	}
	b, _ := json.Marshal(end)
	f.emit(Event{Time: t, Kind: EventTurnEnd, Data: b})
	b, _ = json.Marshal(map[string]string{"status": StatusIdle})
	f.emit(Event{Time: t, Kind: EventStatus, Data: b})
}

// readFile reads the file's lines written since the last read (a line
// still being written waits for its end).
func (f *subFeed) readFile() {
	fh, err := os.Open(f.file)
	if err != nil {
		return
	}
	defer fh.Close()
	if _, err := fh.Seek(f.off, io.SeekStart); err != nil {
		return
	}
	r := bufio.NewReaderSize(fh, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return // the rest is not a whole line yet
		}
		f.off += int64(len(line))
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		en := f.tr.Line(line)
		t := en.Time
		if t.IsZero() {
			t = f.lastTime
		}
		if en.Prompt != "" {
			b, _ := json.Marshal(PromptRecord{Text: en.Prompt})
			f.emit(Event{Time: t, Kind: EventPrompt, Data: b})
		}
		for _, u := range en.Updates {
			f.emit(Event{Time: t, Kind: EventUpdate, Data: f.update(u)})
		}
	}
}

// parentLink is the call a tool call's _meta says it belongs to.
func parentLink(meta json.RawMessage) string {
	if len(meta) == 0 {
		return ""
	}
	var m struct {
		ClaudeCode struct {
			Parent string `json:"parentToolUseId"`
		} `json:"claudeCode"`
		Paddock struct {
			Parent string `json:"parentToolCallId"`
		} `json:"paddock"`
	}
	_ = json.Unmarshal(meta, &m)
	if m.ClaudeCode.Parent != "" {
		return m.ClaudeCode.Parent
	}
	return m.Paddock.Parent
}

// toolNameOf is _meta.claudeCode.toolName.
func toolNameOf(meta json.RawMessage) string {
	var m struct {
		ClaudeCode struct {
			ToolName string `json:"toolName"`
		} `json:"claudeCode"`
	}
	_ = json.Unmarshal(meta, &m)
	return m.ClaudeCode.ToolName
}

// unlinked is a tool call update without the link to the sub-agent's
// call: in the sub-agent's own conversation it is a call of its own.
func unlinked(raw json.RawMessage) json.RawMessage {
	var u map[string]json.RawMessage
	if json.Unmarshal(raw, &u) != nil {
		return raw
	}
	var meta map[string]map[string]json.RawMessage
	if json.Unmarshal(u["_meta"], &meta) != nil {
		return raw
	}
	delete(meta["claudeCode"], "parentToolUseId")
	delete(meta["paddock"], "parentToolCallId")
	u["_meta"], _ = json.Marshal(meta)
	b, err := json.Marshal(u)
	if err != nil {
		return raw
	}
	return b
}

// finished: the file's meta says the sub-agent finished.
func (f *subFeed) finished() bool {
	b, err := os.ReadFile(strings.TrimSuffix(f.file, ".jsonl") + ".meta.json")
	if err != nil {
		return false
	}
	var m struct {
		Finished bool `json:"finished"`
	}
	return json.Unmarshal(b, &m) == nil && m.Finished
}

// finalText is a sub-agent call's result as its last message: without
// what Claude Code adds after it for the agent that called it (the
// sub-agent's id, to resume it, and its usage).
func finalText(s string) string {
	if i := strings.Index(s, "<usage>"); i >= 0 {
		if j := strings.Index(s[i:], "</usage>"); j >= 0 {
			s = s[:i] + s[i+j+len("</usage>"):]
		}
	}
	lines := strings.Split(s, "\n")
	keep := lines[:0]
	for _, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l), "agentId: ") {
			keep = append(keep, l)
		}
	}
	return strings.TrimSpace(strings.Join(keep, "\n"))
}
