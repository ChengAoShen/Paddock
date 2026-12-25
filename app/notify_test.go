//go:build !ios && !android

package main

import (
	"strings"
	"testing"

	"paddock/app/client"
)

func TestNoticeTextAndTarget(t *testing.T) {
	old := settings.get().Language
	settings.update(func(s *Settings) { s.Language = "en" })
	t.Cleanup(func() { settings.update(func(s *Settings) { s.Language = old }) })
	for _, c := range []struct {
		n           client.Notice
		title, body string
		path        string
	}{
		{client.Notice{Kind: client.NoticeDone, SessionID: "a1", Title: "Fix the test"}, "Fix the test", "Finished its turn and waits for you", "/session/a1"},
		{client.Notice{Kind: client.NoticeErrors, SessionID: "a2", Title: "Pricing", Detail: "limit  reached\n"}, "Pricing", "Stopped with an error: limit reached", "/session/a2"},
		{client.Notice{Kind: client.NoticeErrors, SessionID: "a2", Title: "Pricing"}, "Pricing", "Stopped with an error", "/session/a2"},
		{client.Notice{Kind: client.NoticeQuota, Title: "Claude Max", Detail: "5h"}, "Claude Max", "Its 5h limit is nearly used up", "/quotas"},
		{client.Notice{Kind: client.NoticeMentions, SessionID: "a3", Title: "Lead", Detail: "need you"}, "Lead", "Messaged you: need you", "/session/a3"},
		{client.Notice{Kind: client.NoticeApprovals, SessionID: "a4", Title: "Codex · Backend", Detail: "Run it"}, "Codex · Backend", "Needs your approval: Run it", "/session/a4"},
	} {
		if title, body := noticeText(c.n); title != c.title || body != c.body {
			t.Errorf("%+v: %q / %q", c.n, title, body)
		}
		if got := noticeTarget(c.n); got != c.path {
			t.Errorf("%+v opens %q", c.n, got)
		}
		if got := pathOfNotice("paddock:" + c.path + "#123"); got != c.path {
			t.Errorf("id of %q read as %q", c.path, got)
		}
	}
	if pathOfNotice("someone-else") != "" {
		t.Error("another notification's id is not ours")
	}
	if got := clip(strings.Repeat("x", 200), 10); len([]rune(got)) != 10 {
		t.Errorf("clip: %q", got)
	}
}

// What phones are told from here: finished turns and quotas, by kind;
// never what needs the person (the Hub's own watcher reads the queue).
func TestPushCounts(t *testing.T) {
	got := pushCounts([]client.Notice{
		{Kind: client.NoticeDone}, {Kind: client.NoticeDone}, {Kind: client.NoticeApprovals}, {Kind: client.NoticeQuota}, {Kind: client.NoticeMentions},
	})
	if len(got) != 2 || got["done"] != 2 || got["quota"] != 1 {
		t.Fatalf("%v", got)
	}
}

func TestNotifyWantedFollowsSettings(t *testing.T) {
	old := settings.get().Notify
	t.Cleanup(func() { settings.update(func(s *Settings) { s.Notify = old }) })
	settings.update(func(s *Settings) { s.Notify = NotifySettings{Done: true} })
	for kind, want := range map[string]bool{"approvals": false, "done": true, "errors": false, "quota": false, "mentions": false, "other": false} {
		if got := notifyWanted(kind); got != want {
			t.Errorf("%s: %v", kind, got)
		}
	}
}

// A tapped push opens the page of its kind, in the tab it belongs to.
func TestPushPath(t *testing.T) {
	for data, want := range map[string]string{
		`{"kind":"approvals"}`: "/board", `{"kind":"done"}`: "/board", `{"kind":"errors"}`: "/board", `{"kind":"mentions"}`: "/board", `{"kind":"quota"}`: "/quotas",
		`{"aps":{"alert":{"body":"2 approvals waiting"}}}`: "/board", `{"kind":"other"}`: "", ``: "", `not json`: "",
	} {
		if got := pushPath([]byte(data)); got != want {
			t.Errorf("%s opens %q, want %q", data, got, want)
		}
	}
}
