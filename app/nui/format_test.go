package nui

import (
	"testing"
	"time"
)

// A reset is told by the local day it falls on: the time today, the
// weekday with it past midnight within a week, the date after that.
func TestResetWhen(t *testing.T) {
	zone := time.FixedZone("CST", -6*3600)
	now := time.Date(2026, 12, 11, 22, 30, 0, 0, zone) // a Friday
	at := func(day, hour, min int) time.Time {
		// told in UTC, as the pool tells it
		return time.Date(2026, 12, day, hour, min, 0, 0, zone).UTC()
	}
	cases := []struct {
		name    string
		at      time.Time
		recover bool
		en, zh  string
	}{
		{"today", at(11, 23, 50), false, "resets 23:50", "23:50 重置"},
		{"earlier today", at(11, 15, 50), false, "resets 15:50", "15:50 重置"},
		{"past midnight", at(12, 3, 0), false, "resets Sat 03:00", "周六 03:00 重置"},
		{"past midnight, back", at(12, 3, 0), true, "back Sat 03:00", "周六 03:00 恢复"},
		{"six days on", at(17, 9, 5), false, "resets Thu 09:05", "周四 09:05 重置"},
		{"a week on", at(18, 9, 5), false, "resets Dec 18", "12 月 18 日重置"},
		{"later", at(29, 0, 0), true, "back Dec 29", "12 月 29 日恢复"},
		{"a day gone", at(10, 9, 0), false, "resets Dec 10", "12 月 10 日重置"},
	}
	defer SetLang(Lang())
	for _, c := range cases {
		SetLang("en")
		if got := ResetWhen(c.at, now, c.recover); got != c.en {
			t.Errorf("%s: %q, want %q", c.name, got, c.en)
		}
		SetLang("zh")
		if got := ResetWhen(c.at, now, c.recover); got != c.zh {
			t.Errorf("%s: %q, want %q", c.name, got, c.zh)
		}
	}
	if got := ResetWhen(time.Time{}, now, false); got != "" {
		t.Errorf("no time told: %q", got)
	}
}

// The tooltip says the whole of it: date, weekday, time.
func TestResetTipWhen(t *testing.T) {
	zone := time.FixedZone("CST", -6*3600)
	now := time.Date(2026, 12, 11, 22, 30, 0, 0, zone)
	at := time.Date(2026, 12, 12, 3, 0, 0, 0, zone).UTC()
	defer SetLang(Lang())
	SetLang("en")
	if got, want := ResetTipWhen(at, now, false), "resets Sat, Dec 12, 2026 03:00"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got, want := ResetTipWhen(at, now, true), "back Sat, Dec 12, 2026 03:00"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	SetLang("zh")
	if got, want := ResetTipWhen(at, now, false), "2026 年 12 月 12 日 周六 03:00 重置"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got := ResetTipWhen(time.Time{}, now, false); got != "" {
		t.Errorf("no time told: %q", got)
	}
}

// A duration is rounded once: never "0m 60s" or "1h 60m"; Chinese reads
// in Chinese.
func TestDurationTextRounds(t *testing.T) {
	SetLang("en")
	defer SetLang("en")
	for sec, want := range map[float64]string{59.6: "1m 0s", 119.7: "2m 0s", 7199: "2h 0m", 42: "42s"} {
		if got := DurationText(sec); got != want {
			t.Errorf("%v: %q, want %q", sec, got, want)
		}
	}
	SetLang("zh")
	if got := DurationText(2401); got != "40 分 1 秒" {
		t.Errorf("zh: %q", got)
	}
}
