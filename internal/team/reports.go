package team

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"paddock/internal/hubtext"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// Tasks and reports (0.0.22, docs/权限与通讯.md §三).
// Every task given with delegate gets an id ("t12", a store.Delegation);
// the agent's report carries it back. A report on a task that is not
// the agent's newest open one (it was given another since) is kept on
// its own task and sent on, but changes nothing else: it never closes,
// merges or ends the newer task. The meanings are fixed: done = the task
// is over (even if the result is poor), failed = it could not be done,
// blocked ("stuck") = the agent needs help; working is progress.
//
// A report keeps its summary (the first three lines are the card's),
// the files the task changed (from the agent's checkpoints, else as it
// named them) and what it delivered (what it presented since the task
// began, and what it named), for the report page.
//
// The person's report page lists only the reports that go to the person
// (0.0.23): one a task, from its lead or from an agent the person started
// on its own. A teammate's report goes to whoever gave it the task
// (reportTo) and is not listed, unless session= asks for that agent's.
//
//	GET /v1/reports?team=&session=&before=&limit=&all=1   {"reports": [Report]}
//	GET /v1/reports/{id}                                   Report

// TaskRef is a task's id as agents and people see it.
func TaskRef(id int64) string { return "t" + strconv.FormatInt(id, 10) }

// ParseTaskRef reads "t12", "T12", "#12" or "12".
func ParseTaskRef(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "tT#")
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n > 0
}

// GiveTask records a task given to an agent by a session ("you" for the
// person) and returns its id.
func (h *Hub) GiveTask(by string, to store.Session, task string) string {
	d, err := h.db.CreateDelegation(store.Delegation{Session: to.ID, By: by, Team: to.Team, Task: Truncate(task, 8000)})
	if err != nil {
		h.log.Warn("task record", "session", to.ID, "err", err)
		return ""
	}
	ref := TaskRef(d.ID)
	h.TeamEvent(to.Team, "task", map[string]string{"session": to.ID, "name": to.Name, "task_id": ref, "by": by})
	return ref
}

// taskOf is an agent's newest open task's id ("" for none).
func (h *Hub) taskOf(session string) string {
	if ds, err := h.db.Delegations(store.DelegationQuery{Session: session, Open: true, Limit: 1}); err == nil && len(ds) > 0 {
		return TaskRef(ds[0].ID)
	}
	return ""
}

// ReportNote is the line a task's text ends with: how to report on it.
func ReportNote(ref string) string {
	if ref == "" {
		return ""
	}
	return fmt.Sprintf("Task id %s. When it is over, call report(task_id=%q, status, summary).", ref, ref)
}

// ReportIn is a report call.
type ReportIn struct {
	TaskID       string
	Status       string
	Summary      string
	Files        []string
	Deliverables []string

	rec   *store.Delegation // the task it is on (nil: none given; one is made)
	stale bool              // rec is not the agent's newest open task
}

// reportStatus reads a report's status: the four words and their
// synonyms ("stuck" is blocked).
func reportStatus(s string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", "working", "progress", "in progress":
		return "working", true
	case "done", "finished", "complete", "completed":
		return "done", true
	case "failed", "fail", "error":
		return "failed", true
	case "blocked", "stuck", "help", "need help":
		return "blocked", true
	}
	return "", false
}

