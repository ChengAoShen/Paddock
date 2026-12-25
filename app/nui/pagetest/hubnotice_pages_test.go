//go:build !js

package pagetest

import (
	"os"
	"path/filepath"
	"testing"
)

// Pictures of the notice: NUI_SHOTS=<dir> go test ./nui -run
// TestHubUnreachableShots.
func TestHubUnreachableShots(t *testing.T) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, v := range []struct {
		name string
		w, h int
	}{{"wide", 1440, 900}, {"narrow", 520, 900}} {
		src := newAwayHub()
		a := awayApp(t, src, "/sessions", "zh")
		tt := tester(t, a.View, v.w, v.h)
		tt.SetScale(2)
		frames(tt, 3)
		src.goDown(a)
		frames(tt, 4)
		shot(t, tt, filepath.Join(dir, "hub-unreachable-zh-"+v.name+".png"))
	}
	src := newAwayHub()
	a := awayApp(t, src, "/sessions", "zh")
	tt := tester(t, a.PhoneView("/sessions"), 402, 874)
	tt.SetScale(2)
	frames(tt, 3)
	src.goDown(a)
	frames(tt, 4)
	shot(t, tt, filepath.Join(dir, "hub-unreachable-zh-phone.png"))
}
