package client

import (
	"testing"
	"time"
)

// Paddock's own stream never becomes a conversation's preview; a report
// to the person is said short, in the app's language.
func TestPreview(t *testing.T) {
	old := Lang()
	t.Cleanup(func() { setLang(old) })
	setLang("zh")
	for in, want := range map[string]string{
		"[Paddock team] You have a new message.\n\n--- report from 后端 ---\nReport (done): x": "",
		"[Paddock brief] New since the last brief:\n- 5 reports":                             "",
		"[Paddock review] The advisor's answer":                                              "",
		"Report (done): Fixed the queue.\n\nCause: nudge…":                                   "汇报：已完成 · Fixed the queue.",
		"汇报（受阻）：need a key":                                                                  "汇报：卡住 · need a key",
		"Report (failed): ":                                                                  "汇报：没做成",
		"\nI looked at it.\nMore.":                                                           "I looked at it.",
	} {
		if got := Preview(in); got != want {
			t.Errorf("Preview(%q) = %q, want %q", in, got, want)
		}
	}
	setLang("en")
	if got := Preview("Report (done): ok"); got != "Report: done · ok" {
		t.Errorf("en: %q", got)
	}
	if got := SnippetText("[Paddock team] You have a new message.\n\n--- report from lead ---\nthe passkey fix"); got != "the passkey fix" {
		t.Errorf("snippet: %q", got)
	}
}

// The inbox's message is the last thing the agent said to the person,
// short; a Paddock note sent on the bus is passed over.
func TestInboxMessagePreview(t *testing.T) {
	old := Lang()
	t.Cleanup(func() { setLang(old) })
	setLang("zh")
	now := time.Now()
	w := &Workspace{
		Agents: []Agent{{ID: "l", Name: "主控", Role: RoleLead, Status: StatusRunning, Updated: now}},
		Messages: []TeamMessage{
			{ID: "1", From: "l", To: "you", Text: "汇报（完成）：Done the queue fix.\nDetails…", Time: now.Add(-2 * time.Minute)},
			{ID: "2", From: "l", To: "you", Text: "[Paddock team] You have a new message.\n--- report from w ---\nx", Time: now.Add(-time.Minute)},
		},
	}
	got := Inbox(w, InboxMarks{}, now)
	if len(got) != 1 || got[0].Reason != InboxMessage || got[0].Detail != "汇报：已完成 · Done the queue fix." {
		t.Fatalf("inbox %+v", got)
	}
}

// An older Hub named a conversation after a note of Paddock's: no title.
func TestConvTitle(t *testing.T) {
	if got := convTitle("[Paddock team] You have a new message."); got != "" {
		t.Errorf("note as title: %q", got)
	}
	if got := convTitle("Fix the queue"); got != "Fix the queue" {
		t.Errorf("title: %q", got)
	}
}