func (h *Hub) report(me store.Session, in ReportIn) (mcpbus.Result, error) {
	status, ok := reportStatus(in.Status)
	if !ok {
		return mcpbus.Errorf("status must be done (the task is over, even if the result is poor), failed (it could not be done), stuck (you need help) or working"), nil
	}
	in.Status = status
	if strings.TrimSpace(in.Summary) == "" && status != "working" {
		return mcpbus.Errorf("give a summary: at most three short lines on what you did and how it ended"), nil
	}
	open, _ := h.db.Delegations(store.DelegationQuery{Session: me.ID, Open: true})
	if in.TaskID != "" {
		id, ok := ParseTaskRef(in.TaskID)
		d, err := h.db.Delegation(id)
		if !ok || err != nil || d.Session != me.ID {
			return mcpbus.Errorf("%q is not a task of yours.%s", in.TaskID, openList(open)), nil
		}
		in.rec = &d
		in.stale = len(open) > 0 && open[0].ID != d.ID
	} else {
		switch len(open) {
		case 0:
		case 1:
			in.rec = &open[0]
		default:
			return mcpbus.Errorf("you have %d open tasks: give the task_id of the one you report on.%s", len(open), openList(open)), nil
		}
	}
	if status == "done" && !in.stale {
		// A team with an advisor may review a done report first (internal/team/advisor).
		note, held, mark := h.reviewGate(me, in)
		if held {
			return note, nil
		}
		res, err := h.DoReport(me, in, mark)
		if n := note.Joined(); n != "" && err == nil && !res.IsError {
			res = mcpbus.Text(res.Joined() + " " + n)
		}
		return res, err
	}
	return h.DoReport(me, in, "")
}

// openList names open tasks for an error.
func openList(open []store.Delegation) string {
	if len(open) == 0 {
		return " You have no open task: report without task_id."
	}
	var b strings.Builder
	b.WriteString(" Your open tasks:")
	for _, d := range open {
		fmt.Fprintf(&b, "\n- %s: %s", TaskRef(d.ID), FirstLine(taskLine(d.Task), 80))
	}
	return b.String()
}

// reportTo is who a report goes to: the agent that gave the task, else
// (the person gave it, or none was given) the delegating session, else
// the lead, else the person.
func (h *Hub) reportTo(me store.Session, rec *store.Delegation) string {
	if rec != nil && rec.By != "" && rec.By != me.ID && rec.By != store.ToHuman {
		// the one in its seat now, after any hand-off
		if by := h.Current(rec.By); by != "" && by != me.ID {
			return by
		}
	}
	to := store.ToHuman
	if me.Team == "" {
		return to
	}
	t, err := h.db.Team(me.Team)
	if err != nil {
		return to
	}
	if me.Origin != "fork" {
		if p := h.Above(me); p != "" {
			return p
		}
	}
	if t.Lead != "" && t.Lead != me.ID {
		return t.Lead
	}
	return to
}

