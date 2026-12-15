package client

import (
	"testing"
	"time"
)

func TestCronNext(t *testing.T) {
	at := time.Date(2026, 12, 4, 10, 30, 0, 0, time.UTC) // a Friday
	for expr, want := range map[string]string{
		"0 3 * * *":    "2026-12-05 03:00",
		"*/15 * * * *": "2026-12-04 10:45",
		"0 9 * * 1-5":  "2026-12-07 09:00",
		"0 */6 * * *":  "2026-12-04 12:00",
		"30 8 1 * *":   "2027-01-01 08:30",
		"0 0 * * 7":    "2026-12-06 00:00",
	} {
		c, err := ParseCron(expr)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		if got := c.Next(at).Format("2006-01-02 15:04"); got != want {
			t.Errorf("%s: next %s, want %s", expr, got, want)
		}
	}
	for _, bad := range []string{"", "* * * *", "61 * * * *", "*/0 * * * *", "a b c d e"} {
		if _, err := ParseCron(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}
