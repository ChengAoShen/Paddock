package client

import (
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"paddock/internal/agents"
)

// What a task's team is doing now, for the board's columns and timeline:
// what waits for the person, the current step, who works, how long, the
// last report, what was delivered and merged. Built from the
// workspace the client already has.

// NeedKind is what a task needs from the person.
type NeedKind string

const (
	NeedApproval NeedKind = "approval" // a permission request: approve or reject
	NeedQuestion NeedKind = "question" // an agent asks and waits for an answer
	NeedBlocked  NeedKind = "blocked"  // a member reported it is blocked
	NeedFailed   NeedKind = "failed"   // a member reported it failed
	NeedConflict NeedKind = "conflict" // a member's branch has merge conflicts
	NeedMerge    NeedKind = "merge"    // a member's branch waits to be merged by hand
	NeedSignIn   NeedKind = "signin"   // a sign-in changed under it, or it needs one
	NeedQuota    NeedKind = "quota"    // out of quota
	NeedError    NeedKind = "error"    // the agent failed
)

// NeedItem is one thing a task needs from the person.
type NeedItem struct {
	Kind    NeedKind `json:"kind"`
	AgentID string   `json:"agent_id"`
	Agent   string   `json:"agent"` // its name
	// Text is the thing itself in the agent's words: the command or the
	// request's title, the question, the report, the branch, the error.
	Text string `json:"text"`
	// Approval is the request, for an approval or a question.
	Approval *Approval `json:"approval,omitempty"`
}

// Task phases: the board's three columns (0.0.23: no acceptance).
const (
	PhaseNeeds    = "needs"    // something waits for the person
	PhaseWorking  = "working"  // someone works (or is queued)
	PhaseFinished = "finished" // the work is over: done, idle, asleep or stopped
)

// TaskSummary is what a task's team is doing now.
type TaskSummary struct {
	Task  Task   `json:"task"`
	Lead  string `json:"lead"` // the agent the card opens
	Phase string `json:"phase"`
	Needs []NeedItem
	// Step is the current step (a tool call's title, a short turn title;
	// never a prompt) and StepAgent who takes it.
	Step      string `json:"step,omitempty"`
	StepAgent string `json:"step_agent,omitempty"`
	// Members counts the team's agents (no sub-agent, advisor or history);
	// Working those at work now; Background the background tasks running.
	Members    int `json:"members"`
	Working    int `json:"working"`
	Background int `json:"background"`
	// Since is when the team's current stretch of work began (zero when
	// none works); WorkTime and WaitTime its members' time working and
	// waiting for the person, of what the history tells.
	Since    time.Time     `json:"since,omitzero"`
	WorkTime time.Duration `json:"work_time"`
	WaitTime time.Duration `json:"wait_time"`
	// Report is the lead's last report (else the latest member's), with
	// its status.
	Report       string `json:"report,omitempty"`
	ReportStatus string `json:"report_status,omitempty"`
	Deliverables int    `json:"deliverables"`
	Merged       int    `json:"merged"`        // members' branches merged
	MergeWaiting int    `json:"merge_waiting"` // and waiting to be merged
	CostUSD      float64
	// Ended is when the work stopped (the latest update), for "finished
	// today".
	Ended time.Time `json:"ended,omitzero"`
}

// TeamOf lists a task's current agents: no hand-off history, no ended
// sub-agent.
func TeamOf(w *Workspace, taskID string) []Agent {
	var out []Agent
	for _, a := range w.Agents {
		if a.TaskID == taskID && a.Role != RoleHistory && !a.Planned && !a.Draft && a.BgTask == "" {
			out = append(out, a)
		}
	}
	return out
}