// DoReport records and sends a report; mark says how it went through
// (over the advisor's objection).
func (h *Hub) DoReport(me store.Session, in ReportIn, mark string) (mcpbus.Result, error) {
	status, summary := in.Status, strings.TrimSpace(in.Summary)
	to := h.reportTo(me, in.rec)
	rec := in.rec
	if rec == nil {
		// No task was given with an id (a lead's, a split line's, a task
		// from before ids): the report makes one.
		d, err := h.db.CreateDelegation(store.Delegation{Session: me.ID, By: to, Team: me.Team, Task: Truncate(me.TaskText, 8000)})
		if err == nil {
			rec = &d
		}
	}
	files, items := h.reportFiles(me, rec, in.Files), h.reportItems(me, rec, in.Deliverables)
	ref := ""
	if rec != nil {
		ref = TaskRef(rec.ID)
	}
	if !in.stale {
		me, _ = h.db.UpdateSession(me.ID, func(x *store.Session) { x.ReportStatus, x.ReportSummary = status, summary })
	}
	ev := map[string]string{"session": me.ID, "name": me.Name, "status": status, "summary": summary, "task_id": ref}
	if mark != "" {
		ev["advisor"] = mark
	}
	if in.stale {
		ev["stale"] = "1"
	}
	h.TeamEvent(me.Team, "report", ev)
	if !in.stale {
		h.reportedHook(me, status, summary) // e.g. a split line: card status, result back in the original conversation
		if me.Team != "" && (status == "done" || status == "failed") {
			// The task is over: a temporary mode (e.g. bypass) ends.
			go h.m.EndTask(h.ctx, me.ID)
			if t, err := h.db.Team(me.Team); err == nil && t.Lead == me.ID {
				_, _ = h.db.UpdateTeam(t.ID, func(t *store.Team) { t.Status = status })
				h.TeamEvent(t.ID, "team", map[string]string{"status": status})
				// Its deadline follows it (deadlines.go).
				if status == "done" {
					h.finishTeamDeadlines(t.ID, store.DeadlineDone, "")
				} else {
					h.finishTeamDeadlines(t.ID, store.DeadlineFailed, summary)
				}
			}
		}
	}
	recips := []string{to}
	if to != store.ToHuman {
		recips = append(recips, store.ToHuman) // the board's inbox sees reports too
	}
	text := hubtext.ReportHead(status) + summary
	if ref != "" {
		text += "\n(task " + ref
		if in.stale {
			text += ", an earlier one: it does not change the task this agent is on now"
		}
		text += ")"
	}
	if len(files) > 0 {
		names := make([]string, 0, len(files))
		for _, f := range files {
			names = append(names, f.Path)
		}
		text += "\nChanged: " + strings.Join(ClipList(names, 12), ", ")
	}
	if len(items) > 0 {
		names := make([]string, 0, len(items))
		for _, d := range items {
			names = append(names, FirstNonEmpty(d.Title, d.Path, d.URL))
		}
		text += "\nDelivered: " + strings.Join(ClipList(names, 8), ", ")
	}
	if mark != "" {
		text += "\n(" + mark + ")"
	}
	if me.Branch != "" {
		text += "\n" + hubtext.BranchLine(me.Branch, me.Worktree)
	}
	if status == "done" && !in.stale {
		// automerge.go: its branch into the target's, or why not
		if mr, into := h.AutoMerge(me); mr != nil {
			if into == to {
				text += "\n" + mr.note(FirstNonEmpty(me.Name, me.ID))
			} else {
				_, _ = h.Send(store.BusMessage{Team: me.Team, From: me.ID, FromName: me.Name, To: into, Kind: "message",
					Text: mr.note(FirstNonEmpty(me.Name, me.ID))}, []string{into})
			}
		}
	}
	msg, err := h.Send(store.BusMessage{Team: me.Team, From: me.ID, FromName: me.Name, To: to, Kind: "report", Text: text}, recips)
	if err != nil {
		return mcpbus.Result{}, err
	}
	if to != store.ToHuman {
		_ = h.db.MarkRead(store.ToHuman, []int64{msg.ID}) // the record's copy: whoever gave the task answers for it
	}
	if rec != nil {
		_, _ = h.db.UpdateDelegation(rec.ID, func(d *store.Delegation) {
			d.Status, d.Summary, d.Files, d.Deliverables = status, Truncate(summary, 4000), files, items
			d.Branch, d.Message, d.Reported = me.Branch, msg.ID, time.Now().UTC()
		})
	}
	out := fmt.Sprintf("Reported %s to %s.", status, h.NameOf(to))
	if ref != "" {
		out = fmt.Sprintf("Reported %s on %s to %s.", status, ref, h.NameOf(to))
	}
	if in.stale {
		out += " It was an earlier task; your open tasks are unchanged."
	}
	if note := h.StoppedNote(recips); note != "" {
		out += " " + note
	}
	return mcpbus.Text(out), nil
}

