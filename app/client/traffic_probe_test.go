package client

import (
	"context"
	"testing"
	"testing/synctest"
	"time"
)

// TestRelayTrafficOneWake: what one wake (a status event) costs: a
// whole workspace read.
func TestRelayTrafficOneWake(t *testing.T) {
	t.Setenv("PADDOCK_HOME", t.TempDir())
	synctest.Test(t, func(t *testing.T) {
		freshForeground()
		r := newTrafficRig(t)
		defer r.stop()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go r.page(ctx, "")
		r.measure(time.Minute)
		r.fake.resetCounts()
		before := r.rl.Received()
		r.hubBefore, r.bytesBefore = r.rl.FromHub(), r.rl.Bytes()
		r.live.wake()
		time.Sleep(10 * time.Second)
		synctest.Wait()
		r.report("one wake", r.rl.Received()-before, 10*time.Second)
		cancel()
	})
	freshForeground()
}
