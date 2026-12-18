package nui_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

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

// Settings › General: the time zone field opens a searchable list; typing
// narrows it, and a choice reaches the Hub.
func TestZonePickerSearch(t *testing.T) {
	nui.SetLang("en")
	// The sample Hub's zone is this device's: fixed, as CI runs in UTC.
	t.Setenv("TZ", "America/Chicago")
	a, b := newApp(t, "/settings")
	tt := ui.NewTester(a.View, 1440, 900)
	if os.Getenv("NUI_SHOTS") != "" {
		tt.SetScale(2)
	}
	for range 4 {
		tt.Frame()
	}
	if err := tt.Click("Chicago time"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Search city, region or UTC offset") {
		t.Fatalf("no search box in %q", tt.Texts())
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		shot(t, tt, filepath.Join(dir, "8-zone-open.png"))
	}
	tt.Type("+9")
	tt.Frame()
	tt.Frame()
	if !tt.HasText("Tokyo time") || tt.HasText("Paris time") {
		t.Errorf("+9 did not narrow the list: %q", tt.Texts())
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		shot(t, tt, filepath.Join(dir, "8-zone-search.png"))
	}
	if err := tt.Click("Tokyo time"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	w, err := mockOf(t, b).Workspace(t.Context())
	if err != nil || w.MyZone != "Asia/Tokyo" {
		t.Fatalf("zone %q %v", w.MyZone, err)
	}
}
