package client

import (
	"sort"
	"strings"
	"time"
)

// The attention inbox: the sessions that need the person, derived from
// the workspace (nothing is stored but which ones were seen, InboxMarks).
// A session is there for one reason, the most urgent it has:
//
//   - approval or question: an agent waits for an answer;
//   - error: it stopped with an error;
//   - message: an agent wrote to the person on the team bus ("you");
//   - finished: a turn ended and nobody opened the session since.
//
// Every reason has the time of its event. A mark made on an item is kept
// with that time, so a later event of the session brings it back.

// InboxReason is why a session is in the inbox.
type InboxReason string

const (
	InboxApproval InboxReason = "approval"
	InboxQuestion InboxReason = "question"
	InboxError    InboxReason = "error"
	InboxMessage  InboxReason = "message"
	InboxFinished InboxReason = "finished"
)

// inboxRecent is how far back an unread finish or message counts: the
// history of sessions nobody opened is not an inbox.
const inboxRecent = 3 * 24 * time.Hour

// InboxItem is one session that needs the person.
type InboxItem struct {
	SessionID string      `json:"session_id"`
	TaskID    string      `json:"task_id,omitempty"`
	Title     string      `json:"title"` // its task's
	Name      string      `json:"name"`  // the agent's
	Program   string      `json:"program"`
	Icon      string      `json:"icon"`
	Reason    InboxReason `json:"reason"`
	// Detail is what the agent says about it: the request's title, the
	// question, the error, the message, what it did last.
	Detail string    `json:"detail,omitempty"`
	Count  int       `json:"count,omitempty"` // approvals waiting on the session
	Time   time.Time `json:"time"`            // of the event
	Status Status    `json:"status"`
}

// Urgent is for what blocks an agent: approvals and questions.
func (i InboxItem) Urgent() bool { return i.Reason == InboxApproval || i.Reason == InboxQuestion }

// InboxMarks are what the person did with the inbox, kept by the app
// between launches. Times are Unix milliseconds.
type InboxMarks struct {
	// Read: session id → the time of the event marked as read.
	Read map[string]int64 `json:"read,omitempty"`
	// Snoozed: session id → the event and status it was snoozed at; it
	// comes back when either differs.
	Snoozed map[string]Snooze `json:"snoozed,omitempty"`
	// Opened: session id → when its page last showed.
	Opened map[string]int64 `json:"opened,omitempty"`
}

// Snooze is an item put away until something new happens to its session.
type Snooze struct {
	At     int64  `json:"at"`
	Status Status `json:"status"`
}

// MarkRead hides the item and what happened before it.
func (m *InboxMarks) MarkRead(i InboxItem) {
	if m.Read == nil {
		m.Read = map[string]int64{}
	}
	m.Read[i.SessionID] = max(m.Read[i.SessionID], i.Time.UnixMilli())
}

// Snooze hides the item until its session has new activity.
func (m *InboxMarks) Snooze(i InboxItem) {
	if m.Snoozed == nil {
		m.Snoozed = map[string]Snooze{}
	}
	m.Snoozed[i.SessionID] = Snooze{At: i.Time.UnixMilli(), Status: i.Status}
}

// Open records that the session's page showed at t.
func (m *InboxMarks) Open(id string, t time.Time) {
	if m.Opened == nil {
		m.Opened = map[string]int64{}
	}
	m.Opened[id] = max(m.Opened[id], t.UnixMilli())
}

// Prune forgets the marks of sessions the workspace no longer has, and
// the openings older than a month.
func (m *InboxMarks) Prune(w *Workspace, now time.Time) {
	have := map[string]bool{}
	for _, a := range w.Agents {
		have[a.ID] = true
	}
	for id := range m.Read {
		if !have[id] {
			delete(m.Read, id)
		}
	}
	for id := range m.Snoozed {
		if !have[id] {
			delete(m.Snoozed, id)
		}
	}
	for id, t := range m.Opened {
		if !have[id] || now.UnixMilli()-t > 30*24*60*60*1000 {
			delete(m.Opened, id)
		}
	}
}

