package secretary

import (
	"context"
	"fmt"
	"paddock/internal/team"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/agents"
)

// ---- briefing ----

func (s *Svc) briefsWithin(now time.Time, d time.Duration) int {
	n := 0
	for _, t := range s.briefs {
		if now.Sub(t) < d {
			n++
		}
	}
	return n
}

// attention is what needs the person now, by key, read from the Hub's
// one Needs-You queue (Hub.Attention, without the secretary's own items):
// waiting approvals, unread messages to them, blocked or failed agents,
// merge conflicts, deadline risks, work to review, agents ended in error.
// Each line ends with how to handle its kind (hint), and is grouped by its
// project and team.
func (svc *Svc) attention(self string) []briefItem {
	var out []briefItem
	groups := map[string]string{}
	group := func(session string) string {
		if session == "" {
			return ""
		}
		if g, ok := groups[session]; ok {
			return g
		}
		g := svc.groupOf(session)
		groups[session] = g
		return g
	}
	approvals := map[string]agentd.Approval{}
	for _, a := range svc.h.Manager().HumanApprovals() {
		approvals[a.ID] = a
	}
	for _, it := range svc.secAttention(self) {
		g := group(it.SessionID)
		if g == "" {
			g = it.ProjectName
		}
		switch {
		case it.Kind == team.AttentionApproval:
			a, ok := approvals[it.ApprovalID]
			if !ok {
				continue
			}
			who := team.FirstNonEmpty(a.Name, a.AgentName, a.Session)
			what := team.FirstNonEmpty(a.Command, a.Title, a.Tool, a.Type)
			line := fmt.Sprintf("approval %s from %s: %s", a.ID, who, team.Clip(what, 200))
			hint := hintApproval
			switch {
			case a.Type == agentd.ApprovalConfirm:
				continue // a proposal: the person's own yes, never news for its proposer
			case a.Type == agentd.ApprovalMode || a.Mode != nil:
				line, hint = fmt.Sprintf("mode request %s from %s: %s", a.ID, who, a.Mode.Mode), hintMode
			case a.Type == agentd.ApprovalQuestion && a.Question != nil:
				line, hint = fmt.Sprintf("question %s from %s: %s", a.ID, who, team.Clip(a.Question.Message, 200)), hintQuestion
			case len(a.Danger) > 0:
				line, hint = line+" (flagged dangerous)", hintDanger
			}
			out = append(out, briefItem{key: "a:" + a.ID, line: line + " " + hint, group: g})
		case it.Kind == team.AttentionMessage:
			n := strings.TrimPrefix(it.ID, "message:")
			out = append(out, briefItem{key: "m:" + n, line: fmt.Sprintf("message %s to the person from %s: %s %s", n,
				team.FirstNonEmpty(it.Agent, svc.h.NameOf(it.SessionID)), team.Clip(it.Detail, 300), hintMessage), group: g, progress: true})
		case it.SubKind == "error":
			// Keyed by when it ended: an agent that errs again is news again.
			out = append(out, briefItem{key: "e:" + it.SessionID + "@" + it.Created.Format(time.RFC3339Nano),
				line: fmt.Sprintf("agent %s (%s) ended in error: %s %s", team.FirstNonEmpty(it.Agent, svc.h.NameOf(it.SessionID)), it.SessionID,
					team.Clip(it.Detail, 200), hintFailed), group: g})
		default:
			line := fmt.Sprintf("%s: %s", strings.ReplaceAll(it.Kind, "_", " "), it.Title)
			if it.SubKind != "" && it.SubKind != it.Kind {
				line = fmt.Sprintf("%s (%s): %s", strings.ReplaceAll(it.Kind, "_", " "), it.SubKind, it.Title)
			}
			if it.Agent != "" {
				line += " — " + it.Agent
			}
			if it.Detail != "" {
				line += ": " + team.Clip(it.Detail, 200)
			}
			line += " [item " + it.ID
			if it.SessionID != "" {
				line += ", session " + it.SessionID
			}
			line += "] " + hintFor(it)
			out = append(out, briefItem{key: "x:" + it.ID, line: line, group: g})
		}
	}
	return out
}

