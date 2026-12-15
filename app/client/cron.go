package client

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Cron is a parsed five-field cron expression: minute hour day month weekday.
type Cron struct{ fields [5][]bool }

var cronBounds = [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}

// ParseCron parses "m h dom mon dow" with *, lists, ranges and steps
// (7 is Sunday too).
func ParseCron(s string) (*Cron, error) {
	parts := strings.Fields(s)
	if len(parts) != 5 {
		return nil, fmt.Errorf("a cron expression has 5 fields, not %d", len(parts))
	}
	c := &Cron{}
	for f, part := range parts {
		lo, hi := cronBounds[f][0], cronBounds[f][1]
		set := make([]bool, hi+2)
		for _, item := range strings.Split(part, ",") {
			step := 1
			if r, st, ok := strings.Cut(item, "/"); ok {
				n, err := strconv.Atoi(st)
				if err != nil || n < 1 {
					return nil, fmt.Errorf("bad step in %q", item)
				}
				item, step = r, n
			}
			a, b := lo, hi
			if item != "*" {
				x, y, isRange := strings.Cut(item, "-")
				var err1, err2 error
				a, err1 = strconv.Atoi(x)
				b, err2 = a, nil
				if isRange {
					b, err2 = strconv.Atoi(y)
				} else if step > 1 {
					b = hi
				}
				if err1 != nil || err2 != nil || a < lo || b > hi+boolInt(f == 4) || a > b {
					return nil, fmt.Errorf("bad value %q in field %d", item, f+1)
				}
			}
			for v := a; v <= b; v += step {
				set[v] = true
			}
		}
		if f == 4 && set[7] {
			set[0] = true
		}
		c.fields[f] = set
	}
	return c, nil
}

// Next is the first time after t that the expression matches; zero if none
// within a year. Day of month and weekday combine as cron does: either
// matches when both are restricted.
func (c *Cron) Next(t time.Time) time.Time {
	t = t.Truncate(time.Minute).Add(time.Minute)
	domAll, dowAll := !slices.Contains(c.fields[2][1:32], false), !slices.Contains(c.fields[4][0:7], false)
	for end := t.AddDate(1, 0, 0); t.Before(end); {
		if !c.fields[3][int(t.Month())] {
			t = time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, t.Location())
			continue
		}
		dom, dow := c.fields[2][t.Day()], c.fields[4][int(t.Weekday())]
		day := dom && dow
		if !domAll && !dowAll {
			day = dom || dow
		}
		if !day {
			t = time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
			continue
		}
		if !c.fields[1][t.Hour()] {
			t = time.Date(t.Year(), t.Month(), t.Day(), t.Hour()+1, 0, 0, 0, t.Location())
			continue
		}
		if !c.fields[0][t.Minute()] {
			t = t.Add(time.Minute)
			continue
		}
		return t
	}
	return time.Time{}
}

// NextCron is the next run of a cron expression after t, in UTC; zero if
// the expression is bad.
func NextCron(expr string, t time.Time) time.Time {
	c, err := ParseCron(expr)
	if err != nil {
		return time.Time{}
	}
	return c.Next(t).UTC()
}
