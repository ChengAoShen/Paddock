package client

import "strings"

// What deserves a notification, decided from two workspaces (the one
// before a refresh and the one after) so that every event notifies once:
// an agent's turn ending is a status change, which happens once; a
// subscription running out is told once for as long as its window stays
// over the threshold.

// Notice kinds; the Settings toggles and the push kinds of the Hub.
const (
	NoticeApprovals = "approvals"
	NoticeDone      = "done"
	NoticeErrors    = "errors"
	NoticeQuota     = "quota"
	NoticeMentions  = "mentions"
)

// QuotaNotifyAt is how much of a window is used when its subscription
// counts as nearly used up.
const QuotaNotifyAt = 90

// NotifyKinds are the kinds of notification the person wants.
type NotifyKinds struct {
	Approvals, Done, Errors, Quota, Mentions bool
}

func (k NotifyKinds) wants(kind string) bool {
	switch kind {
	case NoticeApprovals:
		return k.Approvals
	case NoticeDone:
		return k.Done
	case NoticeErrors:
		return k.Errors
	case NoticeQuota:
		return k.Quota
	case NoticeMentions:
		return k.Mentions
	}
	return false
}

// Notice is one thing to tell the person. Its Title and Detail are for
// this machine's own notifications; what goes to a phone through the
// relay is only the kind and how many.
type Notice struct {
	Kind      string
	SessionID string // what to open; "" opens the page of the kind
	Title     string // the task's, the account's
	Detail    string // what the agent says; the window
}

// Notices decides what to notify when the workspace goes from prev to
// next. viewing is the session the person is looking at in a focused
// window (none: ""), which never notifies. sent holds the quota windows
// already told, and is updated: a window is told once, again only after
// it fell under the threshold (its reset). A first workspace (prev nil)
// notifies nothing; it is the baseline.
func Notices(prev, next *Workspace, on NotifyKinds, viewing string, sent map[string]bool) []Notice {
	if next == nil {
		return nil
	}
	var out []Notice
	add := func(n Notice) {
		if on.wants(n.Kind) && (n.SessionID == "" || n.SessionID != viewing) {
			out = append(out, n)
		}
	}
	tasks := map[string]Task{}
	for _, t := range next.Tasks {
		tasks[t.ID] = t
	}
	title := func(a Agent) string {
		if t := tasks[a.TaskID].Title; t != "" {
			return t
		}
		return a.Name
	}
	// Quota windows: told while over the threshold, forgotten under it.
	for _, acc := range next.Accounts {
		for _, win := range acc.Windows {
			if win.Kind == "balance" {
				continue
			}
			key := acc.ID + "|" + win.Kind + "|" + win.Scope
			if win.UsedPercent < QuotaNotifyAt {
				delete(sent, key)
				continue
			}
			if sent[key] {
				continue
			}
			if sent != nil {
				sent[key] = true
			}
			if prev != nil {
				label := win.Kind
				if win.Scope != "" {
					label += " " + win.Scope
				}
				add(Notice{Kind: NoticeQuota, Title: acc.Label, Detail: label})
			}
		}
	}
	if prev == nil {
		return out
	}
	before := map[string]Agent{}
	for _, a := range prev.Agents {
		before[a.ID] = a
	}
	for _, a := range next.Agents {
		was, known := before[a.ID]
		if !known || was.Status == a.Status || a.Role == RoleSubagent {
			continue
		}
		switch {
		case a.Status == StatusError:
			add(Notice{Kind: NoticeErrors, SessionID: a.ID, Title: title(a), Detail: a.Activity})
		case (a.Status == StatusIdle || a.Status == StatusDone) && Matters(next, a) && (was.Status == StatusRunning || was.Status == StatusStarting):
			add(Notice{Kind: NoticeDone, SessionID: a.ID, Title: title(a), Detail: a.Activity})
		}
	}
	seen := map[string]bool{}
	for _, ap := range prev.Approvals {
		seen[ap.ID] = true
	}
	for _, ap := range next.Approvals {
		if !seen[ap.ID] {
			add(Notice{Kind: NoticeApprovals, SessionID: ap.SessionID, Title: ap.Agent, Detail: ap.Title})
		}
	}
	said := map[string]bool{}
	for _, m := range prev.Messages {
		said[m.ID] = true
	}
	names := map[string]Agent{}
	for _, a := range next.Agents {
		names[a.ID] = a
	}
	for _, m := range next.Messages {
		a, ok := names[m.From]
		if said[m.ID] || !IsHuman(m.To) || strings.EqualFold(m.From, "you") || !ok || a.Role == RoleSubagent || Preview(m.Text) == "" {
			continue
		}
		add(Notice{Kind: NoticeMentions, SessionID: a.ID, Title: title(a), Detail: Preview(m.Text)})
	}
	return out
}
