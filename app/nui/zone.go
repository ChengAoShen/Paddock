package nui

import (
	"time"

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