// Summarize says what a task's team is doing now.
func Summarize(w *Workspace, t Task, now time.Time) TaskSummary {
	s := TaskSummary{Task: t, Lead: t.Lead}
	team := TeamOf(w, t.ID)
	in := map[string]Agent{}
	for _, a := range team {
		in[a.ID] = a
	}
	if _, ok := in[s.Lead]; !ok {
		s.Lead = ""
		for _, a := range team {
			if a.Role == RoleLead || s.Lead == "" && a.Role != RoleSubagent {
				s.Lead = a.ID
			}
		}
	}

	// What waits for the person: approvals and questions first, oldest
	// first; then reports, merges, errors.
	aps := append([]Approval(nil), w.Approvals...)
	sort.SliceStable(aps, func(i, j int) bool { return aps[i].Created.Before(aps[j].Created) })
	for i := range aps {
		ap := aps[i]
		a, ok := in[ap.SessionID]
		if !ok && ap.TaskID != t.ID {
			continue
		}
		kind, text := NeedApproval, nonEmpty(ap.Command, ap.Title)
		if ap.Kind == "question" {
			kind = NeedQuestion
			if len(ap.Questions) > 0 {
				text = nonEmpty(ap.Questions[0].Text, ap.Title)
			}
		}
		s.Needs = append(s.Needs, NeedItem{Kind: kind, AgentID: ap.SessionID, Agent: nonEmpty(a.Name, ap.Agent), Text: oneLine(text, 120), Approval: &ap})
	}
	var latest time.Time
	var stepAt time.Time
	for _, a := range team {
		s.CostUSD += a.CostUSD
		if a.Updated.After(latest) {
			latest = a.Updated
		}
		member := !a.NotInTeamStatus()
		if member {
			s.Members++
		}
		switch a.ReportStatus {
		case "blocked", "failed":
			if a.Status != StatusRunning && a.Status != StatusStarting { // it works again: no longer stuck
				k := NeedBlocked
				if a.ReportStatus == "failed" {
					k = NeedFailed
				}
				s.Needs = append(s.Needs, NeedItem{Kind: k, AgentID: a.ID, Agent: a.Name, Text: oneLine(a.ReportSummary, 160)})
			}
		}
		if m := a.Merge; m != nil {
			switch {
			case m.State == MergeMerged:
				s.Merged++
			case len(m.Conflicts) > 0:
				s.MergeWaiting++
				s.Needs = append(s.Needs, NeedItem{Kind: NeedConflict, AgentID: a.ID, Agent: a.Name, Text: m.Branch})
			case m.State == MergeWaiting:
				s.MergeWaiting++
				s.Needs = append(s.Needs, NeedItem{Kind: NeedMerge, AgentID: a.ID, Agent: a.Name, Text: m.Branch})
			}
		}
		switch {
		case a.Status == StatusError || a.State == agents.Error:
			s.Needs = append(s.Needs, NeedItem{Kind: errorKind(nonEmpty(a.Error, a.Activity)), AgentID: a.ID, Agent: a.Name, Text: oneLine(nonEmpty(a.Error, a.Activity), 160)})
		case a.StartedAs != "" && a.SignedInAs != "" && a.StartedAs != a.SignedInAs && a.Status != StatusStopped:
			s.Needs = append(s.Needs, NeedItem{Kind: NeedSignIn, AgentID: a.ID, Agent: a.Name, Text: a.StartedAs})
		}
		busy := Working(a) || a.State == agents.NeedsYou
		if busy && member {
			s.Working++
		}
		for _, bt := range w.BgTasks[a.ID] {
			if bt.Status == "running" {
				s.Background++
			}
		}
		// The step: the one at work updated last.
		if busy {
			if st := StepOf(a); st != "" && (s.Step == "" || a.Updated.After(stepAt)) {
				s.Step, s.StepAgent, stepAt = st, a.Name, a.Updated
			}
		}
		// Time: from the state history.
		for _, sp := range StateSpans(a, time.Time{}, now) {
			switch sp.State {
			case StateWorking:
				s.WorkTime += sp.End.Sub(sp.Start)
			case StateWaiting:
				s.WaitTime += sp.End.Sub(sp.Start)
			}
		}
		if busy {
			if st := workingSince(a, now); !st.IsZero() && (s.Since.IsZero() || st.Before(s.Since)) {
				s.Since = st
			}
		}
	}
	// The report: the lead's, else the latest member's.
	var reportAt time.Time
	leadReported := false
	for _, a := range team {
		if a.ReportStatus == "" || a.ReportStatus == "working" || leadReported {
			continue
		}
		if a.ID == s.Lead || s.Report == "" || a.Updated.After(reportAt) {
			s.Report, s.ReportStatus, reportAt = nonEmpty(a.ReportSummary, a.Activity), a.ReportStatus, a.Updated
			leadReported = a.ID == s.Lead
		}
	}
	for _, d := range w.Deliverables {
		if d.TaskID == t.ID && ShownDeliverable(d, false) {
			s.Deliverables++
		}
	}
	s.Ended = nonZeroTime(latest, t.Updated)

	// The column: the task's State (the snapshot's, states.go) through
	// agents.PhaseOf; the board puts a task with attention items under
	// needs you on top of it (矛盾 13).
	s.Phase = string(agents.PhaseOf(t.State))
	return s
}

// BoardSummary is Summarize with the board's column: a task with
// attention items (w.Attention) needs the person (矛盾 13); one in needs
// by its state with none listed goes where its work is. The board's
// columns and the Overview's column counts both read it.
func BoardSummary(w *Workspace, t Task, now time.Time) TaskSummary {
	s := Summarize(w, t, now)
	if HasTaskAttention(w, t.ID) { // an agent's unread message to the person counts; a report does not
		s.Phase = PhaseNeeds
	} else if s.Phase == PhaseNeeds {
		s.Phase = PhaseFinished
		if s.Working > 0 {
			s.Phase = PhaseWorking
		}
	}
	return s
}

