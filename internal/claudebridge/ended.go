package claudebridge

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"paddock/internal/translate"
)

// A run waiting on the agent's tool results that ends first (let go for
// room, superseded, kept past WaitKeep, its conversation dropped) keeps
// its session on disk a while (magpie's claude_ended.go): the results that
// come after find no run, and were each told the whole conversation by a
// new Claude Code, all of it written to the cache again. The session as
// Claude Code wrote it, as far as the reply that made the calls, is the
// conversation as Anthropic's cache has it: a copy of it is cut after the
// line holding the calls (magpie's cutAfter, cutSessionWhere), resumed
// (claude --resume), and told only the messages after the reply, the
// results among them (magpie's branch, renderClaudeTurn). Each request
// that brings the results (a client's forks) gets a copy of its own, so
// the kept file is never written again.
//
// A session is kept for endedKeep, at most endedMost of them; one is taken
// only by a request whose conversation before the reply is the one the
// run answered (hist).

const endedMost = 16

var endedKeep = time.Hour

// histKey is the conversation a reply answers, as compared when its tool
// results come: with no whitespace, as replyWords compares replies.
func histKey(msgs []translate.Message) string {
	b, _ := json.Marshal(msgs)
	return hashOf(replyWords(string(b)))
}

// endedLocked is what to keep of r, waiting on tool results as it ends;
// nil when its session can't be branched: r.mu is held. Its session's
// files are then kept as it ends.
func (r *run) endedLocked() *suspended {
	if r.state != stWaiting || r.hist == "" || len(r.lastIDs) == 0 {
		return nil
	}
	sid, projects, keep := r.sessionLocked()
	if sid == "" {
		return nil
	}
	keep()
	ids := map[string]bool{}
	for id := range r.lastIDs {
		ids[id] = true
	}
	return &suspended{sid: sid, projects: projects, dir: r.dir, model: r.model, effort: r.effort, fast: r.fast, thinkOff: r.thinkOff,
		sysHash: r.sysHash, toolsHash: r.toolsHash, web: r.web, at: time.Now(), ids: ids, hist: r.hist, print: !r.tui}
}

// sessionLocked is r's session, where its transcript is, and what keeps
// its files as the run ends; "" when it keeps none. r.mu is held.
func (r *run) sessionLocked() (sid, projects string, keep func()) {
	switch p := r.proc.(type) {
	case *tuiProc:
		if p.sid != "" {
			return p.sid, p.projects, func() { p.keep.Store(true) }
		}
	case *printProc:
		if p.sid != "" {
			return p.sid, p.projects, func() { p.keep.Store(true) }
		}
	}
	return "", "", nil
}

// waitOut ends a run kept waiting on tool results too long, keeping its
// session for the results should they come after all.
func (r *run) waitOut() {
	r.b.mu.Lock()
	r.mu.Lock()
	if r.state != stWaiting {
		r.mu.Unlock()
		r.b.mu.Unlock()
		return
	}
	s := r.endedLocked()
	r.state = stDead
	r.stopTimer()
	r.b.recordStopLocked(r.session, "wait expired")
	r.mu.Unlock()
	r.b.mu.Unlock()
	r.b.keepEnded(s)
	if r.proc != nil {
		r.proc.Kill()
	}
}

// keepEnded keeps s for endedKeep, the oldest let go past endedMost.
func (b *Bridge) keepEnded(s *suspended) {
	if s == nil {
		return
	}
	var drop []*suspended
	b.mu.Lock()
	if old := b.ended[s.sid]; old != nil && old.timer != nil {
		old.timer.Stop()
	}
	b.ended[s.sid] = s
	s.timer = time.AfterFunc(endedKeep, func() { b.dropEnded(s) })
	for len(b.ended) > endedMost {
		var oldest *suspended
		for _, o := range b.ended {
			if oldest == nil || o.at.Before(oldest.at) {
				oldest = o
			}
		}
		oldest.timer.Stop()
		delete(b.ended, oldest.sid)
		drop = append(drop, oldest)
	}
	b.mu.Unlock()
	for _, o := range drop {
		o.drop()
	}
	b.opt.Log.Debug("claude bridge: a waiting run ended; its session is kept for its tool results", "account", accountName(s.dir))
}

func (b *Bridge) dropEnded(s *suspended) {
	b.mu.Lock()
	mine := b.ended[s.sid] == s
	if mine {
		delete(b.ended, s.sid)
	}
	b.mu.Unlock()
	if mine {
		s.drop()
	}
}

