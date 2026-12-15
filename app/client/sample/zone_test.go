package sample

import (
	"context"
	"testing"

	"paddock/app/client"
)

// Two devices in different zones both get the Hub's 我的时区, and
// changing it leaves saved rules' zones alone.
func TestMyZoneSharedAcrossDevices(t *testing.T) {
	m := New(false)
	if _, err := m.SetTimeZone(context.Background(), "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	// Each device's own zone, as DeviceZone reads it first (TZ), not by
	// setting time.Local, which the runtime's timers read.
	for _, dev := range []string{"America/New_York", "Europe/Berlin"} {
		t.Setenv("TZ", dev)
		if got := client.DeviceZone(); got != dev {
			t.Fatalf("device zone %q, want %q", got, dev)
		}
		w, _ := m.Workspace(context.Background())
		if w.MyZone != "Asia/Shanghai" || client.ZoneOr(w, "") != "Asia/Shanghai" {
			t.Fatalf("device in %s: MyZone %q", dev, w.MyZone)
		}
	}
	r, err := m.SaveAutoRule(context.Background(), client.AutoRule{Name: "Daily", When: client.AutoWhen{Kind: client.WhenSchedule, Cron: "0 9 * * *", TZ: "Asia/Shanghai"},
		Where: client.AutoWhere{Dir: "/tmp"}, What: client.AutoWhat{Do: client.DoTask, Text: "x"}})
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