// How to handle each kind of item: the brief gives them with each line.
const (
	hintApproval = "→ if clearly routine and you may answer, answer it; else suggest (allow or reject, with why)."
	hintDanger   = "→ only the person answers this: say in a line what it would do and why it is risky; never answer it."
	hintMode     = "→ only the person answers a mode request: say what the agent wants it for; never answer it."
	hintQuestion = "→ read session_summary to see what it needs, then suggest an answer or put it under 需要你."
	hintMessage  = "→ progress: together with the other messages, one line under 已处理 naming the teams; if it asks the person something, put the question under 需要你 instead. Answer it with send_message only if the person told you how."
	hintBlocked  = "→ read session_summary first. If only the person can decide, put it under 需要你 with the question; if you can unblock it, suggest a message (suggest, action message)."
	hintFailed   = "→ read session_summary before saying it failed, and say why. Quota, network or a crash: propose_work with a retry step. Broken code or tests: a review step, or a message with what to fix."
	hintConflict = "→ a merge conflict: say which files and whose branches; the person or the lead resolves it."
	hintDeadline = "→ say how late it will be and propose a plan change (propose_plan, op change) or a retry."
)

// hintFor is how to handle a Needs-You item.
func hintFor(it team.AttentionItem) string {
	switch {
	case it.SubKind == "failed" || it.SubKind == "error":
		return hintFailed
	case it.SubKind == "conflict":
		return hintConflict
	case it.Kind == team.AttentionBlocked:
		return hintBlocked
	case it.Kind == team.AttentionDeadlineRisk:
		return hintDeadline
	}
	return ""
}

// groupOf names a session's place for the brief: its project and its
// team ("" when it has neither).
func (svc *Svc) groupOf(session string) string {
	x, err := svc.h.Store().Session(session)
	if err != nil {
		return ""
	}
	project := filepath.Base(team.FirstNonEmpty(x.Repo, x.Dir))
	if ps, err := svc.h.Store().Projects(); err == nil {
		for _, p := range ps {
			if p.Repo != "" && p.Repo == x.Repo && p.Name != "" {
				project = p.Name
			}
		}
	}
	teamID := ""
	if x.Team != "" {
		if t, err := svc.h.Store().Team(x.Team); err == nil {
			teamID = team.FirstNonEmpty(t.Name, t.ID)
			if task, err := svc.h.Store().Task(t.TaskID()); err == nil && task.Title != "" {
				teamID = task.Title
			}
		}
	}
	switch {
	case project != "" && project != "." && teamID != "":
		return "project " + project + " · team " + teamID
	case teamID != "":
		return "team " + teamID
	case project != "" && project != ".":
		return "project " + project + " · on its own"
	}
	return ""
}

// briefText is a brief: the new items grouped by project and team, the
// last handled item and how it went, and the three-part answer it wants.
func (svc *Svc) briefText(items []briefItem) string {
	var b strings.Builder
	b.WriteString("[Paddock brief]")
	// Goals first: how each stands, then what is new on them.
	if gt := svc.goalsText(time.Now()); gt != "" {
		b.WriteString(" " + gt)
		for _, it := range items {
			if it.goal {
				b.WriteString("- news: " + it.line + "\n")
			}
		}
		b.WriteString("\n")
	}
	var order []string
	byGroup := map[string][]string{}
	needs := 0
	for _, it := range items {
		if it.goal {
			continue
		}
		needs++
	}
	if needs > 0 {
		b.WriteString("Needs you, new since the last brief, by project and team:\n")
	}
	for _, it := range items {
		if it.goal {
			continue
		}
		g := team.FirstNonEmpty(it.group, "elsewhere")
		if _, ok := byGroup[g]; !ok {
			order = append(order, g)
		}
		byGroup[g] = append(byGroup[g], it.line)
	}
	sort.SliceStable(order, func(i, j int) bool { return order[j] == "elsewhere" && order[i] != "elsewhere" })
	for _, g := range order {
		b.WriteString("\n" + g + ":\n")
		for _, l := range byGroup[g] {
			b.WriteString("- " + l + "\n")
		}
	}
	if l := svc.lastHandledLine(); l != "" {
		b.WriteString("\n" + l + "\n")
	}
	b.WriteString("\nAnswer the person under the headings (" + briefParts + "), leaving out an empty one; no ids.")
	return b.String()
}

