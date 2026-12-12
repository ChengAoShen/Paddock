package home

import (
	"testing"
	"time"

	"paddock/app/nui"
)

func TestParseBotProposal(t *testing.T) {
	nui.SetLang("en")
	// Friday, 2026-12-11 10:00 local.
	now := time.Date(2026, 12, 11, 10, 0, 0, 0, time.Local)

	t.Run("cn event tomorrow", func(t *testing.T) {
		p := parseBotProposal("明天 14:30 交组会幻灯片", now)
		if p == nil || p.kind != proposalEvent {
			t.Fatalf("got %+v", p)
		}
		if p.title != "交组会幻灯片" {
			t.Fatalf("title = %q", p.title)
		}
		want := time.Date(2026, 12, 12, 14, 30, 0, 0, time.Local)
		if !p.deadline.Equal(want) {
			t.Fatalf("deadline = %v, want %v", p.deadline, want)
		}
	})

	t.Run("en event next wednesday", func(t *testing.T) {
		p := parseBotProposal("next wednesday at 2pm ship release notes", now)
		if p == nil || p.kind != proposalEvent {
			t.Fatalf("got %+v", p)
		}
		if p.title != "ship release notes" {
			t.Fatalf("title = %q", p.title)
		}
		want := time.Date(2026, 12, 16, 14, 0, 0, 0, time.Local)
		if !p.deadline.Equal(want) {
			t.Fatalf("deadline = %v, want %v", p.deadline, want)
		}
	})

	t.Run("cn daily rule", func(t *testing.T) {
		p := parseBotProposal("每天 9:00 检查 CI 状态", now)
		if p == nil || p.kind != proposalRule {
			t.Fatalf("got %+v", p)
		}
		if p.cron != "0 9 * * *" || p.title != "检查 CI 状态" {
			t.Fatalf("got %+v", p)
		}
	})

	t.Run("en weekday rule", func(t *testing.T) {
		p := parseBotProposal("every weekday at 08:30 summarize pull requests", now)
		if p == nil || p.kind != proposalRule {
			t.Fatalf("got %+v", p)
		}
		if p.cron != "30 8 * * 1-5" || p.title != "summarize pull requests" {
			t.Fatalf("got %+v", p)
		}
	})

	t.Run("normal chat returns nil", func(t *testing.T) {
		for _, msg := range []string{"hello", "帮我看下这个报错", "fix the login test", "明天"} {
			if p := parseBotProposal(msg, now); p != nil {
				t.Fatalf("unexpected proposal for %q: %+v", msg, p)
			}
		}
	})
}
