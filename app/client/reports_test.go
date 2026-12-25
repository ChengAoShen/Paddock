package client

import "testing"

// A report's four lines are the agent's own, else what the record tells in
// plain words: never a heading's or a table's marks, and never the
// conversation's first message as the question of a later reply.
func TestReportLines(t *testing.T) {
	md := "## Windows\n\n| a | b |\n|---|---|\n**Not** sliding: see [the notes](x.md).\nMore."
	for name, c := range map[string]struct {
		r    Report
		want ReportBrief
	}{
		"its own":       {Report{Summary: md, Asked: "go on", Brief: &ReportBrief{Asked: "Windows", Result: "Fixed", How: "By event", Next: "Pick one"}}, ReportBrief{"Windows", "Fixed", "By event", "Pick one"}},
		"a reply":       {Report{Outcome: ReportReplied, Summary: md, Asked: "Do they overlap?", Assignment: "plan it"}, ReportBrief{Asked: "Do they overlap?", Result: "Not sliding: see the notes."}},
		"no question":   {Report{Outcome: ReportReplied, Summary: md, Assignment: "plan it", Task: "Forev"}, ReportBrief{Result: "Not sliding: see the notes."}},
		"a task's":      {Report{Outcome: ReportDone, Lines: []string{"- Done."}, Assignment: "plan it"}, ReportBrief{Asked: "plan it", Result: "Done."}},
		"only headings": {Report{Outcome: ReportReplied, Summary: "# All in\n---"}, ReportBrief{Result: "All in"}},
	} {
		if got := c.r.Lines4(); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