// reportFiles are the files a task changed: from the agent's checkpoints
// since the task began when it has them (with lines added and removed),
// and the ones it named.
func (h *Hub) reportFiles(me store.Session, rec *store.Delegation, named []string) []store.ReportFile {
	var out []store.ReportFile
	seen := map[string]bool{}
	if cps, err := h.m.Checkpoints(me.ID); err == nil && len(cps) > 0 {
		n := cps[0].N
		if rec != nil {
			from := rec.Created.Add(-2 * time.Second)
			for _, cp := range cps {
				if !cp.Time.Before(from) {
					n = cp.N
					break
				}
				n = cp.N // the last one before the task: its turn may have begun it
			}
		}
		if d, err := h.m.Diff(me.ID, n); err == nil {
			for _, f := range DiffStat(d) {
				out = append(out, store.ReportFile{Path: f.Path, Added: f.Added, Removed: f.Removed})
				seen[f.Path] = true
			}
		}
	}
	for _, p := range named {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			continue
		}
		if rel, err := filepath.Rel(me.Dir, p); err == nil && filepath.IsAbs(p) && !strings.HasPrefix(rel, "..") {
			if seen[rel] {
				continue
			}
			p = rel
		}
		seen[p] = true
		out = append(out, store.ReportFile{Path: p})
	}
	if len(out) > 200 {
		out = out[:200]
	}
	return out
}

// reportItems is what a task delivered: what the agent presented since
// it began, and what it named (a path or a URL).
func (h *Hub) reportItems(me store.Session, rec *store.Delegation, named []string) []store.ReportItem {
	var out []store.ReportItem
	seen := map[string]bool{}
	if ds, err := h.db.ListDeliverables(store.DeliverableFilter{Session: me.ID, Show: "presented"}); err == nil {
		for _, d := range ds {
			if rec != nil && d.Updated.Before(rec.Created) {
				continue
			}
			out = append(out, store.ReportItem{Title: FirstNonEmpty(d.Label, d.Title), Path: d.Path, URL: d.URL, Deliverable: d.ID})
			seen[d.Path], seen[d.URL] = true, true
		}
	}
	for _, s := range named {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		if strings.Contains(s, "://") {
			out = append(out, store.ReportItem{URL: s})
			continue
		}
		full := s
		if !filepath.IsAbs(full) && me.Dir != "" {
			full = filepath.Join(me.Dir, s)
		}
		if seen[full] {
			continue
		}
		out = append(out, store.ReportItem{Title: filepath.Base(s), Path: full})
	}
	return out
}

// Report is a task and its last report, as the report page shows it.
type Report struct {
	// ID is the task's id ("t12"), the one its report carried back.
	ID      string `json:"id"`
	Session string `json:"session"`
	Name    string `json:"name,omitempty"`
	Agent   string `json:"agent,omitempty"`
	Model   string `json:"model,omitempty"`
	Team    string `json:"team,omitempty"`
	// Project and TaskTitle are where the agent works: its project and
	// its team's task (the card's "which task" line).
	Project     string `json:"project,omitempty"`
	ProjectName string `json:"project_name,omitempty"`
	TaskTitle   string `json:"task_title,omitempty"`
	// By gave the task: a session id or "you"; ByName its name.
	By     string `json:"by"`
	ByName string `json:"by_name,omitempty"`
	// Task is the task as it was given.
	Task string `json:"task"`
	// Asked is what the person said last before a reply kept as a report;
	// Brief the four lines the agent wrote on the turn (brief.go).
	Asked string `json:"asked,omitempty"`
	Brief *Brief `json:"brief,omitempty"`
	// Status is "" (no report yet), working, done, failed or blocked
	// (卡住); replied for one taken from the agent's reply (autoreport.go).
	Status string `json:"status"`
	// Lines are the summary's first three lines (the card); Summary all
	// of it.
	Lines        []string           `json:"lines"`
	Summary      string             `json:"summary"`
	Files        []store.ReportFile `json:"files"`
	Deliverables []store.ReportItem `json:"deliverables"`
	Branch       string             `json:"branch,omitempty"`
	// Message is the report's bus message (the conversation's record).
	Message  int64     `json:"message,omitempty"`
	Created  time.Time `json:"created"`
	Reported time.Time `json:"reported,omitzero"`
	// Latest: the agent's newest task (report_actions.go). State is
	// sent_back when a 0.0.22 App sent it back ("" otherwise), at
	// StateAt, with Comment.
	Latest  bool      `json:"latest,omitempty"`
	State   string    `json:"state,omitempty"`
	StateAt time.Time `json:"state_at,omitzero"`
	Comment string    `json:"comment,omitempty"`
}

