package main

import (
	"strings"
	"testing"
	"time"

	"paddock/internal/pairing"
)

// `paddock devices` shows who paired each device.
func TestDevicesTableShowsPairedBy(t *testing.T) {
	now := time.Now()
	out := devicesTable([]pairing.PairedDevice{
		{ID: "d1", Name: "Laptop", Perm: "full", PairedAt: now},
		{ID: "d2", Name: "Phone", Perm: "approve", PairedAt: now, PairedBy: "d1"},
	})
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], "PAIRED BY") {
		t.Fatalf("table:\n%s", out)
	}
	if f := strings.Fields(lines[2]); f[4] != "Laptop" {
		t.Errorf("d2's paired-by: %q", lines[2])
	}
	if f := strings.Fields(lines[1]); f[4] != "-" {
		t.Errorf("d1's paired-by: %q", lines[1])
	}
}
