package client

import (
	"net/url"
	"strings"
	"testing"
)

const sampleDiag = `Paddock diagnostics · 2026-12-09 14:00:00 -06:00
Paddock 0.0.9 (app)
Role: this machine is the Hub
System: darwin/arm64
Log: normal · 3 files, 1.2 MB

== Agents ==
claude 2.1.3 · codex 0.80.0

== Warnings and errors, the last 24 hours ==
14:01 WARN usage poll failed provider=claude err="HTTP 429" owner=jane.doe@example.com

== Log, the last 30 minutes ==
14:02 INFO request key=sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789

== Routes, the last 20 requests ==
14:03 claude-opus → claude/max`

// A report holds the summaries, not the log, unless the log is asked
// for; what it holds is masked.
func TestReportSummary(t *testing.T) {
	s := ReportSummary(sampleDiag, false)
	if !strings.Contains(s, "System: darwin/arm64") || !strings.Contains(s, "claude 2.1.3") {
		t.Fatalf("summary lost: %s", s)
	}
	for _, no := range []string{"Warnings and errors", "usage poll failed", "Log, the last", "sk-ant", "Routes,"} {
		if strings.Contains(s, no) {
			t.Fatalf("%q in a report without the log:\n%s", no, s)
		}
	}
	l := ReportSummary(sampleDiag, true)
	if !strings.Contains(l, "usage poll failed") || !strings.Contains(l, "claude-opus") {
		t.Fatalf("the log not attached:\n%s", l)
	}
	if strings.Contains(l, "jane.doe@") || strings.Contains(l, "abcdefghijklmnopqrstuvwxyz0123456789") {
		t.Fatalf("not masked:\n%s", l)
	}
}

// The issue address opens GitHub's form with the title and body, masked,
// never longer than IssueURLMost however long the diagnostics; the mail
// one goes to the site's address within MailURLMost.
func TestIssueLink(t *testing.T) {
	u := IssueLink("Bug: usage empty", "0.0.9", "darwin/arm64", ReportSummary(sampleDiag, false))
	p, err := url.Parse(u)
	if err != nil || p.Host != "github.com" || p.Path != "/ChengAoShen/Paddock/issues/new" {
		t.Fatalf("%s: %v", u, err)
	}
	if p.Query().Get("title") != "Bug: usage empty" || !strings.Contains(p.Query().Get("body"), "Paddock 0.0.9 · darwin/arm64") ||
		!strings.Contains(p.Query().Get("body"), "claude 2.1.3") {
		t.Fatalf("body %q", p.Query().Get("body"))
	}
	// a key that reached the summary anyway is masked in the address
	u = IssueLink("x", "0.0.9", "darwin/arm64", "token sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789 mail jane.doe@example.com")
	if b, _ := url.Parse(u); strings.Contains(b.Query().Get("body"), "abcdefghijklmnopqrstuvwxyz0123456789") || strings.Contains(b.Query().Get("body"), "jane.doe@") {
		t.Fatalf("not masked: %s", b.Query().Get("body"))
	}
	long := strings.Repeat("line of the log that goes on and on, 0123456789\n", 2000)
	u = IssueLink("x", "0.0.9", "darwin/arm64", long)
	if len(u) > IssueURLMost {
		t.Fatalf("%d long", len(u))
	}
	b, _ := url.Parse(u)
	if body := b.Query().Get("body"); !strings.Contains(body, cutNote) || !strings.Contains(body, "line of the log") {
		t.Fatalf("not cut to fit: %q", body[len(body)-200:])
	}
	if one := IssueLink("x", "0.0.9", "darwin/arm64", strings.Repeat("y", 20000)); len(one) > IssueURLMost {
		t.Fatalf("one long line: %d", len(one))
	}
	m := MailLink("Paddock problem", "0.0.9", "darwin/arm64", long)
	if !strings.HasPrefix(m, "mailto:help@paddock.ing?") || len(m) > MailURLMost || strings.Contains(m, "+") {
		t.Fatalf("mail %d %s", len(m), m[:120])
	}
}
