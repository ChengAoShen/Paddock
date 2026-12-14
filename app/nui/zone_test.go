package nui

import (
	"strings"
	"testing"
	"time"
)

// A 9:00 New York rule seen from Shanghai across New York's DST change
// (2027-03-14): it stays 9:00 there, and the time here moves an hour.
func TestZoneWhenAcrossDST(t *testing.T) {
	SetLang("en")
	defer func(l *time.Location) { time.Local = l }(time.Local)
	time.Local = ZoneLoc("Asia/Shanghai")
	before := CronNext("0 9 * * *", "America/New_York", time.Date(2027, 3, 13, 0, 0, 0, 0, ZoneLoc("America/New_York")))
	after := CronNext("0 9 * * *", "America/New_York", time.Date(2027, 3, 15, 0, 0, 0, 0, ZoneLoc("America/New_York")))
	if got := ZoneWhen(before, "America/New_York"); !strings.HasPrefix(got, "09:00 (New York time)") || !strings.HasSuffix(got, "22:00 here") {
		t.Fatalf("before DST: %q", got)
	}
	if got := ZoneWhen(after, "America/New_York"); !strings.HasPrefix(got, "09:00 (New York time)") || !strings.HasSuffix(got, "21:00 here") {
		t.Fatalf("after DST: %q", got)
	}
	// The same zone as the viewer's: one time only.
	if got := ZoneWhen(before, "Asia/Shanghai"); strings.Contains(got, "here") {
		t.Fatalf("same zone: %q", got)
	}
	SetLang("zh")
	defer SetLang("en")
	if got := ZoneWhen(before, "Asia/Tokyo"); got != "23:00（东京时间） · 你这里 22:00" {
		t.Fatalf("zh: %q", got)
	}
}
