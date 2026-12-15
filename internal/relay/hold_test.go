package relay

import (
	"sync/atomic"
	"testing"
	"time"
)

// While the link is parked (hold), neither a resend nor an ACK goes out,
// so neither makes the phone's relay link again in the background; once
// it is back, what is due is sent.
func TestHeldChannelSendsNothing(t *testing.T) {
	var sent atomic.Int32
	c := newChannel(newSessionID(), func([]byte) error { sent.Add(1); return nil })
	defer c.Close()
	if err := c.WriteMsg([]byte("hello")); err != nil {
		t.Fatal(err)
	}
	base := sent.Load()
	c.hold(true)
	c.resendBefore(time.Now().Add(time.Hour))
	c.resendSoon(time.Millisecond)
	c.peerBack()
	c.delivered = 3
	c.sendAck()
	time.Sleep(50 * time.Millisecond)
	if n := sent.Load() - base; n != 0 {
		t.Fatalf("%d frames went out while held", n)
	}
	c.hold(false)
	c.resend(true)
	if sent.Load() == base {
		t.Fatal("nothing resent once the link was back")
	}
}
