package client

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// The report page (汇报页): every task an agent was given and reported
// on, newest first, as a card: who, which task, the outcome (done,
// failed, blocked), three lines, the files the task changed and what it
// delivered, and what the person did with it. The Hub keeps the record
// (internal/team reports.go: GET /v1/reports, one per task with its id,
// "t12", the one the report carried back; report_actions.go: accept and
// send back). Report is all the page reads of it.

// Report outcomes.
const (
	ReportDone    = "done"
	ReportFailed  = "failed"
	ReportBlocked = "blocked"
)

// What the person did with a report (Report.State).
const (
	ReportAccepted = "accepted"
	ReportSentBack = "sent_back"
)

// Report is one task's report on the report page (team.Report).
type Report struct {
	// ID is the task's id ("t12").
	ID        string `json:"id"`
	SessionID string `json:"session"`
	// Agent is the agent's name, Program its program (Icon its logo).
	Agent   string `json:"name,omitempty"`
	Program string `json:"agent,omitempty"`
	Icon    string `json:"-"`
	Model   string `json:"model,omitempty"`
	// TaskID is the board's task (the team), Task its title, ProjectID
	// and Project where it works.
	TaskID    string `json:"team,omitempty"`
	Task      string `json:"task_title,omitempty"`
	ProjectID string `json:"project,omitempty"`
	Project   string `json:"project_name,omitempty"`
	// Assignment is the task as it was given; By gave it (a session id
	// or "you") and the report went to it; ByName its name.
	Assignment string `json:"task"`
	By         string `json:"by"`
	ByName     string `json:"by_name,omitempty"`
	// Outcome is ReportDone, ReportFailed or ReportBlocked ("working" or
	// "" for a task with no report yet: not on the page).
	Outcome      string              `json:"status"`
	Lines        []string            `json:"lines,omitempty"`
	Summary      string              `json:"summary"`
	Files        []ReportFile        `json:"files,omitempty"`
	Deliverables []ReportDeliverable `json:"deliverables,omitempty"`
	Branch       string              `json:"branch,omitempty"`
	Message      int64               `json:"message,omitempty"`
	Created      time.Time           `json:"created"`
	// Time is when it reported.
	Time time.Time `json:"reported,omitzero"`
	// Latest: the agent's newest task.
	Latest bool `json:"latest,omitempty"`
	// State is what the person did ("" nothing yet), at StateAt; Comment
	// what they said when they sent it back.
	State   string    `json:"state,omitempty"`
	StateAt time.Time `json:"state_at,omitzero"`
	Comment string    `json:"comment,omitempty"`
}

// ReportFile is a file a task changed, with the lines added and removed
// (0 and 0 when the agent only named it).
type ReportFile struct {
	Path    string `json:"path"`
	Added   int    `json:"added,omitempty"`
	Removed int    `json:"removed,omitempty"`
}

// ReportDeliverable is what a task delivered: a deliverable it presented
// (ID), a file or a URL.
type ReportDeliverable struct {
	Title string `json:"title,omitempty"`
	Path  string `json:"path,omitempty"`
	URL   string `json:"url,omitempty"`
	ID    string `json:"deliverable,omitempty"`
}

// Reported: done, failed or blocked (a report to read).
func (r Report) Reported() bool {
	return r.Outcome == ReportDone || r.Outcome == ReportFailed || r.Outcome == ReportBlocked
}

// Open says whether the report still waits for the person: the agent's
// newest, not accepted or sent back.
func (r Report) Open() bool { return r.Latest && r.State == "" }

// Acceptable: a done report the person has not taken or sent back.
func (r Report) Acceptable() bool { return r.Open() && r.Outcome == ReportDone }

// ShownLines are its three lines, or its summary's first.
func (r Report) ShownLines() []string {
	if len(r.Lines) > 0 {
		return r.Lines
	}
	var out []string
	for _, l := range strings.Split(r.Summary, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
			if len(out) == 3 {
				break
			}
		}
	}
	return out
}

// ReportsAPI is the report page's: the record and what the person does
// with a report. Live and Mock implement it.
type ReportsAPI interface {
	// Reports lists the reports, newest first, at most limit (0: the
	// Hub's default).
	Reports(ctx context.Context, limit int) ([]Report, error)
	// AcceptReport takes a done report's work (a lead's accepts its
	// task, as the board's Accept does).
	AcceptReport(ctx context.Context, id string) error
	// SendBackReport gives the report back to its agent with comment.
	SendBackReport(ctx context.Context, id, comment string) error
}

var (
	_ ReportsAPI = (*Live)(nil)
)

// ---- Live ----

func (l *Live) Reports(ctx context.Context, limit int) ([]Report, error) {
	path := "/v1/reports"
	if limit > 0 {
		path += "?limit=" + strconv.Itoa(limit)
	}
	var out struct {
		Reports []Report `json:"reports"`
	}
	if err := l.agentd.do(ctx, "GET", path, nil, &out); err != nil {
		return nil, err
	}
	icons := map[string]string{}
	l.mu.Lock()
	if w := l.seen; w != nil {
		for _, p := range w.Programs {
			icons[p.ID] = p.Icon
		}
	}
	l.mu.Unlock()
	list := []Report{}
	for _, r := range out.Reports {
		if !r.Reported() {
			continue // a task with no report, or only progress
		}
		r.Icon = nonEmpty(icons[r.Program], IconFor(r.Program))
		list = append(list, r)
	}
	return list, nil
}

func (l *Live) AcceptReport(ctx context.Context, id string) error {
	err := l.agentd.do(ctx, "POST", "/v1/reports/"+url.PathEscape(id)+"/accept", nil, nil)
	l.wake()
	return err
}

func (l *Live) SendBackReport(ctx context.Context, id, comment string) error {
	err := l.agentd.do(ctx, "POST", "/v1/reports/"+url.PathEscape(id)+"/send-back", map[string]string{"comment": comment}, nil)
	l.wake()
	return err
}

// ---- Mock ----