// Matters tells whether what an agent does is the person's business: not
// a sub-agent's, nor any member's while a lead of its task answers for it
// (a delegated member's role is often its own word, "frontend", "backend";
// the advisor too), unless the person started it. A lead that is stopped
// still answers for its members: the board shows them under it.
func Matters(w *Workspace, a Agent) bool {
	switch a.Role {
	case RoleSubagent, RoleHistory:
		return false
	case RoleLead, RoleSecretary:
	default:
		if IsHuman(a.DelegatedBy) {
			return true // the person started it themselves (added under an agent, a split line)
		}
		for _, t := range w.Tasks {
			if t.ID == a.TaskID && t.Lead != "" && t.Lead != a.ID {
				return false
			}
		}
	}
	return true
}

// IsHuman says whether a team message's address is the person.
func IsHuman(s string) bool {
	switch strings.ToLower(s) {
	case "you", "human", "user", "me":
		return true
	}
	return false
}

// Inbox lists the sessions that need the person, the most urgent first
// (what blocks an agent, errors, then the rest), the newest first within.
func Inbox(w *Workspace, m InboxMarks, now time.Time) []InboxItem {
	if w == nil {
		return nil
	}
	tasks := map[string]Task{}
	for _, t := range w.Tasks {
		tasks[t.ID] = t
	}
	var out []InboxItem
	for _, a := range w.Agents {
		if a.Role == RoleSubagent || a.Role == RoleHistory || a.HandedTo != "" {
			continue // hand-off history: its work goes on in another
		}
		base := InboxItem{SessionID: a.ID, TaskID: a.TaskID, Title: tasks[a.TaskID].Title, Name: a.Name, Program: a.ProgramName, Icon: a.Icon, Status: a.Status}
		if base.Title == "" {
			base.Title = a.Name
		}
		var events []InboxItem
		// Waiting on an answer: the newest request stamps the event.
		var ask []Approval
		for _, ap := range w.Approvals {
			if ap.SessionID == a.ID {
				ask = append(ask, ap)
			}
		}
		if len(ask) > 0 {
			it := base
			it.Reason, it.Count = InboxApproval, len(ask)
			for _, ap := range ask {
				if ap.Created.After(it.Time) {
					it.Time = ap.Created
				}
				if ap.Kind == "question" && it.Reason != InboxQuestion {
					it.Reason, it.Detail = InboxQuestion, ap.Title
				} else if it.Reason == InboxApproval && it.Detail == "" {
					it.Detail = ap.Title
				}
			}
			events = append(events, it)
		}
		if a.Status == StatusError {
			it := base
			it.Reason, it.Detail, it.Time = InboxError, a.Activity, a.Updated
			events = append(events, it)
		}
		var said *TeamMessage
		for i, msg := range w.Messages {
			// Paddock's own notes are not what the agent said.
			if msg.From == a.ID && IsHuman(msg.To) && Preview(msg.Text) != "" && (said == nil || msg.Time.After(said.Time)) {
				said = &w.Messages[i]
			}
		}
		if said != nil && now.Sub(said.Time) < inboxRecent {
			it := base
			it.Reason, it.Detail, it.Time = InboxMessage, Preview(said.Text), said.Time
			events = append(events, it)
		}
		over := TurnOver(a)
		if (a.Status == StatusIdle || a.Status == StatusDone || a.Asleep) && !a.Background && a.Turns > 0 && Matters(w, a) && now.Sub(over) < inboxRecent {
			it := base
			it.Reason, it.Detail, it.Time = InboxFinished, a.Activity, over
			events = append(events, it)
		}
		for _, it := range events {
			if !hidden(it, m) {
				out = append(out, it)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if ui, uj := rank(out[i]), rank(out[j]); ui != uj {
			return ui < uj
		}
		return out[i].Time.After(out[j].Time)
	})
	return out
}

func rank(i InboxItem) int {
	switch {
	case i.Urgent():
		return 0
	case i.Reason == InboxError:
		return 1
	}
	return 2
}

// hidden says whether the person has dealt with the event: marked it,
// snoozed it, or (for what an agent did, not for what it waits for) opened
// the session since.
func hidden(i InboxItem, m InboxMarks) bool {
	at := i.Time.UnixMilli()
	if at <= m.Read[i.SessionID] {
		return true
	}
	if s, ok := m.Snoozed[i.SessionID]; ok && at <= s.At && i.Status == s.Status {
		return true
	}
	return !i.Urgent() && at <= m.Opened[i.SessionID]
}