// summaryLines are a summary's first three non-empty lines.
func summaryLines(s string) []string {
	out := []string{}
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-*•"))
		if l == "" {
			continue
		}
		out = append(out, clip(l, 200))
		if len(out) == 3 {
			break
		}
	}
	return out
}

// ReportViews turns task records into Reports.
func (h *Hub) ReportViews(ds []store.Delegation) []Report {
	where := map[string]located{}
	if len(ds) > 0 {
		for _, l := range h.agents() {
			where[l.ID] = l
		}
	}
	newest := map[string]int64{}
	out := make([]Report, 0, len(ds))
	for _, d := range ds {
		r := Report{ID: TaskRef(d.ID), Session: d.Session, Team: d.Team, By: d.By, Task: d.Task, Status: d.Status,
			Lines: summaryLines(d.Summary), Summary: d.Summary, Files: d.Files, Deliverables: d.Deliverables,
			Branch: d.Branch, Message: d.Message, Created: d.Created, Reported: d.Reported}
		if l, ok := where[d.Session]; ok {
			r.Name, r.Agent, r.Model = l.display(), l.Agent, l.Model
			r.Project, r.ProjectName, r.TaskTitle = l.Project, l.ProjectName, l.TaskTitle
		} else if x, err := h.db.Session(d.Session); err == nil {
			r.Name, r.Agent, r.Model = FirstNonEmpty(x.Name, x.Title, x.Agent), x.Agent, x.Model
		}
		if d.By != "" {
			r.ByName = h.NameOf(d.By)
		}
		h.reportState(&r, d, newest) // report_actions.go
		if r.Latest && d.Status != "" {
			r.Brief = h.briefSince(d.Session, d.Created)
		}
		out = append(out, r)
	}
	return out
}

// forPerson keeps the tasks whose reports go to the person (reportTo):
// not a teammate's, which goes to whoever gave it the task.
func (h *Hub) forPerson(ds []store.Delegation) []store.Delegation {
	out := ds[:0:0]
	for i := range ds {
		x, err := h.db.Session(ds[i].Session)
		if err != nil || h.reportTo(x, &ds[i]) == store.ToHuman {
			out = append(out, ds[i])
		}
	}
	return out
}

// newestReports sorts reports, the last one made first.
func newestReports(rs []Report) []Report {
	slices.SortStableFunc(rs, func(a, b Report) int { return b.Reported.Compare(a.Reported) })
	return rs
}

func (h *Hub) reportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/reports", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		dq := store.DelegationQuery{Team: q.Get("team"), Session: q.Get("session"), Reported: q.Get("all") == ""}
		dq.Before, _ = strconv.ParseInt(q.Get("before"), 10, 64)
		if n, err := strconv.Atoi(q.Get("limit")); err == nil {
			dq.Limit = min(n, 500)
		}
		ds, err := h.db.Delegations(dq)
		if err != nil {
			Reply(w, nil, err)
			return
		}
		if dq.Session == "" {
			ds = h.forPerson(ds)
		}
		list := h.ReportViews(ds)
		if dq.Reported && dq.Before == 0 {
			list = newestReports(append(list, h.autoReports(dq.Team, dq.Session)...)) // autoreport.go
		}
		Reply(w, map[string]any{"reports": list}, nil)
	})
	mux.HandleFunc("GET /v1/reports/{id}", func(w http.ResponseWriter, r *http.Request) {
		id, ok := ParseTaskRef(r.PathValue("id"))
		if !ok {
			Reply(w, nil, NotFound(store.ErrNotFound))
			return
		}
		d, err := h.db.Delegation(id)
		if err != nil {
			Reply(w, nil, NotFound(err))
			return
		}
		Reply(w, h.ReportViews([]store.Delegation{d})[0], nil)
	})
}