// StepOf is what an agent does now, in a short line: its latest tool
// call's title, else its activity when that says what it does (not its
// prompt, not its task as given).
func StepOf(a Agent) string {
	if a.Step != "" {
		return oneLine(a.Step, 80)
	}
	act := strings.TrimSpace(a.Activity)
	if act == strings.TrimSpace(a.TaskDesc) || strings.HasPrefix(act, "[Paddock") {
		act = ""
	}
	if act == "" {
		if n := len(a.Timeline); n > 0 && a.Timeline[n-1].End.IsZero() {
			return a.Timeline[n-1].Label
		}
		return ""
	}
	return oneLine(act, 80)
}

func errorKind(text string) NeedKind {
	// Paddock's own names, in refusals for other reasons
	l := strings.NewReplacer("quotas page", "", "quota pool", "").Replace(strings.ToLower(text))
	switch {
	case strings.Contains(l, "quota") || strings.Contains(l, "limit") || strings.Contains(l, "额度") || strings.Contains(l, "allowance"):
		return NeedQuota
	case strings.Contains(l, "sign in") || strings.Contains(l, "sign-in") || strings.Contains(l, "login") || strings.Contains(l, "log in") ||
		strings.Contains(l, "unauthorized") || strings.Contains(l, "401") || strings.Contains(l, "登录"):
		return NeedSignIn
	}
	return NeedError
}

