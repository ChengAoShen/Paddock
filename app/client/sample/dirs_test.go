package sample

import (
	"context"
	"strings"
	"testing"
)

func TestMockListDirs(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	for dir, want := range map[string]string{"": "Desktop,Documents,Downloads,Projects", "~/Projects": "Paddock,platform,research,sandbox",
		"Projects/sandbox": "", "/Users/demo/Projects/Paddock": "app,cmd,docs,internal"} {
		d, err := m.ListDirs(ctx, "", dir)
		if err != nil || strings.Join(d.Dirs, ",") != want {
			t.Errorf("ListDirs(%q) = %+v %v, want %s", dir, d, err, want)
		}
	}
	if _, err := m.ListDirs(ctx, "", "/etc"); err == nil {
		t.Error("outside home: listed")
	}
	if _, err := m.ListDirs(ctx, "", "~/nope"); err == nil {
		t.Error("a missing folder: listed")
	}
	if _, err := m.ListDirs(ctx, "gpu-workstation", ""); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Errorf("an offline node: %v", err)
	}
	if _, err := m.ListDirs(ctx, "build-server", "~/Projects"); err != nil {
		t.Errorf("a node: %v", err)
	}
	if d, err := m.ListDirs(ctx, "", "/Volumes/Extend1/Projects"); err != nil || d.UpPath() != "/Volumes/Extend1" || len(d.Places) != 4 {
		t.Errorf("the disk: %+v %v", d, err)
	}
	if d, err := m.ListDirs(ctx, "", "/Volumes/Extend1"); err != nil || d.UpPath() != "" {
		t.Errorf("a disk is a top: %+v %v", d, err)
	}
	if _, err := m.ListDirs(ctx, "", "~/Downloads"); err == nil || !strings.Contains(err.Error(), "has not allowed Paddock") {
		t.Errorf("a held folder: %v", err)
	}
}
