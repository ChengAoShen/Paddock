package client

import (
	"net/url"
	"strings"

	"paddock/internal/applog"
)

// A problem report: what Settings › Diagnostics › Report a problem shows
// and hands to the browser or the mail app. The app sends nothing itself:
// it opens a GitHub issue form, or a mail, filled in, for the person to
// read and send.

// IssueURL is where a problem is reported on GitHub.
const IssueURL = "https://github.com/ChengAoShen/Paddock/issues/new"

// SupportEmail is the support address the website gives (site/support).
const SupportEmail = "help@paddock.ing"

// IssueURLMost is the longest issue address made: GitHub refuses longer
// ones (about 8 KB), and some browsers cut them too.
const IssueURLMost = 7500

// MailURLMost is the longest mailto: address made (mail apps differ; 2 KB
// opens everywhere).
const MailURLMost = 2000

// logSections are the diagnostics' sections taken from the log: left out
// of a report unless the person ticks "Attach the recent log".
var logSections = []string{"Warnings and errors", "Log, ", "Routes, ", "Events"}

// ReportSummary is what of diagnostics goes into a report: its head and
// its summaries (versions, machines, agents), without the sections read
// from the log unless withLog; masked again (applog.Redact).
func ReportSummary(diagnostics string, withLog bool) string {
	var out []string
	skip := false
	for _, l := range strings.Split(diagnostics, "\n") {
		if t, ok := strings.CutPrefix(l, "== "); ok {
			skip = false
			if !withLog {
				for _, s := range logSections {
					if strings.HasPrefix(t, s) {
						skip = true
					}
				}
			}
		}
		if !skip {
			out = append(out, l)
		}
	}
	return applog.Redact(strings.TrimSpace(strings.Join(out, "\n")))
}

// ReportBody is the report's text: two questions for the person, the
// version and system, and the diagnostics folded.
func ReportBody(version, system, summary string) string {
	return "**What happened**\n\n\n\n**What you expected**\n\n\n\n**Version**: Paddock " + version + " · " + system +
		"\n\n<details><summary>Diagnostics</summary>\n\n```\n" + summary + "\n```\n</details>\n"
}

// cutNote ends a summary cut to fit the address.
const cutNote = "… (cut to fit: paste the rest from Copy diagnostics)"

// IssueLink is the GitHub address that opens a new issue with title and
// the body of ReportBody filled in, at most IssueURLMost long: the
// diagnostics are cut, line by line from the end, to fit.
func IssueLink(title, version, system, summary string) string {
	return fit(func(s string) string {
		q := url.Values{"title": {title}, "body": {ReportBody(version, system, s)}}
		return IssueURL + "?" + q.Encode()
	}, applog.Redact(summary), IssueURLMost)
}

// MailLink is the mailto: address of the same report to SupportEmail, at
// most MailURLMost long.
func MailLink(subject, version, system, summary string) string {
	return fit(func(s string) string {
		q := url.Values{"subject": {subject}, "body": {ReportBody(version, system, s)}}
		// mail apps read %20, not +, as a space
		return "mailto:" + SupportEmail + "?" + strings.ReplaceAll(q.Encode(), "+", "%20")
	}, applog.Redact(summary), MailURLMost)
}

// fit is make(summary), the summary's lines dropped from the end, with
// cutNote, until the address is at most n long.
func fit(make func(string) string, summary string, n int) string {
	u := make(summary)
	if len(u) <= n {
		return u
	}
	lines := strings.Split(summary, "\n")
	for len(lines) > 0 {
		lines = lines[:len(lines)-1]
		if u = make(strings.Join(append(lines[:len(lines):len(lines)], cutNote), "\n")); len(u) <= n {
			return u
		}
	}
	return make(cutNote)
}
