package nui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A plan's time is kept in its own zone (a rule's When.TZ, else 我的时区).
// Where the viewer's device is in another zone, both are said:
// 「每天 9:00（上海时间）· 你这里 19:00」. The calendar stays in the
// viewer's own time.

// ZoneLoc is tz's location (UTC for "" or an unknown name).
func ZoneLoc(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	if l, err := time.LoadLocation(tz); err == nil {
		return l
	}
	return time.UTC
}

// ZoneClock is t's time of day in tz, with the zone's name when the
// viewer's zone keeps another time at t: "09:00 (Shanghai time)". It is
// "" for a zero t.
func ZoneClock(t time.Time, tz string) string {
	if t.IsZero() {
		return ""
	}
	in := t.In(ZoneLoc(tz)).Format("15:04")
	if tz == "" || sameOffset(t, ZoneLoc(tz)) {
		return in
	}
	if Lang() == "zh" {
		return in + "（" + client.ZoneLabel(tz, true) + "）"
	}
	return in + " (" + client.ZoneLabel(tz, false) + ")"
}

// ZoneHere is what t is where the viewer is, when that differs from tz:
// "· 你这里 19:00" / "· 19:00 here" (the date too on another day); "".
func ZoneHere(t time.Time, tz string) string {
	if t.IsZero() || tz == "" || sameOffset(t, ZoneLoc(tz)) {
		return ""
	}
	there, here := t.In(ZoneLoc(tz)), t.Local()
	clock := here.Format("15:04")
	if here.YearDay() != there.YearDay() || here.Year() != there.Year() {
		clock = here.Format("1/2 ") + clock
	}
	if Lang() == "zh" {
		return " · 你这里 " + clock
	}
	return " · " + clock + " here"
}

// ZoneWhen is t in tz with the viewer's time beside it when they differ:
// 「9:00（上海时间）· 你这里 19:00」, or just 「9:00」.
func ZoneWhen(t time.Time, tz string) string {
	return ZoneClock(t, tz) + ZoneHere(t, tz)
}

// sameOffset: the viewer's zone keeps loc's time at t.
func sameOffset(t time.Time, loc *time.Location) bool {
	_, a := t.In(loc).Zone()
	_, b := t.Local().Zone()
	return a == b
}

// CronNext is a schedule's next time after now, read in its zone (zero
// when the expression is bad).
func CronNext(cron, tz string, now time.Time) time.Time {
	c, err := client.ParseCron(cron)
	if err != nil {
		return time.Time{}
	}
	return c.Next(now.In(ZoneLoc(tz)))
}

// CronWords says a schedule in words where it can ("every day at 09:00"),
// as the rule list and the Secretary's plan card show it.
func CronWords(expr string) string {
	f := strings.Fields(expr)
	if len(f) == 5 && f[2] == "*" && f[3] == "*" {
		m, err1 := strconv.Atoi(f[0])
		h, err2 := strconv.Atoi(f[1])
		at := fmt.Sprintf("%02d:%02d", h, m)
		ok := err1 == nil && err2 == nil
		switch {
		case ok && f[4] == "*":
			return T("Every day at {0}", at)
		case ok && f[4] == "1-5":
			return T("Weekdays at {0}", at)
		case ok && len(f[4]) == 1 && f[4] >= "0" && f[4] <= "6":
			names := []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
			return T("Every {0} at {1}", T(names[f[4][0]-'0']), at)
		case f[0] == "0" && strings.HasPrefix(f[1], "*/") && f[4] == "*":
			return T("Every {0} hours", strings.TrimPrefix(f[1], "*/"))
		}
	}
	return T("On the schedule {0}", expr)
}

// commonZones are the zones offered first; the device's, 我的时区 and
// the one chosen are added when not among them.
var commonZones = []string{"Asia/Shanghai", "Asia/Hong_Kong", "Asia/Taipei", "Asia/Tokyo", "Asia/Seoul", "Asia/Singapore",
	"Asia/Kolkata", "Asia/Dubai", "Europe/London", "Europe/Berlin", "Europe/Paris", "Europe/Moscow",
	"America/New_York", "America/Chicago", "America/Denver", "America/Los_Angeles", "America/Sao_Paulo",
	"Australia/Sydney", "Pacific/Auckland", "UTC"}