// briefParts are the headings of an answer to a brief, in order.
const briefParts = "需要你 / 待你确认 / 已处理"

// briefing says whether the secretary is briefed: it is on, briefs, and
// has its conversation.
func (r secretaryRecord) briefing() bool { return r.Enabled && r.Brief && r.Session != "" }

// briefLoop looks at what needs the person every tick and briefs the
// secretary, while it is on and briefs. Off, it runs nothing (no timer,
// no query) until its settings are written: then it reads them again,
// and looks at once when the secretary is on.
func (svc *Svc) briefLoop() {
	defer close(svc.stopped)
	done := svc.h.Context().Done()
	written, stop := svc.settingsChanged.Subscribe()
	defer stop()
	t := time.NewTimer(svc.tick)
	defer t.Stop()
	for {
		if !svc.secRecord().briefing() {
			svc.mu.Lock()
			svc.known, svc.queued = nil, nil // the next look is a baseline
			svc.mu.Unlock()
			t.Stop()
			select {
			case <-done:
				return
			case <-written:
			}
			if svc.secRecord().briefing() {
				svc.briefOnce(time.Now()) // turned on: the baseline at once
				t.Reset(svc.tick)
			}
			continue
		}
		select {
		case <-done:
			return
		case <-written:
			continue // read the settings again
		case <-t.C:
		}
		svc.briefOnce(time.Now())
		t.Reset(svc.tick)
	}
}

// briefOnce is one look; it returns whether a briefing was sent. Off, it
// reads nothing more than its settings.
func (svc *Svc) briefOnce(now time.Time) bool {
	r := svc.secRecord()
	if !r.briefing() {
		svc.mu.Lock()
		svc.known, svc.queued = nil, nil
		svc.mu.Unlock()
		return false
	}
	svc.looks.Add(1)
	items := append(svc.goalItems(now), svc.attention(r.Session)...)
	svc.mu.Lock()
	defer svc.mu.Unlock()
	cur := map[string]bool{}
	for _, it := range items {
		cur[it.key] = true
	}
	first := svc.known == nil
	if !first {
		for _, it := range items {
			if !svc.known[it.key] {
				svc.queued = append(svc.queued, it)
			}
		}
	}
	svc.known = cur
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
	urgent := slices.ContainsFunc(svc.queued, func(it briefItem) bool { return it.urgent })
	// Progress alone is not worth a brief (the Inbox lists the messages):
	// it waits for something the person must act on, or a goal's news, and
	// goes with it in one line.
	acts := slices.ContainsFunc(svc.queued, func(it briefItem) bool { return !it.progress || progressBriefs })
	if !acts || now.Sub(svc.last) < svc.debounce && !urgent || svc.briefsWithin(now, time.Hour) >= r.HourlyCap {
		return false
	}
	meta, err := svc.h.Manager().Session(r.Session)
	if err != nil {
		return false
	}
	if meta.Status != agentd.StatusIdle {
		if !agents.ProcessAlive(meta.Status) && meta.Status != agentd.StatusError {
			go func() { _, _ = svc.h.Manager().Resume(context.Background(), r.Session) }()
		}
		return false
	}
	text := svc.briefText(svc.queued)
	if err := svc.h.Manager().Prompt(context.Background(), r.Session, agentd.PromptRequest{Origin: agentd.OriginSecretary, Text: text}); err != nil {
		svc.h.Log().Warn("secretary brief", "err", err)
		return false
	}
	svc.queued, svc.last = nil, now
	svc.briefs = append(svc.briefs, now)
	for len(svc.briefs) > 0 && now.Sub(svc.briefs[0]) >= time.Hour {
		svc.briefs = svc.briefs[1:]
	}
	return true
}
