package team

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// Reports nobody wrote. Most agents end their work with a summary in the
// conversation and never call report, so the report page missed them. When
// an agent that answers to the person (a lead, or one on its own) ends a
// turn that did some work, and stops there for the person, what it wrote
// last is kept as its report, with the files the turn changed. There is
// one for each conversation, the newest turn's in place of the one before.
//
// Its status is "replied", never "done": the agent stopped and said
// something, which is all Paddock knows. A report the agent makes itself
// (reports.go) says how the task ended, and takes this one's place.
//
// It is kept apart from the task records (kv "autoreport/<session>"): an
// agent's open tasks and who it reports to do not change.

// StatusReplied is the status of a report taken from the agent's reply.
const StatusReplied = "replied"

const autoReportKey = "autoreport/" // + session id: autoReport

// autoReportID is the id of session's own; no task id looks like it.
func autoReportID(session string) string { return "s-" + session }

type autoReport struct {
	Asked        string             `json:"asked,omitempty"` // what the person said
	Brief        *Brief             `json:"brief,omitempty"`
	Summary      string             `json:"summary"`
	Files        []store.ReportFile `json:"files,omitempty"`
	Deliverables []store.ReportItem `json:"deliverables,omitempty"`
	Began        time.Time          `json:"began"` // the turn
	At           time.Time          `json:"at"`
}

// finalText is what a turn's message says to the person: the text after
// its last tool call, or, when that is only a closing line ("the report is
// above"), the last long text before it. worked: the turn used a tool.
func finalText(m *store.Message) (text string, worked bool) {
	if m == nil {
		return "", false
	}
	var parts []string
	cur := ""
	flush := func() {
		if t := strings.TrimSpace(cur); t != "" {
			parts = append(parts, t)
		}
		cur = ""
	}
	for _, b := range m.Content {
		switch b.Type {
		case "text":
			cur += b.Text
		case "tool_use":
			// One without a name is a late result of a turn before.
			worked = worked || b.Name != "" && !isBrief(b.Name)
			flush()
		}
	}
	flush()
	if len(parts) == 0 {
		return "", worked
	}
	last := parts[len(parts)-1]
	if longText(last) {
		return last, worked
	}
	for i := len(parts) - 2; i >= 0; i-- {
		if longText(parts[i]) {
			return parts[i] + "\n\n" + last, worked
		}
	}
	return last, worked
}

// longText: more than a line on the way.
func longText(s string) bool {
	return utf8.RuneCountInString(s) >= 240 || strings.Count(s, "\n") >= 3
}

// autoReportOf keeps the turn that just ended as session id's report, when
// it is one (above). It runs before the session's idle status goes out, so
// an app that hears of that reads it; the files, which take a diff, follow.
func (h *Hub) autoReportOf(id, asked string, turn *store.Message, stop string) {
	text, worked := finalText(turn)
	if stop != "end_turn" && stop != "" || !worked || text == "" {
		return
	}
	me, err := h.db.Session(id)
	if err != nil || me.Kind != store.KindAgent || h.reportTo(me, nil) != store.ToHuman {
		return
	}
	meta, err := h.m.Session(id)
	if err != nil || agentd.GrantsOf(meta).NotInTeamStatus || meta.Background > 0 || len(meta.Queue) > 0 || h.membersWork(me) {
		return // it goes on by itself: not stopped for the person
	}
	// It reported in this turn: that one is the report.
	if ds, err := h.db.Delegations(store.DelegationQuery{Session: id, Reported: true, Limit: 1}); err == nil && len(ds) > 0 &&
		ds[0].Status != "working" && !ds[0].Reported.Before(turn.Created) {
		_ = h.db.DeleteKV(autoReportKey + id)
		return
	}
	r := autoReport{Asked: Truncate(strings.TrimSpace(asked), 2000), Brief: h.briefSince(id, turn.Created), Summary: Truncate(text, 8000), Began: turn.Created, At: time.Now().UTC()}
	h.putAutoReport(id, r)
	go func() {
		since := &store.Delegation{Created: turn.Created}
		r.Files, r.Deliverables = h.reportFiles(me, since, nil), h.reportItems(me, since, nil)
		if len(r.Files)+len(r.Deliverables) == 0 {
			return
		}
		if now, ok := h.autoReport(id); ok && now.At.Equal(r.At) { // no newer turn's
			h.putAutoReport(id, r)
		}
	}()
}

// membersWork: a teammate of lead me has a turn going.
func (h *Hub) membersWork(me store.Session) bool {
	if me.Team == "" {
		return false
	}
	ss, err := h.db.Sessions()
	if err != nil {
		return false
	}
	for _, x := range ss {
		if x.Team != me.Team || x.ID == me.ID || x.Kind != store.KindAgent {
			continue
		}
		switch h.LiveStatus(x) {
		case agentd.StatusRunning, agentd.StatusStarting:
			return true
		}
	}
	return false
}

func (h *Hub) putAutoReport(id string, r autoReport) {
	b, _ := json.Marshal(r)
	if err := h.db.PutKV(autoReportKey+id, string(b)); err != nil {
		h.log.Warn("report of a turn", "session", id, "err", err)
	}
}

func (h *Hub) autoReport(id string) (autoReport, bool) {
	var r autoReport
	v, err := h.db.GetKV(autoReportKey + id)
	return r, err == nil && json.Unmarshal([]byte(v), &r) == nil
}

// autoReports are the agents' replies kept as reports, of team or session
// when given; one older than a report the agent made itself is left out.
func (h *Hub) autoReports(team, session string) []Report {
	kvs, err := h.db.KVPrefix(autoReportKey)
	if err != nil || len(kvs) == 0 {
		return nil
	}
	where := map[string]located{}
	for _, l := range h.agents() {
		where[l.ID] = l
	}
	var out []Report
	for _, kv := range kvs {
		id := strings.TrimPrefix(kv[0], autoReportKey)
		l, ok := where[id]
		if !ok {
			_ = h.db.DeleteKV(kv[0]) // its conversation is archived or gone
			continue
		}
		var r autoReport
		if session != "" && id != session || team != "" && l.Team != team || json.Unmarshal([]byte(kv[1]), &r) != nil {
			continue
		}
		if ds, err := h.db.Delegations(store.DelegationQuery{Session: id, Reported: true, Limit: 1}); err == nil && len(ds) > 0 &&
			ds[0].Status != "working" && ds[0].Reported.After(r.At) {
			continue
		}
		out = append(out, Report{Asked: r.Asked, Brief: r.Brief, ID: autoReportID(id), Session: id, Name: l.display(), Agent: l.Agent, Model: l.Model, Team: l.Team,
			Project: l.Project, ProjectName: l.ProjectName, TaskTitle: l.TaskTitle, By: store.ToHuman, Task: l.TaskText,
			Status: StatusReplied, Lines: summaryLines(r.Summary), Summary: r.Summary, Files: r.Files, Deliverables: r.Deliverables,
			Branch: l.Branch, Created: r.Began, Reported: r.At, Latest: true})
	}
	return out
}

// PersonReports are the reports that come to the person, the newest
// first: the ones agents made and the replies kept as one.
func (h *Hub) PersonReports(team string, limit int) ([]Report, error) {
	ds, err := h.db.Delegations(store.DelegationQuery{Team: team, Reported: true, Limit: limit})
	if err != nil {
		return nil, err
	}
	return newestReports(append(h.ReportViews(h.forPerson(ds)), h.autoReports(team, "")...)), nil
}
