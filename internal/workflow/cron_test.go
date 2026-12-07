package workflow

import (
	"testing"
	"time"
)

func mustCron(t *testing.T, expr, zone string) *Cron {
	t.Helper()
	c, err := ParseCron(expr, zone)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func at(t *testing.T, zone, s string) time.Time {
	t.Helper()
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	v, err := time.ParseInLocation("2006-01-02 15:04", s, loc)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCronNext(t *testing.T) {
	ny := "America/New_York"
	cases := []struct {
		expr, zone, from string
		want             []string // successive runs, as UTC RFC3339
	}{
		{"*/15 * * * *", "UTC", "2026-12-06 10:07", []string{"2026-12-06T10:15:00Z", "2026-12-06T10:30:00Z"}},
		{"0 9 * * MON-FRI", ny, "2026-12-04 10:00", []string{"2026-12-07T14:00:00Z", "2026-12-08T14:00:00Z"}}, // Fri → Mon 9:00 EST
		{"0 0 1 */3 *", "UTC", "2026-02-10 00:00", []string{"2026-04-01T00:00:00Z", "2026-07-01T00:00:00Z"}},
		{"0 12 13 * FRI", "UTC", "2026-11-01 00:00", []string{"2026-11-06T12:00:00Z", "2026-11-13T12:00:00Z", "2026-11-20T12:00:00Z"}}, // dom OR dow
		{"@daily", "Asia/Kolkata", "2026-12-06 10:00", []string{"2026-12-06T18:30:00Z"}},
		{"CRON_TZ=Asia/Tokyo 30 8 * * *", "", "2026-12-06 00:00", []string{"2026-12-06T23:30:00Z"}},
		{"0 0 29 2 *", "UTC", "2026-03-01 00:00", []string{"2028-02-29T00:00:00Z"}},
		// Spring forward (New York, 2026-03-08 02:00 EST → 03:00 EDT): a
		// 02:30 job runs once at the end of the gap, then normally.
		{"30 2 * * *", ny, "2026-03-07 03:00", []string{"2026-03-08T07:00:00Z", "2026-03-09T06:30:00Z"}},
		// A job every 30 minutes follows real time across the gap.
		{"*/30 * * * *", ny, "2026-03-08 01:10", []string{"2026-03-08T06:30:00Z", "2026-03-08T07:00:00Z", "2026-03-08T07:30:00Z"}},
		// Fall back (2026-11-01 02:00 EDT → 01:00 EST): a fixed 01:30 job
		// runs once (the first 01:30); an hourly job runs in both 01:00s.
		{"30 1 * * *", ny, "2026-10-31 12:00", []string{"2026-11-01T05:30:00Z", "2026-11-02T06:30:00Z"}},
		{"0 * * * *", ny, "2026-11-01 00:30", []string{"2026-11-01T05:00:00Z", "2026-11-01T06:00:00Z", "2026-11-01T07:00:00Z"}},
		// Europe: last Sunday of March, 01:00 UTC; a 01:30 London job.
		{"30 1 * * *", "Europe/London", "2026-03-28 12:00", []string{"2026-03-29T01:00:00Z", "2026-03-30T00:30:00Z"}},
	}
	for _, tc := range cases {
		c := mustCron(t, tc.expr, tc.zone)
		zone := tc.zone
		if zone == "" {
			zone = "UTC"
		}
		from := at(t, zone, tc.from)
		for i, w := range tc.want {
			got := c.Next(from)
			if got.UTC().Format(time.RFC3339) != w {
				t.Fatalf("%s (%s) run %d after %s: got %s, want %s", tc.expr, tc.zone, i+1, from.UTC().Format(time.RFC3339), got.UTC().Format(time.RFC3339), w)
			}
			from = got
		}
	}
}

func TestCronParseErrors(t *testing.T) {
	for _, bad := range []string{"", "* * * *", "61 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "*/0 * * * *", "a b c d e", "5-1 * * * *"} {
		if _, err := ParseCron(bad, ""); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
	if _, err := ParseCron("* * * * *", "Not/AZone"); err == nil {
		t.Error("bad zone accepted")
	}
	if c := mustCron(t, "0 0 30 2 *", "UTC"); !c.Next(time.Now()).IsZero() {
		t.Error("Feb 30 should never run")
	}
	// 7 is Sunday.
	c := mustCron(t, "0 10 * * 7", "UTC")
	if got := c.Next(at(t, "UTC", "2026-12-01 00:00")); got.Weekday() != time.Sunday {
		t.Errorf("7 should be Sunday, got %s", got.Weekday())
	}
}

func TestCronBetween(t *testing.T) {
	c := mustCron(t, "0 * * * *", "UTC")
	from := at(t, "UTC", "2026-12-06 10:00")
	got := c.Between(from, from.Add(5*time.Hour+30*time.Minute), 0)
	if len(got) != 5 {
		t.Fatalf("got %d runs, want 5", len(got))
	}
	got = c.Between(from, from.Add(5*time.Hour), 2)
	if len(got) != 2 || got[1].Hour() != 15 {
		t.Fatalf("capped: %v", got)
	}
}

func TestExpandAndVerdict(t *testing.T) {
	if s := Expand("a {{goal}} b {{ round }} {{missing}}", map[string]string{"goal": "G", "round": "2"}); s != "a G b 2 {{missing}}" {
		t.Fatal(s)
	}
	for _, c := range []struct {
		text, report string
		approve, ok  bool
	}{
		{"looks fine\nVERDICT: APPROVE", "", true, true},
		{"VERDICT: APPROVE\n...\nVERDICT: CHANGES", "", false, true},
		{"**VERDICT: approved**", "", true, true},
		{"no verdict", "done", true, true},
		{"no verdict", "blocked", false, true},
		{"no verdict", "", false, false},
	} {
		a, ok := Verdict(c.text, c.report)
		if a != c.approve || ok != c.ok {
			t.Errorf("Verdict(%q, %q) = %v %v", c.text, c.report, a, ok)
		}
	}
	for _, c := range []struct{ p, n string }{{"*.go", "a/b/c.go"}, {"src/**/*.ts", "src/x/y/z.ts"}, {"src/**/*.ts", "src/z.ts"}, {"docs/*", "docs/a.md"}} {
		if !MatchGlob(c.p, c.n) {
			t.Errorf("%s should match %s", c.p, c.n)
		}
	}
	for _, c := range []struct{ p, n string }{{"*.go", "a/b/c.ts"}, {"src/**/*.ts", "lib/z.ts"}, {"docs/*", "docs/a/b.md"}} {
		if MatchGlob(c.p, c.n) {
			t.Errorf("%s should not match %s", c.p, c.n)
		}
	}
}
