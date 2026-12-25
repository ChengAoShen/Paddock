package nui_test

import (
	"testing"
	"time"

	"paddock/app/nui"
)

// The picker's list is cut by what is typed: city, region or UTC offset.
func TestFilterZones(t *testing.T) {
	nui.SetLang("en")
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	opts := nui.AllZoneOptions("Asia/Shanghai")
	if len(opts) < 60 {
		t.Fatalf("only %d zones", len(opts))
	}
	has := func(q, tz string) bool {
		for _, o := range nui.FilterZones(opts, q, now) {
			if o.Value == tz {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		q, tz string
		want  bool
	}{{"shang", "Asia/Shanghai", true}, {"Asia", "Asia/Tokyo", true}, {"Asia", "Europe/Paris", false},
		{"+8", "Asia/Shanghai", true}, {"+8", "Australia/Perth", true}, {"UTC+08", "Asia/Singapore", true},
		{"GMT-5", "America/New_York", true}, {"GMT-5", "Asia/Tokyo", false}, {"berlin", "Europe/Berlin", true}} {
		if has(c.q, c.tz) != c.want {
			t.Errorf("%q fits %s: want %v", c.q, c.tz, c.want)
		}
	}
	if len(nui.FilterZones(opts, "", now)) != len(opts) {
		t.Error("an empty search cuts the list")
	}
}