// ZoneOptions are the time zones to choose from: extra (the chosen one,
// 我的时区, the device's) first, then the common ones; each with its UTC
// offset now.
func ZoneOptions(extra ...string) []Option {
	seen := map[string]bool{}
	var out []Option
	add := func(tz string) {
		if tz == "" || seen[tz] {
			return
		}
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return
		}
		seen[tz] = true
		out = append(out, Option{Value: tz, Label: client.ZoneLabel(tz, Lang() == "zh"), Hint: tz + " · " + time.Now().In(loc).Format("UTC-07:00")})
	}
	for _, tz := range extra {
		add(tz)
	}
	for _, tz := range commonZones {
		add(tz)
	}
	return out
}

// AllZoneOptions is ZoneOptions with every zone the picker can search
// after the common ones.
func AllZoneOptions(extra ...string) []Option {
	out := ZoneOptions(extra...)
	seen := map[string]bool{}
	for _, o := range out {
		seen[o.Value] = true
	}
	for _, tz := range client.AllZones {
		if seen[tz] {
			continue
		}
		if loc, err := time.LoadLocation(tz); err == nil {
			seen[tz] = true
			out = append(out, Option{Value: tz, Label: client.ZoneLabel(tz, Lang() == "zh"), Hint: tz + " · " + time.Now().In(loc).Format("UTC-07:00")})
		}
	}
	return out
}

// FilterZones keeps the options that fit what was typed (client.ZoneMatch:
// city, region or UTC offset).
func FilterZones(opts []Option, q string, now time.Time) []Option {
	var out []Option
	for _, o := range opts {
		if client.ZoneMatch(q, o.Value, now) {
			out = append(out, o)
		}
	}
	return out
}

// ZonePicker chooses a time zone: a field showing the choice, opening a
// list with a search box that takes a city, a region or a UTC offset
// ("shang", "Asia", "+8", "UTC+08", "GMT-5"). set runs with the zone
// chosen (nil: value is a *ui.Signal[string], which it sets).
func ZonePicker[V ui.StringValue](value V, options []Option, width float32, set func(string)) ui.Element {
	get := StringOf(value)
	if own, ok := any(value).(*ui.Signal[string]); ok && set == nil {
		set = own.Set
	}
	return searchPick{Label: T("My time zone"), Width: width, Least: 280, Hint: T("Search city, region or UTC offset"), Face: func() {
		ui.Text(func() string {
			for _, o := range options {
				if o.Value == get() {
					return o.Label
				}
			}
			return get()
		}).Style(s.FontSize(FSSm), s.SingleLine(true), s.Grow(1), s.MinWidth(0))
	}, Rows: func(q *ui.Signal[string], done func()) {
		hits := func() []Option { return FilterZones(options, q.Get(), time.Now()) }
		ui.Show(func() bool { return len(hits()) == 0 }, func() {
			ui.Text(T("No time zone fits")).Style(s.FontSize(FSSm), s.TextColor(tokens.Text3), s.Padding(6, 8))
		})
		ui.For(hits, func(o Option) string { return o.Value }, func(o Option) {
			pickRow(func() bool { return get() == o.Value }, func() { done(); set(o.Value) }).Children(func() {
				ui.Text(o.Label).Style(s.SingleLine(true), s.Grow(1), s.MinWidth(0))
				ui.Text(o.Hint).Style(s.FontSize(FS2xs), s.TextColor(tokens.Text3), s.SingleLine(true), s.NoShrink(true))
			})
		})
	}}.draw()
}

// ZoneRunTime is RunTime (with the date) read in tz, with the zone's name
// and the viewer's time when they differ: 「周一 12/14 09:00（上海时间）·
// 你这里 12/13 19:00」; just RunTime when they keep the same time.
func ZoneRunTime(t time.Time, tz string) string {
	if t.IsZero() || tz == "" || sameOffset(t, ZoneLoc(tz)) {
		return RunTime(t, true)
	}
	there := t.In(ZoneLoc(tz))
	wd := there.Format("Mon")
	if Lang() == "zh" {
		wd = weekdaysZh[there.Weekday()]
	}
	return wd + " " + there.Format("1/2") + " " + ZoneClock(t, tz) + ZoneHere(t, tz)
}
