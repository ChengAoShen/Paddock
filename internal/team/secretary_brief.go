package team

import (
	"context"
	"fmt"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/agents"
	"paddock/internal/store"
)

// ---- briefing ----

func (s *secretarySvc) briefsWithin(now time.Time, d time.Duration) int {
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
func (svc *secretarySvc) attention(self string) []briefItem {
	var out []briefItem
	for _, a := range svc.h.m.HumanApprovals() {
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
	if msgs, err := svc.h.db.Inbox(store.ToHuman, true); err == nil {
		for _, m := range msgs {
			if m.From == self || !forPerson(m) {
				continue
			}
			out = append(out, briefItem{fmt.Sprintf("m:%d", m.ID), fmt.Sprintf("message %d to the person from %s: %s", m.ID,
				firstNonEmpty(m.FromName, svc.h.nameOf(m.From)), secClip(m.Text, 200))})
		}
	}
	for _, m := range svc.secAgents(self) {
		if m.Status == agentd.StatusError {
			out = append(out, briefItem{"e:" + m.ID + "@" + m.Updated.Format(time.RFC3339Nano),
				fmt.Sprintf("agent %s (%s) ended in error: %s", firstNonEmpty(svc.h.nameOf(m.ID), m.Title), m.ID, secClip(m.Error, 200))})
		}
	}
	return out
}

// briefLoop looks at what needs the person every tick and briefs the
// secretary.
func (svc *secretarySvc) briefLoop() {
	defer close(svc.stopped)
	t := time.NewTicker(svc.tick)
	defer t.Stop()
	for {
		select {
		case <-svc.h.ctx.Done():
			return
		case <-t.C:
		}
		svc.briefOnce(time.Now())
	}
}

// briefOnce is one look; it returns whether a briefing was sent.
func (svc *secretarySvc) briefOnce(now time.Time) bool {
	r := svc.secRecord()
	items := svc.attention(r.Session)
	svc.mu.Lock()
	defer svc.mu.Unlock()
	cur := map[string]bool{}
	for _, it := range items {
		cur[it.key] = true
	}
	first := svc.known == nil
	on := r.Enabled && r.Brief && r.Session != ""
	if !first && on {
		for _, it := range items {
			if !svc.known[it.key] {
				svc.queued = append(svc.queued, it)
			}
		}
	}
	svc.known = cur
	if !on {
		svc.queued = nil
		return false
	}
	// What is no longer waiting is not news any more.
	keep := svc.queued[:0]
	for _, it := range svc.queued {
		if cur[it.key] {
			keep = append(keep, it)
		}
	}
	svc.queued = keep
	if len(svc.queued) > 30 {
		svc.queued = svc.queued[len(svc.queued)-30:]
	}
	if len(svc.queued) == 0 || now.Sub(svc.last) < svc.debounce || svc.briefsWithin(now, time.Hour) >= r.HourlyCap {
		return false
	}
	meta, err := svc.h.m.Session(r.Session)
	if err != nil {
		return false
	}
	if meta.Status != agentd.StatusIdle {
		if !agents.ProcessAlive(meta.Status) && meta.Status != agentd.StatusError {
			go func() { _, _ = svc.h.m.Resume(context.Background(), r.Session) }()
		}
		return false
	}
	var b strings.Builder
	b.WriteString("[Paddock brief] New since the last brief:\n")
	for _, it := range svc.queued {
		b.WriteString("- " + it.line + "\n")
	}
	b.WriteString("Leave the person a short note on what matters (and suggestions on approvals where you have a view).")
	if err := svc.h.m.Prompt(context.Background(), r.Session, agentd.PromptRequest{Origin: agentd.OriginSecretary, Text: b.String()}); err != nil {
		svc.h.log.Warn("secretary brief", "err", err)
		return false
	}
	svc.queued, svc.last = nil, now
	svc.briefs = append(svc.briefs, now)
	for len(svc.briefs) > 0 && now.Sub(svc.briefs[0]) >= time.Hour {
		svc.briefs = svc.briefs[1:]
	}
	return true
}
