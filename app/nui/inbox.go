package nui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"paddock/app/client"
)

// The attention inbox's state: the items are derived from the workspace
// (client.Inbox); what the person did with them (read, snoozed, opened)
// is the one preference "inbox", keyed by session id and the time of the
// event, so a new event of a session brings its item back.

type inboxState struct {
	marks    client.InboxMarks
	loaded   bool
	shown    map[string]time.Time // when each session's page last drew
	reported int                  // the count the shell was last told (-1: none)
	// The derived items are kept while the workspace and the marks are
	// the ones they were made from (and within the same minute: what
	// counts as recent moves with the clock).
	ws     *client.Workspace
	minute int64
	gen    int // bumps with every mark
	made   int
	items  []client.InboxItem
}

// InboxBadger is what the shell may implement to show how many sessions
// need the person (a phone's Conversations tab).
type InboxBadger interface{ SetInboxBadge(n int) }

func (a *App) inboxMarks() *client.InboxMarks {
	s := &a.inbox
	if !s.loaded {
		s.loaded = true
		s.reported = -1
		a.LoadPref("inbox", &s.marks)
	}
	return &s.marks
}

func (a *App) saveInbox() {
	s := &a.inbox
	s.gen++
	if w := a.ws; w != nil && len(w.Agents) > 0 {
		s.marks.Prune(w, time.Now())
	}
	a.SavePref("inbox", s.marks)
	a.reportInbox()
}

// Inbox is the sessions that need the person now, the most urgent first.
func (a *App) Inbox() []client.InboxItem {
	w := a.Workspace()
	if w == nil {
		return nil
	}
	m := a.inboxMarks()
	s := &a.inbox
	now := time.Now()
	if s.ws != w || s.minute != now.Unix()/60 || s.gen != s.made {
		s.ws, s.minute, s.made = w, now.Unix()/60, s.gen
		s.items = client.Inbox(w, *m, now)
	}
	return s.items
}

// InboxCount is how many sessions need the person.
func (a *App) InboxCount() int { return len(a.Inbox()) }

// reportInbox tells the shell the count when it changed.
func (a *App) reportInbox() {
	b, ok := a.b.(InboxBadger)
	if !ok {
		return
	}
	n := a.InboxCount()
	if n != a.inbox.reported {
		a.inbox.reported = n
		b.SetInboxBadge(n)
	}
}

// InboxRead marks the item as read: it stays away until its session has a
// newer event.
func (a *App) InboxRead(i client.InboxItem) {
	a.inboxMarks().MarkRead(i)
	if i.Reason == client.InboxMessage {
		a.readSessionMessages(i.SessionID, i.Time)
	}
	a.saveInbox()
}

// ReportUnread: a report newer than the person's last look at its
// conversation or at the report itself. The same mark as the blue dot.
func (a *App) ReportUnread(r client.Report) bool {
	at := r.Time.UnixMilli()
	m := a.inboxMarks()
	return r.Latest && time.Since(r.Time) < 3*24*time.Hour && at > m.Opened[r.SessionID] && at > m.Read[r.SessionID]
}

// ReportRead records that the person read a report where it stands, which
// says what its conversation came to: both are read.
func (a *App) ReportRead(r client.Report) {
	if !a.ReportUnread(r) {
		return
	}
	at := r.Time
	if w := a.ws; w != nil {
		for _, ag := range w.Agents {
			// The turn's end is told a moment after the report is kept.
			if over := client.TurnOver(ag); ag.ID == r.SessionID && over.After(at) && over.Sub(at) < 30*time.Second {
				at = over
			}
		}
	}
	a.inboxMarks().Open(r.SessionID, at)
	a.saveInbox()
}

// InboxSnooze puts the item away until its session has new activity.
func (a *App) InboxSnooze(i client.InboxItem) {
	a.inboxMarks().Snooze(i)
	a.saveInbox()
}

// SessionShown records that a session's page is showing, for "finished
// since you last opened it". The page draws often; the record is made when
// the page opens anew (it had not drawn for a few seconds) and whenever the
// session has moved since, so that what happens under the person's eyes is
// not left unread.
func (a *App) SessionShown(id string) {
	s := &a.inbox
	m := a.inboxMarks()
	if s.shown == nil {
		s.shown = map[string]time.Time{}
	}
	now := time.Now()
	fresh := now.Sub(s.shown[id]) > 3*time.Second
	s.shown[id] = now
	at := now
	if w := a.ws; w != nil {
		for _, ag := range w.Agents {
			if ag.ID == id && ag.Updated.After(at) {
				at = ag.Updated
			}
		}
	}
	moved := false
	if w := a.ws; w != nil {
		for _, ag := range w.Agents {
			moved = moved || (ag.ID == id && ag.Updated.UnixMilli() > m.Opened[id])
		}
	}
	if fresh || moved {
		a.readSessionMessages(id, at)
		m.Open(id, at)
		a.saveInbox()
	}
}

func (a *App) readSessionMessages(id string, through time.Time) {
	var ids []int64
	for _, item := range client.AttentionForSession(a.ws, id) {
		if item.Kind == client.AttentionMessage && !item.Created.After(through) {
			if messageID, err := strconv.ParseInt(strings.TrimPrefix(item.ID, "message:"), 10, 64); err == nil {
				ids = append(ids, messageID)
			}
		}
	}
	if len(ids) > 0 {
		a.Do(func(ctx context.Context, s client.Source) error {
			if reader, ok := s.(interface {
				ReadMessages(context.Context, []int64) error
			}); ok {
				return reader.ReadMessages(ctx, ids)
			}
			return nil
		}, nil)
	}
}

// NextAttention opens the next session that needs the person after the one
// shown (the first when none is): the menu's ⌘J and the palette. It walks
// the sessions of the items the "needs you" number counts
// (client.NeedsYouOf), then, when none waits, the inbox's (finished,
// unread).
func (a *App) NextAttention() {
	var ids []string
	if w := a.Workspace(); w != nil {
		for _, it := range client.NeedsYouItems(w.Attention) {
			if it.SessionID != "" && !slices.Contains(ids, it.SessionID) {
				ids = append(ids, it.SessionID)
			}
		}
	}
	if len(ids) == 0 {
		for _, it := range a.Inbox() {
			ids = append(ids, it.SessionID)
		}
	}
	if len(ids) == 0 {
		a.Toast(T("Nothing needs your attention"))
		return
	}
	cur := ""
	if head, rest := splitPath(a.Router.Path()); head == "session" {
		cur, _, _ = strings.Cut(rest, "/")
	}
	next := ids[0]
	if i := slices.Index(ids, cur); i >= 0 {
		next = ids[(i+1)%len(ids)]
	}
	a.Go("/session/" + next)
}
