package workflow

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Cron is a parsed cron expression in a time zone:
//
//	minute hour day-of-month month day-of-week
//
// Fields take *, numbers, ranges (1-5), steps (*/15, 0-30/10), lists
// (1,15) and names (JAN–DEC, SUN–SAT; 7 is Sunday too). Day of month and
// day of week combine like Vixie cron: when both are restricted, a day
// matching either runs. Descriptors: @yearly (@annually), @monthly,
// @weekly, @daily (@midnight), @hourly. A leading "CRON_TZ=Zone " or
// "TZ=Zone " sets the zone (the schedule's own zone field wins over the
// local zone, the expression's prefix over both).
//
// Daylight saving time: times are local wall-clock times in the zone. A
// job at a fixed hour whose time does not exist on the day the clocks
// spring forward runs once, at the end of the gap; on the day they fall
// back, a fixed-hour job runs once (at the first of the two repeated
// times), while a job whose hour field is * runs in both repeated hours
// (it follows real time).
type Cron struct {
	Expr string
	Loc  *time.Location

	min, hour, dom, month, dow uint64
	domStar, dowStar, hourStar bool
}

var monthNames = map[string]int{"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}
var dowNames = map[string]int{"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}

// ParseCron parses expr; zone is an IANA name ("" for the local zone).
func ParseCron(expr, zone string) (*Cron, error) {
	expr = strings.TrimSpace(expr)
	for _, p := range []string{"CRON_TZ=", "TZ="} {
		if strings.HasPrefix(expr, p) {
			z, rest, _ := strings.Cut(strings.TrimPrefix(expr, p), " ")
			zone, expr = z, strings.TrimSpace(rest)
		}
	}
	loc := time.Local
	if zone != "" {
		l, err := time.LoadLocation(zone)
		if err != nil {
			return nil, fmt.Errorf("time zone %q: %w", zone, err)
		}
		loc = l
	}
	switch strings.ToLower(expr) {
	case "@yearly", "@annually":
		expr = "0 0 1 1 *"
	case "@monthly":
		expr = "0 0 1 * *"
	case "@weekly":
		expr = "0 0 * * 0"
	case "@daily", "@midnight":
		expr = "0 0 * * *"
	case "@hourly":
		expr = "0 * * * *"
	}
	f := strings.Fields(expr)
	if len(f) != 5 {
		return nil, fmt.Errorf("cron %q: want 5 fields (minute hour day month weekday)", expr)
	}
	c := &Cron{Expr: expr, Loc: loc}
	var err error
	if c.min, _, err = field(f[0], 0, 59, nil); err != nil {
		return nil, fmt.Errorf("minute: %w", err)
	}
	if c.hour, c.hourStar, err = field(f[1], 0, 23, nil); err != nil {
		return nil, fmt.Errorf("hour: %w", err)
	}
	if c.dom, c.domStar, err = field(f[2], 1, 31, nil); err != nil {
		return nil, fmt.Errorf("day of month: %w", err)
	}
	if c.month, _, err = field(f[3], 1, 12, monthNames); err != nil {
		return nil, fmt.Errorf("month: %w", err)
	}
	if c.dow, c.dowStar, err = field(f[4], 0, 7, dowNames); err != nil {
		return nil, fmt.Errorf("day of week: %w", err)
	}
	if c.dow&(1<<7) != 0 {
		c.dow |= 1
		c.dow &^= 1 << 7
	}
	return c, nil
}

// field parses one field into a bit set; star reports an unrestricted
// field (* or */1-like steps over the full range count as restricted
// only when they skip values).
func field(s string, lo, hi int, names map[string]int) (uint64, bool, error) {
	var bits uint64
	star := s == "*" || s == "?"
	for _, part := range strings.Split(s, ",") {
		rng, stepS, hasStep := strings.Cut(part, "/")
		step := 1
		if hasStep {
			n, err := strconv.Atoi(stepS)
			if err != nil || n <= 0 {
				return 0, false, fmt.Errorf("bad step %q", stepS)
			}
			step = n
		}
		var a, b int
		switch {
		case rng == "*" || rng == "?":
			a, b = lo, hi
		case strings.Contains(rng, "-"):
			x, y, _ := strings.Cut(rng, "-")
			var err error
			if a, err = value(x, names); err != nil {
				return 0, false, err
			}
			if b, err = value(y, names); err != nil {
				return 0, false, err
			}
		default:
			v, err := value(rng, names)
			if err != nil {
				return 0, false, err
			}
			a, b = v, v
			if hasStep {
				b = hi
			}
		}
		if a < lo || b > hi || a > b {
			return 0, false, fmt.Errorf("%q out of range %d-%d", part, lo, hi)
		}
		for v := a; v <= b; v += step {
			bits |= 1 << uint(v)
		}
	}
	if bits == 0 {
		return 0, false, errors.New("empty field")
	}
	return bits, star, nil
}

func value(s string, names map[string]int) (int, error) {
	if v, ok := names[strings.ToLower(s)]; ok {
		return v, nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0, fmt.Errorf("bad value %q", s)
	}
	return n, nil
}

func (c *Cron) dayMatches(t time.Time) bool {
	if c.month&(1<<uint(t.Month())) == 0 {
		return false
	}
	d := c.dom&(1<<uint(t.Day())) != 0
	w := c.dow&(1<<uint(t.Weekday())) != 0
	switch {
	case c.domStar && c.dowStar:
		return true
	case c.domStar:
		return w
	case c.dowStar:
		return d
	}
	return d || w
}

func (c *Cron) wallMatches(t time.Time) bool {
	return c.dayMatches(t) && c.hour&(1<<uint(t.Hour())) != 0 && c.min&(1<<uint(t.Minute())) != 0
}

// horizon bounds the search (an expression like Feb 30 never matches).
const horizon = 5 * 366 * 24 * time.Hour

// Next is the first run strictly after t (zero if none within 5 years).
func (c *Cron) Next(t time.Time) time.Time {
	x := t.In(c.Loc).Truncate(time.Minute).Add(time.Minute)
	end := t.Add(horizon)
	for x.Before(end) {
		lt := x.In(c.Loc)
		if !c.dayMatches(lt) && !c.gapMatches(x) {
			nx := time.Date(lt.Year(), lt.Month(), lt.Day()+1, 0, 0, 0, 0, c.Loc)
			x = advance(x, nx)
			continue
		}
		if c.hour&(1<<uint(lt.Hour())) == 0 && !c.gapMatches(x) {
			nx := time.Date(lt.Year(), lt.Month(), lt.Day(), lt.Hour()+1, 0, 0, 0, c.Loc)
			x = advance(x, nx)
			continue
		}
		if c.wallMatches(lt) {
			if !c.repeated(x) {
				return x
			}
		} else if c.gapMatches(x) {
			return x
		}
		x = x.Add(time.Minute)
	}
	return time.Time{}
}

// advance moves to nx, or one minute when nx is not later (fall-back).
func advance(x, nx time.Time) time.Time {
	if !nx.After(x) {
		return x.Add(time.Minute)
	}
	return nx
}

// repeated: x's wall time already happened earlier the same night (the
// clocks fell back) and the job is at a fixed hour, so it ran then.
func (c *Cron) repeated(x time.Time) bool {
	if c.hourStar {
		return false
	}
	_, now := x.In(c.Loc).Zone()
	_, before := x.Add(-3 * time.Hour).In(c.Loc).Zone()
	d := time.Duration(before-now) * time.Second
	if d <= 0 {
		return false
	}
	a, b := x.In(c.Loc), x.Add(-d).In(c.Loc)
	return a.Hour() == b.Hour() && a.Minute() == b.Minute() && a.Day() == b.Day()
}

// gapMatches: x is the first minute after the clocks sprang forward and a
// fixed-hour job's time fell in the skipped wall-clock span.
func (c *Cron) gapMatches(x time.Time) bool {
	if c.hourStar {
		return false
	}
	prev := x.Add(-time.Minute).In(c.Loc)
	cur := x.In(c.Loc)
	_, po := prev.Zone()
	_, co := cur.Zone()
	if co <= po {
		return false
	}
	// Wall times strictly between prev and cur were skipped.
	w := time.Date(prev.Year(), prev.Month(), prev.Day(), prev.Hour(), prev.Minute(), 0, 0, time.UTC).Add(time.Minute)
	stop := time.Date(cur.Year(), cur.Month(), cur.Day(), cur.Hour(), cur.Minute(), 0, 0, time.UTC)
	for ; w.Before(stop); w = w.Add(time.Minute) {
		if c.wallMatches(w) {
			return true
		}
	}
	return false
}

// Between lists the runs in (from, to], at most max of them (the latest
// ones are kept when there are more); it examines at most 10000 runs.
func (c *Cron) Between(from, to time.Time, max int) []time.Time {
	var out []time.Time
	n := 0
	for t := c.Next(from); !t.IsZero() && !t.After(to) && n < 10000; t, n = c.Next(t), n+1 {
		out = append(out, t)
		if max > 0 && len(out) > max {
			out = out[1:]
		}
	}
	return out
}
