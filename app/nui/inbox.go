package nui

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The attention inbox's state: the items are derived from the workspace
// (client.Inbox); what the person did with them (read, snoozed, opened)
// is the one preference "inbox", keyed by session id and the time of the
// event, so a new event of a session brings its item back.

type inboxState struct {
	marks  client.InboxMarks
	gen    *ui.Signal[int] // bumps with every mark
	loaded bool
	// The derived items are kept while the workspace and the marks are
	// the ones they were made from (and within the same minute: what
	// counts as recent moves with the clock).
	ws     *client.Workspace
	minute int64
	made   int
	items  []client.InboxItem
}

func (s *inboxState) init() { s.gen = ui.NewSignal(0) }

// TabBadger is what a phone's shell implements to show a number on a tab
// (its id in PhoneTabs): on the Board what needs the person, on Reports
// those not read (kit).
type TabBadger interface{ SetTabBadge(id string, n int) }

// TabBadge tells the shell a tab's number; it is told when it changed.
func (a *App) TabBadge(id string, n int) {
	b, ok := a.b.(TabBadger)
	if !ok {
		return
	}
	if was, told := a.badges[id]; told && was == n {
		return
	}
	if a.badges == nil {
		a.badges = map[string]int{}
	}
	a.badges[id] = n
	b.SetTabBadge(id, n)
}

func (a *App) inboxMarks() *client.InboxMarks {
	s := &a.inbox
	if !s.loaded {
		s.loaded = true
		a.LoadPref("inbox", &s.marks)
	}
	return &s.marks
}

func (a *App) saveInbox() {
	s := &a.inbox
	s.gen.Update(func(n int) int { return n + 1 })
	if w := a.ws.Peek(); w != nil && len(w.Agents) > 0 {
		s.marks.Prune(w, time.Now())
	}
	a.SavePref("inbox", s.marks)
}

// Inbox is the sessions that need the person now, the most urgent first,
// followed in a binding.
func (a *App) Inbox() []client.InboxItem {
	w := a.Workspace()
	if w == nil {
		return nil
	}
	m := a.inboxMarks()
	s := &a.inbox
	now := time.Now()
	if gen := s.gen.Get(); s.ws != w || s.minute != now.Unix()/60 || gen != s.made {
		s.ws, s.minute, s.made = w, now.Unix()/60, gen
		s.items = client.Inbox(w, *m, now)
	}
	return s.items
}

// InboxCount is how many sessions need the person.
func (a *App) InboxCount() int { return len(a.Inbox()) }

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
	a.inbox.gen.Get() // followed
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
	if w := a.ws.Peek(); w != nil {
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

// SessionShown records, while the component calling it lasts, that session
// id's conversation is before the person, for "finished since you last
// opened it": as its page shows, and whenever the session moves while it
// does, so that what happens under the person's eyes is not left unread.
func (a *App) SessionShown(p *Page, id string) {
	type seen struct {
		on    bool
		moved int64
		stuck string // what it is stuck on, as Needs you says it
	}
	ui.Watch(func() seen {
		ag, _ := agentIn(p.Workspace(), id)
		stuck := ""
		if w := p.Workspace(); w != nil && Can(w, "approve") {
			for _, it := range client.AttentionForSession(w, id) {
				if it.GoesOnceSeen() {
					stuck += it.SubKind + it.Detail + it.Created.String()
				}
			}
		}
		return seen{p.Route.Active(), ag.Updated.UnixMilli(), stuck}
	}, func(v, was seen) {
		if !v.on {
			return
		}
		if v.stuck != "" && (!was.on || v.stuck != was.stuck) {
			a.SeeSession(id)
		}
		at := time.Now()
		if ag, ok := agentIn(p.Workspace(), id); ok && ag.Updated.After(at) {
			at = ag.Updated
		}
		if !was.on || v.moved > a.inboxMarks().Opened[id] {
			a.readSessionMessages(id, at)
			a.inboxMarks().Open(id, at)
			a.saveInbox()
		}
	})
}

// agentIn is agent id of a workspace.
func agentIn(w *client.Workspace, id string) (client.Agent, bool) {
	if w != nil {
		for _, ag := range w.Agents {
			if ag.ID == id {
				return ag, true
			}
		}
	}
	return client.Agent{}, false
}

// SeeSession tells the Hub that the person has conversation id before them.
// Quietly: a Hub before 0.0.33 knows nothing of it.
func (a *App) SeeSession(id string) {
	src, ok := a.b.Source().(interface {
		SeeSession(ctx context.Context, id string) error
	})
	if !ok {
		return
	}
	a.Background(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := src.SeeSession(ctx, id)
		cancel()
		if err == nil {
			a.Update(a.reloadWorkspace)
		}
	})
}

func (a *App) readSessionMessages(id string, through time.Time) {
	var ids []int64
	for _, item := range client.AttentionForSession(a.ws.Peek(), id) {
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
