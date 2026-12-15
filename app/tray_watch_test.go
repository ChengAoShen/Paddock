//go:build !ios && !android && !js

package main

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"paddock/app/nui"
)

// The tray refreshes when the workspace, the settings or the source
// change, and on no timer: an hour with no change refreshes nothing.
func TestTrayRefreshOnChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var n atomic.Int32
		stop := trayWatch(func(fn func()) { fn() }, func() { n.Add(1) })
		defer stop()
		time.Sleep(time.Hour)
		synctest.Wait()
		if got := n.Load(); got != 0 {
			t.Fatalf("%d refreshes in an idle hour", got)
		}
		nativeNotify(nui.Event{Kind: nui.EventWorkspace})
		synctest.Wait()
		if got := n.Load(); got != 1 {
			t.Fatalf("%d refreshes after a workspace change", got)
		}
		nativeNotify(nui.Event{Kind: nui.EventSession, SessionID: "s1"})
		synctest.Wait()
		if got := n.Load(); got != 1 {
			t.Fatalf("a conversation's change refreshed the tray (%d)", got)
		}
		nativeNotify(nui.Event{Kind: nui.EventSettings})
		nativeNotify(nui.Event{Kind: nui.EventSource})
		synctest.Wait()
		if got := n.Load(); got < 2 || got > 3 {
			t.Fatalf("%d refreshes after a settings and a source change", got)
		}
	})
}
