package team

import (
	"context"
	"fmt"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// ---- briefing ----

func (s *secretary) briefsWithin(now time.Time, d time.Duration) int {
	n := 0
	for _, t := range s.briefs {
		if now.Sub(t) < d {
			n++
		}
	}
	return n
}

// attention is what needs the person now, by key: waiting approvals,
// unread messages to them, agents ended in error. The secretary's own
// requests and messages are never in it.
func (h *Hub) attention(self string) []briefItem {
	var out []briefItem
	for _, a := range h.m.Approvals() {
		if a.Session == self {
			continue
		}
		what := firstNonEmpty(a.Command, a.Title, a.Tool, a.Type)
		line := fmt.Sprintf("approval %s from %s: %s", a.ID, firstNonEmpty(a.Name, a.AgentName, a.Session), secClip(what, 200))
		if a.Type == agentd.ApprovalQuestion && a.Question != nil {
			line = fmt.Sprintf("question %s from %s: %s", a.ID, firstNonEmpty(a.Name, a.AgentName, a.Session), secClip(a.Question.Message, 200))
		}
		if a.Type == agentd.ApprovalMode && a.Mode != nil {
			line = fmt.Sprintf("mode request %s from %s: %s", a.ID, firstNonEmpty(a.Name, a.AgentName, a.Session), a.Mode.Mode)
		}
		if len(a.Danger) > 0 {
			line += " (flagged dangerous)"
		}
		out = append(out, briefItem{"a:" + a.ID, line})
	}
	if msgs, err := h.db.Inbox(store.ToHuman, true); err == nil {
		for _, m := range msgs {
			if m.From == self || !forPerson(m) {
				continue
			}
			out = append(out, briefItem{fmt.Sprintf("m:%d", m.ID), fmt.Sprintf("message %d to the person from %s: %s", m.ID,
				firstNonEmpty(m.FromName, h.nameOf(m.From)), secClip(m.Text, 200))})
		}
	}
	for _, m := range h.secAgents(self) {
		if m.Status == agentd.StatusError {
			out = append(out, briefItem{"e:" + m.ID + "@" + m.Updated.Format(time.RFC3339Nano),
				fmt.Sprintf("agent %s (%s) ended in error: %s", firstNonEmpty(h.nameOf(m.ID), m.Title), m.ID, secClip(m.Error, 200))})
		}
	}
	return out
}

// briefLoop looks at what needs the person every tick and briefs the
// secretary.
func (h *Hub) briefLoop() {
	defer close(h.sec.stopped)
	t := time.NewTicker(h.sec.tick)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
		}
		h.briefOnce(time.Now())
	}
}

// briefOnce is one look; it returns whether a briefing was sent.
func (h *Hub) briefOnce(now time.Time) bool {
	r := h.secRecord()
	items := h.attention(r.Session)
	s := h.sec
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := map[string]bool{}
	for _, it := range items {
		cur[it.key] = true
	}
	first := s.known == nil
	on := r.Enabled && r.Brief && r.Session != ""
	if !first && on {
		for _, it := range items {
			if !s.known[it.key] {
				s.queued = append(s.queued, it)
			}
		}
	}
	s.known = cur
	if !on {
		s.queued = nil
		return false
	}
	// What is no longer waiting is not news any more.
	keep := s.queued[:0]
	for _, it := range s.queued {
		if cur[it.key] {
			keep = append(keep, it)
		}
	}
	s.queued = keep
	if len(s.queued) > 30 {
		s.queued = s.queued[len(s.queued)-30:]
	}
	if len(s.queued) == 0 || now.Sub(s.last) < s.debounce || s.briefsWithin(now, time.Hour) >= r.HourlyCap {
		return false
	}
	meta, err := h.m.Session(r.Session)
	if err != nil {
		return false
	}
	if meta.Status != agentd.StatusIdle {
		if !live(meta.Status) && meta.Status != agentd.StatusError {
			go func() { _, _ = h.m.Resume(context.Background(), r.Session) }()
		}
		return false
	}
	var b strings.Builder
	b.WriteString("[Paddock brief] New since the last brief:\n")
	for _, it := range s.queued {
		b.WriteString("- " + it.line + "\n")
	}
	b.WriteString("Leave the person a short note on what matters (and suggestions on approvals where you have a view).")
	if err := h.m.Prompt(context.Background(), r.Session, agentd.PromptRequest{Text: b.String()}); err != nil {
		h.log.Warn("secretary brief", "err", err)
		return false
	}
	s.queued, s.last = nil, now
	s.briefs = append(s.briefs, now)
	for len(s.briefs) > 0 && now.Sub(s.briefs[0]) >= time.Hour {
		s.briefs = s.briefs[1:]
	}
	return true
}
