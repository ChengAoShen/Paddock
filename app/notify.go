//go:build !ios && !android

package main

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"

	"paddock/app/client"
	"paddock/internal/remote"
)

// What the desktop tells the person while they are elsewhere: a system
// notification for an approval, a finished turn, an error, a subscription
// nearly used up and a message from an agent, each when its setting in
// Settings is on. Clicking one opens its session (or the page of its
// kind). Finished turns and quotas go to paired phones as pushes through
// the Hub hosted here; what needs the person (approvals, stops, messages)
// reaches phones from the Hub's own watcher, from the same queue.
//
// client.Notices decides, from the workspace before a refresh and the one
// after, so an event notifies once. Nothing is told for the session open
// in a focused window, nor for the sample workspace.

// maxNotices is how many notifications one refresh shows by themselves;
// more are told as a single one that opens the inbox.
const maxNotices = 3

var notifySent = map[string]bool{} // quota windows already told; the main thread's

// notifyWorkspace is told each workspace the data layer reads, with the
// one before it (nil for the first of a source).
func notifyWorkspace(prev, next *client.Workspace) {
	d := desktop
	if d == nil || next == nil {
		return
	}
	mygo.RunOnMain(func() {
		s := settings.get().Notify
		on := client.NotifyKinds{Approvals: s.Approvals, Done: s.Done, Errors: s.Errors, Quota: s.Quota, Mentions: s.Mentions}
		notices := client.Notices(prev, next, on, d.viewingSession(), notifySent)
		if len(notices) == 0 || next.Source == "mock" {
			return
		}
		go deliverNotices(notices)
	})
}

// viewingSession is the session the person is looking at: shown in the
// focused main window, or in the focused window of its terminal.
func (d *desktopShell) viewingSession() string {
	if d.win == nil || !d.win.IsVisible() {
		return ""
	}
	if d.win.IsFocused() {
		if id, ok := strings.CutPrefix(nuiApp.Router.Path(), "/session/"); ok {
			id, _, _ = strings.Cut(id, "?")
			id, _, _ = strings.Cut(id, "/")
			return id
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for key, tw := range d.terms {
		if tw.win != nil && tw.win.IsFocused() {
			if id, _, _ := strings.Cut(key, "/"); id != "" {
				return id
			}
		}
	}
	return ""
}

// deliverNotices shows the notices on this machine and tells phones.
func deliverNotices(notices []client.Notice) {
	shown := notices
	if len(shown) > maxNotices {
		shown = shown[:maxNotices]
	}
	for _, n := range shown {
		title, body := noticeText(n)
		showNotice(title, body, noticeTarget(n))
	}
	if more := len(notices) - len(shown); more > 0 {
		showNotice("Paddock", fmt.Sprintf(tr("%d more need your attention", "另有 %d 项需要你处理"), more), "/sessions")
	}
	cur, _, _ := hubHosting.running()
	if cur == nil {
		return
	}
	previews := make(map[string]*remote.PushPreview)
	latest := make(map[string]client.Notice)
	for _, notice := range notices {
		latest[notice.Kind] = notice
	}
	for kind, notice := range latest {
		if kind == client.NoticeDone {
			if live, ok := data.source().(*client.Live); ok {
				notice.Detail = live.CompletionText(notice.SessionID)
			}
		}
		previews[kind] = phonePreview(notice)
	}
	for kind, n := range pushCounts(notices) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		reached, err := cur.NotifyPreview(ctx, kind, n, previews[kind])
		cancel()
		if err != nil {
			log.Printf("notify phones (%s): %v", kind, err)
		} else if reached > 0 {
			log.Printf("notified %d devices: %d %s", reached, n, kind)
		}
	}
}

// pushCounts is how many events of each kind phones are told of: finished
// turns and quotas. What needs the person (approvals, stops, messages) is
// not among them: the Hub's own watcher tells phones of those, from the
// same Needs-You queue (hubserve watchAttention).
func pushCounts(notices []client.Notice) map[string]int {
	out := map[string]int{}
	for _, n := range notices {
		if n.Kind == client.NoticeDone || n.Kind == client.NoticeQuota {
			out[n.Kind]++
		}
	}
	return out
}

// noticeTarget is the page a notification opens: its session, or the page
// its kind belongs to.
func noticeTarget(n client.Notice) string {
	switch {
	case n.SessionID != "":
		return "/session/" + n.SessionID
	case n.Kind == client.NoticeQuota:
		return "/quotas"
	}
	return "/sessions"
}

// noticeText is a notification's title and body, in the UI's language.
// They are for this machine only; a phone's push has no such text.
func noticeText(n client.Notice) (title, body string) {
	title = n.Title
	if title == "" {
		title = "Paddock"
	}
	detail := clip(n.Detail, 140)
	with := func(en, zh string) string {
		if detail == "" {
			return strings.TrimRight(tr(en, zh), ":： ")
		}
		return fmt.Sprintf(tr(en+" %s", zh+" %s"), detail)
	}
	switch n.Kind {
	case client.NoticeApprovals:
		return title, with("Needs your approval:", "等待你的审批：")
	case client.NoticeDone:
		return title, tr("Finished its turn and waits for you", "已完成，等待你的下一步")
	case client.NoticeErrors:
		return title, with("Stopped with an error:", "出了问题，已停下：")
	case client.NoticeQuota:
		return title, fmt.Sprintf(tr("Its %s limit is nearly used up", "%s 额度即将用完"), n.Detail)
	case client.NoticeMentions:
		return title, with("Messaged you:", "给你发了消息：")
	}
	return title, detail
}

// clip shortens s to n characters on one line.
func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// showNotice posts a system notification whose click opens path. Its ID
// carries the path (App.OnNotificationClick gets it, also after a restart),
// made unique by a time so that a notification does not replace another.
func showNotice(title, body, path string) {
	if !mygo.NotificationsSupported() {
		return
	}
	n := mygo.NewNotification(mygo.NotificationOptions{ID: fmt.Sprintf("paddock:%s#%d", path, time.Now().UnixNano()), Title: title, Body: body})
	if err := n.Show(); err != nil {
		log.Printf("notification: %v", err)
	}
}

// pathOfNotice is the page in a notification's ID ("" for another's).
func pathOfNotice(id string) string {
	p, ok := strings.CutPrefix(id, "paddock:")
	if !ok {
		return ""
	}
	p, _, _ = strings.Cut(p, "#")
	return p
}

// noticeClicked brings the window forward on the page of the notification.
func (d *desktopShell) noticeClicked(id string) {
	path := pathOfNotice(id)
	if path == "" {
		return
	}
	d.win.Show()
	d.win.Focus()
	d.go_(path)
}

func phonePreview(n client.Notice) *remote.PushPreview {
	title := remote.PreviewTitle(n.AgentName, n.ProjectName, n.Title)
	switch n.Kind {
	case client.NoticeDone:
		return remote.NewPushPreview(title, "Finished", "已完成", n.Detail)
	case client.NoticeErrors:
		return remote.NewPushPreview(title, "Stopped with an error", "出了问题，已停下", n.Detail)
	case client.NoticeMentions:
		return remote.NewPushPreview(title, "Messaged you", "给你发了消息", n.Detail)
	case client.NoticeQuota:
		return remote.NewPushPreview(title, "Subscription nearly used up", "订阅额度即将用完", n.Detail)
	}
	return nil
}
