package client

import (
	"context"
	"testing"
	"time"
)

// DeviceZone is never "": with no TZ and time.Local a bare offset (a
// phone before the toolkit names it, Windows), it gives a fixed zone.
func TestDeviceZoneNeverEmpty(t *testing.T) {
	defer func(l *time.Location) { time.Local = l }(time.Local)
	t.Setenv("TZ", "")
	for _, loc := range []*time.Location{time.FixedZone("", 8*3600), time.FixedZone("", 0), time.FixedZone("", 5*3600+1800)} {
		time.Local = loc
		if z := DeviceZone(); z == "" || !validZone(z) {
			t.Fatalf("DeviceZone() = %q for %v", z, loc)
		}
	}
	// A phone: the toolkit makes time.Local the phone's named zone.
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	time.Local = tokyo
	if z := DeviceZone(); z == "" {
		t.Fatal("empty")
	}
	if got := offsetZone(time.Date(2026, 1, 1, 0, 0, 0, 0, time.FixedZone("", 8*3600))); got != "Etc/GMT-8" {
		t.Fatalf("offsetZone = %q", got)
	}
}

// Two devices in different zones both get the Hub's 我的时区, and
// changing it leaves saved rules' zones alone.
func TestMyZoneSharedAcrossDevices(t *testing.T) {
	m := NewMock(false)
	if _, err := m.SetTimeZone(context.Background(), "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	defer func(l *time.Location) { time.Local = l }(time.Local)
	for _, dev := range []string{"America/New_York", "Europe/Berlin"} {
		time.Local, _ = time.LoadLocation(dev)
		w, _ := m.Workspace(context.Background())
		if w.MyZone != "Asia/Shanghai" || ZoneOr(w, "") != "Asia/Shanghai" {
			t.Fatalf("device in %s: MyZone %q", dev, w.MyZone)
		}
	}
	r, err := m.SaveAutoRule(context.Background(), AutoRule{Name: "Daily", When: AutoWhen{Kind: WhenSchedule, Cron: "0 9 * * *", TZ: "Asia/Shanghai"},
		Where: AutoWhere{Dir: "/tmp"}, What: AutoWhat{Do: DoTask, Text: "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetTimeZone(context.Background(), "Europe/London"); err != nil {
		t.Fatal(err)
	}
	rules, _ := m.AutoRules(context.Background())
	for _, x := range rules {
		if x.ID == r.ID && x.When.TZ != "Asia/Shanghai" {
			t.Fatalf("rule moved to %q", x.When.TZ)
		}
	}
	if _, err := m.SetTimeZone(context.Background(), ""); err == nil {
		t.Fatal("saved an empty zone")
	}
}

func TestSameZoneAcrossDST(t *testing.T) {
	// New York and Chicago differ by an hour all year.
	if SameZone("America/New_York", "America/Chicago", time.Date(2027, 3, 13, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("NY = Chicago")
	}
	// Etc/GMT+5 equals New York only in winter (EST).
	if !SameZone("America/New_York", "Etc/GMT+5", time.Date(2027, 3, 13, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("winter")
	}
	if SameZone("America/New_York", "Etc/GMT+5", time.Date(2027, 3, 15, 12, 0, 0, 0, time.UTC)) {
		t.Fatal("summer")
	}
}
