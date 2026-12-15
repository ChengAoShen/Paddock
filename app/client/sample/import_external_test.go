package sample

import (
	"context"
	"slices"
	"testing"
)

func TestMockExternalImporter(t *testing.T) {
	m := New(false)
	defer m.Close()
	ctx := context.Background()
	scan, err := m.ScanExternalConfigs(ctx)
	if err != nil || len(scan.Candidates) != 2 {
		t.Fatalf("scan: %+v %v", scan, err)
	}
	fresh, existing := scan.Candidates[0], scan.Candidates[1]
	if fresh.Status != "new" || existing.Status != "exists" {
		t.Fatalf("scan: %+v", scan)
	}
	out, err := m.ApplyExternalConfigs(ctx, []string{existing.ID, fresh.ID, fresh.ID, "missing"})
	if err != nil || !slices.Equal(out.Added, []string{fresh.ID}) || !slices.Equal(out.Skipped, []string{existing.ID, fresh.ID, "missing"}) {
		t.Fatalf("apply: %+v %v", out, err)
	}
	scan, err = m.ScanExternalConfigs(ctx)
	if err != nil || scan.Candidates[0].Status != "exists" {
		t.Fatalf("second scan: %+v %v", scan, err)
	}
}