// oneLine is s's first line, clipped to n runes.
func oneLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if utf8.RuneCountInString(s) > n {
		r := []rune(s)
		s = strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

func nonZeroTime(ts ...time.Time) time.Time {
	for _, t := range ts {
		if !t.IsZero() {
			return t
		}
	}
	return time.Time{}
}

// ── State spans ────────────────────────────────────────────

// Agent states over time, for the timeline.
const (
	StateWorking = "working"
	StateWaiting = "waiting" // for the person
	StateIdle    = "idle"
	StateAsleep  = "asleep" // stopped, asleep or not started: nothing is drawn
)

// StateSpan is a stretch of one state; Label is what it did (a span's
// label of the agent's own timeline, the current step), when known.
type StateSpan struct {
	Start, End time.Time
	State      string
	Label      string
}

func stateOf(s Status) string {
	st := agents.StateOf(agents.Signals{Process: string(s)})
	switch {
	case agents.Busy(st):
		return StateWorking
	case st == agents.NeedsYou:
		return StateWaiting
	case st == agents.Idle || st == agents.Done:
		return StateIdle
	}
	return StateAsleep
}

// StateSpans are an agent's working, waiting, idle and asleep stretches
// from `from` (zero: all it tells) to now, oldest first; next ones of the
// same state joined. From its status history when the Hub keeps one,
// else from its activity spans and status.
func StateSpans(a Agent, from, now time.Time) []StateSpan {
	var out []StateSpan
	add := func(st string, start, end time.Time, label string) {
		if !from.IsZero() && start.Before(from) {
			start = from
		}
		if end.After(now) {
			end = now
		}
		if !end.After(start) {
			return
		}
		if n := len(out); n > 0 && out[n-1].State == st && !out[n-1].End.Before(start.Add(-time.Second)) {
			if end.After(out[n-1].End) {
				out[n-1].End = end
			}
			if out[n-1].Label == "" {
				out[n-1].Label = label
			}
			return
		}
		out = append(out, StateSpan{Start: start, End: end, State: st, Label: label})
	}
	if len(a.History) > 0 {
		for i, m := range a.History {
			end := now
			if i+1 < len(a.History) {
				end = a.History[i+1].T
			}
			st := stateOf(m.S)
			if st == StateIdle && i == len(a.History)-1 && a.Background {
				st = StateWorking // a background task of it runs
			}
			add(st, m.T, end, spanLabel(a, m.T, end))
		}
		if n := len(out); n > 0 && out[n-1].State == StateWorking && out[n-1].End.Equal(now) {
			out[n-1].Label = nonEmpty(StepOf(a), out[n-1].Label)
		}
		return out
	}
	// No history: the agent's activity spans (the sample's, an older Hub's
	// none: from its start to its last update).
	spans := a.Timeline
	if len(spans) == 0 && !a.Started.IsZero() {
		sp := Span{Start: a.Started, Label: StepOf(a)}
		if s := stateOf(a.Status); s != StateWorking && s != StateWaiting {
			sp.End = a.Updated
		}
		if a.Status == StatusWaiting {
			sp.Kind = "wait"
		}
		spans = []Span{sp}
	}
	for i, sp := range spans {
		if sp.Start.IsZero() {
			// No start known (a sub-agent the program reports without
			// one): from the agent's own start, else nothing; never a bar
			// from the range's far edge.
			if sp.Start = a.Started; sp.Start.IsZero() {
				continue
			}
		}
		end := sp.End
		if end.IsZero() {
			end = now
		}
		if i > 0 {
			prev := spans[i-1].End
			if !prev.IsZero() && sp.Start.After(prev) {
				add(StateIdle, prev, sp.Start, "")
			}
		}
		st := StateWorking
		if sp.Kind == "wait" {
			st = StateWaiting
			if sp.Label == "Workers" { // a lead waiting on its team is not waiting for the person
				st = StateIdle
			}
		}
		add(st, sp.Start, end, sp.Label)
	}
	if n := len(spans); n > 0 && !spans[n-1].End.IsZero() && stateOf(a.Status) == StateIdle {
		add(StateIdle, spans[n-1].End, now, "")
	}
	return out
}

// spanLabel is the label of the agent's own span most of [start, end).
func spanLabel(a Agent, start, end time.Time) string {
	best, bestD := "", time.Duration(0)
	for _, sp := range a.Timeline {
		e := sp.End
		if e.IsZero() {
			e = end
		}
		lo, hi := maxTime(sp.Start, start), minTime(e, end)
		if d := hi.Sub(lo); d > bestD && sp.Label != "" {
			best, bestD = sp.Label, d
		}
	}
	return best
}

// workingSince is when the agent's current stretch of work began.
func workingSince(a Agent, now time.Time) time.Time {
	sp := StateSpans(a, time.Time{}, now)
	for i := len(sp) - 1; i >= 0; i-- {
		if sp[i].State == StateIdle || sp[i].State == StateAsleep {
			if i+1 < len(sp) {
				return sp[i+1].Start
			}
			break
		}
		if i == 0 {
			return sp[0].Start
		}
	}
	if a.Status == StatusRunning || a.Status == StatusStarting {
		return a.Updated
	}
	return time.Time{}
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// ── Timeline events ────────────────────────────────────────

// Timeline event kinds.
const (
	EventDelegated = "delegated"
	EventDone      = "done"
	EventBlocked   = "blocked" // blocked or failed
	EventMerged    = "merged"
	EventError     = "error"
)

// TimelineEvent is a mark on an agent's row of the timeline.
type TimelineEvent struct {
	T       time.Time
	Kind    string
	AgentID string
	Text    string // what it says, for its tooltip
}

// TimelineEvents are the marks of the agents' rows: delegations (on the
// delegating agent's row), reports, merges and errors, oldest first.
func TimelineEvents(w *Workspace, from time.Time) []TimelineEvent {
	var out []TimelineEvent
	name := map[string]string{}
	for _, a := range w.Agents {
		name[a.ID] = a.Name
	}
	for _, m := range w.Messages {
		if m.Time.Before(from) {
			continue
		}
		switch {
		case m.Kind == "task":
			out = append(out, TimelineEvent{T: m.Time, Kind: EventDelegated, AgentID: m.From, Text: nonEmpty(name[m.To], m.To) + ": " + oneLine(m.Text, 200)})
		case m.Kind == "report" && m.Report == "done":
			out = append(out, TimelineEvent{T: m.Time, Kind: EventDone, AgentID: m.From, Text: oneLine(m.Text, 200)})
		case m.Kind == "report" && (m.Report == "blocked" || m.Report == "failed"):
			out = append(out, TimelineEvent{T: m.Time, Kind: EventBlocked, AgentID: m.From, Text: oneLine(m.Text, 200)})
		}
	}
	for _, a := range w.Agents {
		if a.Merge != nil && a.Merge.State == MergeMerged && !a.Merge.Time.IsZero() && !a.Merge.Time.Before(from) {
			out = append(out, TimelineEvent{T: a.Merge.Time, Kind: EventMerged, AgentID: a.ID, Text: a.Merge.Branch + " → " + a.Merge.IntoBranch})
		}
		for _, h := range a.History {
			if h.S == StatusError && !h.T.Before(from) {
				out = append(out, TimelineEvent{T: h.T, Kind: EventError, AgentID: a.ID, Text: oneLine(a.Error, 200)})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].T.Before(out[j].T) })
	return out
}

// firstLine is the first line of s, at most n runes.
func firstLine(s string, n int) string {
	return capRunes(strings.TrimSpace(strings.SplitN(s, "\n", 2)[0]), n)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
