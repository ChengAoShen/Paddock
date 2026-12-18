package client

import (
	"testing"
	"time"
)

func TestZoneMatch(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC) // winter in the north
	for _, c := range []struct {
		q, tz string
		want  bool
	}{
		{"", "Asia/Tokyo", true},
		{"shang", "Asia/Shanghai", true},
		{"SHANG", "Asia/Shanghai", true},
		{"shang", "Asia/Tokyo", false},
		{"Asia", "Asia/Tokyo", true},
		{"Asia", "Europe/Paris", false},
		{"new york", "America/New_York", true},
		{"new_york", "America/New_York", true},
		{"上海", "Asia/Shanghai", true},
		{"+8", "Asia/Shanghai", true},
		{"+8", "Asia/Singapore", true},
		{"+8", "Asia/Tokyo", false},
		{"UTC+08", "Asia/Shanghai", true},
		{"utc+8:00", "Asia/Shanghai", true},
		{"GMT-5", "America/New_York", true},
		{"gmt-5", "America/Chicago", false},
		{"-6", "America/Chicago", true},
		{"+5", "Asia/Kolkata", false},
		{"+5:30", "Asia/Kolkata", true},
		{"+0530", "Asia/Kolkata", true},
		{"+0", "Europe/London", true},
		{"utc", "UTC", true},
		{"utc", "Asia/Tokyo", false},
		{"+99", "Asia/Tokyo", false},
		{"x", "Not/AZone", false},
	} {
		if got := ZoneMatch(c.q, c.tz, now); got != c.want {
			t.Errorf("ZoneMatch(%q, %q) = %v, want %v", c.q, c.tz, got, c.want)
		}
	}
	for _, tz := range AllZones {
		if !ValidZone(tz) {
			t.Errorf("AllZones: %q is not a zone", tz)
		}
	}
}
