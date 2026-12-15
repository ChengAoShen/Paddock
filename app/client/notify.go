package client

// What deserves a notification, decided from two workspaces (the one
// before a refresh and the one after) so that every event notifies once.
// What needs the person (an approval, an agent stopped, a message) is a
// new item of the Hub's Needs-You queue (Workspace.Attention), the one
// source the Secretary's brief and the Hub's phone pushes read too; an
// agent's turn ending is a status change, which happens once; a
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

// Notice is one event to show in a desktop notification or sealed phone preview.
type Notice struct {
	Kind        string
	SessionID   string // what to open; "" opens the page of the kind
	AgentName   string
	ProjectName string
	Title       string // the task's, the account's
	Detail      string // what the agent says; the window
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
	projects := map[string]string{}
	for _, p := range next.Projects {
		projects[p.ID] = p.Name
	}
	agentNotice := func(a Agent, kind, detail string) Notice {
		name := a.Name
		if name == "" || (a.Role == RoleLead && a.TaskID == a.ID && name == "Lead") {
			name = a.ProgramName
		}
		if name == "" {
			name = a.Program
		}
		return Notice{Kind: kind, SessionID: a.ID, Title: titleForNotice(a, tasks), AgentName: name, ProjectName: projects[tasks[a.TaskID].ProjectID], Detail: detail}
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
	// A turn that ended is a status change; it is not in the Needs-You
	// queue, so it is told from the two workspaces.
	before := map[string]Agent{}
	for _, a := range prev.Agents {
		before[a.ID] = a
	}
	for _, a := range next.Agents {
		was, known := before[a.ID]
		if !known || was.Status == a.Status || a.Role == RoleSubagent {
			continue
		}
		if (a.Status == StatusIdle || a.Status == StatusDone) && Matters(next, a) && (was.Status == StatusRunning || was.Status == StatusStarting) {
			add(agentNotice(a, NoticeDone, a.Activity))
		}
	}
	// What needs the person comes from the Hub's one Needs-You queue
	// (Workspace.Attention): an item new since prev is told once.
	for _, it := range NewAttention(prev, next) {
		if kind := noticeKindOf(it); kind != "" {
			add(attentionNotice(it, kind))
		}
	}
	return out
}

// NewAttention are the items of next's Needs-You queue that were not in
// prev's, in the queue's order.
func NewAttention(prev, next *Workspace) []AttentionItem {
	if prev == nil || next == nil {
		return nil
	}
	seen := make(map[string]bool, len(prev.Attention))
	for _, it := range prev.Attention {
		seen[it.ID] = true
	}
	var out []AttentionItem
	for _, it := range next.Attention {
		if !seen[it.ID] {
			out = append(out, it)
		}
	}
	return out
}

// noticeKindOf is the notification kind of a Needs-You item: an approval,
// a stop (blocked, failed, an error, a conflict), a message; "" for the
// rest (a deadline, work to review), which are not notified.
func noticeKindOf(it AttentionItem) string {
	switch it.Kind {
	case AttentionApproval:
		return NoticeApprovals
	case AttentionBlocked:
		return NoticeErrors
	case AttentionMessage:
		return NoticeMentions
	}
	return ""
}

// attentionNotice is a Needs-You item as a notification: an approval
// says who asks and what (its title), the rest the task and the detail.
func attentionNotice(it AttentionItem, kind string) Notice {
	n := Notice{Kind: kind, SessionID: it.SessionID, AgentName: it.Agent, ProjectName: it.ProjectName, Title: it.Title, Detail: it.Detail}
	if kind == NoticeApprovals {
		n.Title, n.Detail = it.Agent, it.Title
	}
	if n.Title == "" {
		n.Title = it.Agent
	}
	return n
}

func titleForNotice(a Agent, tasks map[string]Task) string {
	if title := tasks[a.TaskID].Title; title != "" {
		return title
	}
	return a.Name
}