// dropAllEnded removes every kept session (Close).
func (b *Bridge) dropAllEnded() {
	b.mu.Lock()
	all := b.ended
	b.ended = map[string]*suspended{}
	b.mu.Unlock()
	for _, s := range all {
		s.timer.Stop()
		s.drop()
	}
}

// findEnded is a branch of the kept session whose calls t's tool results
// answer, with the messages to tell it; nil when there is none, the
// conversation before the reply isn't the one its run answered, or its
// copy can't be cut.
func (b *Bridge) findEnded(t Turn) (*suspended, []translate.Message) {
	msgs := t.Req.Messages
	i := len(msgs)
	for i > 0 && msgs[i-1].Role != "assistant" {
		i--
	}
	if i == 0 || i == len(msgs) {
		return nil, nil
	}
	k := i
	for k > 0 && msgs[k-1].Role == "assistant" {
		k--
	}
	var results []string
	var tail []translate.Message
	for _, m := range msgs[i:] {
		var content []translate.Block
		for _, blk := range m.Content {
			if isTailResult(m, blk) {
				results = append(results, blk.ToolUseID)
				content = append(content, blk)
				continue
			}
			content = appendTailBlock(content, m.Role, blk)
		}
		if len(content) > 0 {
			tail = append(tail, translate.Message{Role: "user", Content: content})
		}
	}
	if len(results) == 0 {
		return nil, nil
	}
	hist, sys, tools, web := histKey(msgs[:k]), hashOf(systemText(t.Req)), toolsKey(t.Req.Tools), webSearchTool(t.Req.Tools)
	print := !b.interactive() || t.print != ""
	b.mu.Lock()
	var found *suspended
	for _, s := range b.ended {
		ok := s.dir == t.ConfigDir && s.model == t.runModel() && s.thinkOff == t.thinkOff() && s.fast == t.Fast && s.sysHash == sys && s.toolsHash == tools &&
			s.web == web && s.hist == hist && s.print == print
		for _, id := range results {
			ok = ok && s.ids[id]
		}
		if ok && (found == nil || s.at.After(found.at)) {
			found = s
		}
	}
	b.mu.Unlock()
	if found == nil {
		return nil, nil
	}
	sid, err := cutSession(found.projects, found.sid, found.ids)
	if err != nil {
		b.opt.Log.Info("claude bridge: the session of the run that waited on the tool results couldn't be cut", "err", err)
		return nil, nil
	}
	c := *found
	c.sid, c.branch, c.timer, c.at = sid, true, nil, time.Now()
	return &c, tail
}

// cutSession copies session sid as far as the last assistant line holding
// one of the calls ids, under a new session id of its own; it returns that
// id. A line half written is no line.
func cutSession(projects, sid string, ids map[string]bool) (string, error) {
	f := sessionFile(projects, sid)
	if f == "" {
		return "", errors.New("the session's transcript is gone")
	}
	b, err := os.ReadFile(f)
	if err != nil {
		return "", err
	}
	end := cutAfterCalls(b, ids)
	if end <= 0 {
		return "", errors.New("the calls aren't in the session's transcript")
	}
	id := newSessionID()
	lines := bytes.ReplaceAll(b[:end], []byte(`"sessionId":"`+sid+`"`), []byte(`"sessionId":"`+id+`"`))
	path := filepath.Join(filepath.Dir(f), id+".jsonl")
	if err := os.WriteFile(path, lines, 0o600); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return id, nil
}

// cutAfterCalls is where in a session's lines b the last whole assistant
// line holding one of the calls ids ends, -1 when none does.
func cutAfterCalls(b []byte, ids map[string]bool) int {
	end := -1
	for at := 0; at < len(b); {
		nl := bytes.IndexByte(b[at:], '\n')
		if nl < 0 {
			break
		}
		line := b[at : at+nl]
		at += nl + 1
		holds := false
		for id := range ids {
			if bytes.Contains(line, []byte(`"id":"`+id+`"`)) {
				holds = true
				break
			}
		}
		if !holds {
			continue
		}
		var l struct {
			Type        string `json:"type"`
			IsSidechain bool   `json:"isSidechain"`
		}
		if json.Unmarshal(line, &l) == nil && l.Type == "assistant" && !l.IsSidechain {
			end = at
		}
	}
	return end
}

// branchReason is the start reason of a run branched off a kept session.
const branchReason = "branched from an ended waiting run's session"
