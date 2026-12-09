package relay

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// A channel is one device session's message stream across the relay. The
// WebSocket under it may drop and come back (phones change networks); the
// channel numbers its messages and resends what the other end has not
// acknowledged, so the Noise session above sees a lossless, ordered stream
// and survives reconnects. Duplicates are dropped by sequence number before
// they reach Noise (which would reject them anyway).
//
//	+---------------+------+-------------+---------+
//	| session ID    | kind | seq         | body    |
//	| 8 bytes       | 1    | 8 bytes BE  |         |
//	+---------------+------+-------------+---------+
//
//	kind 1 DATA   body is one Noise message; seq counts from 1
//	kind 2 ACK    seq is the highest message received in order
//	kind 3 CLOSE  the session is over
const (
	chData  byte = 1
	chAck   byte = 2
	chClose byte = 3

	chHeader = 8 + 1 + 8
)

// Channel limits.
const (
	maxUnacked = 4 << 20 // bytes sent but not acknowledged before writers wait
	ackEvery   = 16
	ackDelay   = 100 * time.Millisecond
)

// resendAfter is how long a frame waits for its ACK before being resent
// (a variable so tests can shorten it; atomic, as links of earlier tests
// may still be reading it).
var resendAfterNs atomic.Int64

func init() { resendAfterNs.Store(int64(2 * time.Second)) }

func resendAfter() time.Duration { return time.Duration(resendAfterNs.Load()) }

type sessionID [8]byte

func newSessionID() sessionID {
	var s sessionID
	_, _ = rand.Read(s[:])
	return s
}

func chFrame(sess sessionID, kind byte, seq uint64, body []byte) []byte {
	b := make([]byte, chHeader+len(body))
	copy(b, sess[:])
	b[8] = kind
	binary.BigEndian.PutUint64(b[9:], seq)
	copy(b[chHeader:], body)
	return b
}

func parseChFrame(b []byte) (sess sessionID, kind byte, seq uint64, body []byte, ok bool) {
	if len(b) < chHeader {
		return sess, 0, 0, nil, false
	}
	copy(sess[:], b)
	return sess, b[8], binary.BigEndian.Uint64(b[9:]), b[chHeader:], true
}

type outFrame struct {
	seq    uint64
	frame  []byte
	sentAt time.Time
}

// ErrChannelClosed is returned once the channel ends.
var ErrChannelClosed = errors.New("relay: channel closed")

type channel struct {
	sess sessionID
	send func(frame []byte) error // nil error does not mean delivered

	mu        sync.Mutex
	nextSeq   uint64
	unacked   []outFrame
	unackedN  int
	delivered uint64
	sinceAck  int
	lastAck   uint64
	dupAcks   int
	ackTimer  *time.Timer
	space     chan struct{}

	inbox     chan []byte
	done      chan struct{}
	closeOnce sync.Once
	err       error
	onClose   func()
}

func newChannel(sess sessionID, send func([]byte) error) *channel {
	return &channel{sess: sess, send: send, nextSeq: 1, space: make(chan struct{}, 1),
		inbox: make(chan []byte, 1024), done: make(chan struct{})}
}

// WriteMsg queues p and sends it now if the link is up.
func (c *channel) WriteMsg(p []byte) error {
	for {
		c.mu.Lock()
		select {
		case <-c.done:
			c.mu.Unlock()
			return c.Err()
		default:
		}
		if c.unackedN+len(p) <= maxUnacked || len(c.unacked) == 0 {
			break
		}
		c.mu.Unlock()
		select {
		case <-c.space:
		case <-c.done:
			return c.Err()
		}
	}
	f := chFrame(c.sess, chData, c.nextSeq, p)
	c.unacked = append(c.unacked, outFrame{seq: c.nextSeq, frame: f, sentAt: time.Now()})
	c.unackedN += len(f)
	c.nextSeq++
	c.mu.Unlock()
	_ = c.send(f) // lost frames are resent
	return nil
}

// ReadMsg returns the next message in order.
func (c *channel) ReadMsg() ([]byte, error) {
	select {
	case p := <-c.inbox:
		return p, nil
	case <-c.done:
		select {
		case p := <-c.inbox:
			return p, nil
		default:
		}
		return nil, c.Err()
	}
}

// Close ends the channel and tells the other end.
func (c *channel) Close() error {
	select {
	case <-c.done:
		return nil
	default:
	}
	_ = c.send(chFrame(c.sess, chClose, 0, nil))
	c.finish(ErrChannelClosed)
	return nil
}

func (c *channel) finish(err error) bool {
	first := false
	c.closeOnce.Do(func() {
		first = true
		c.mu.Lock()
		c.err = err
		if c.ackTimer != nil {
			c.ackTimer.Stop()
		}
		c.mu.Unlock()
		close(c.done)
		if c.onClose != nil {
			c.onClose()
		}
	})
	return first
}

func (c *channel) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		return ErrChannelClosed
	}
	return c.err
}

// handle processes a frame from the other end.
func (c *channel) handle(kind byte, seq uint64, body []byte) {
	switch kind {
	case chData:
		c.mu.Lock()
		if seq != c.delivered+1 {
			// A duplicate (already have it) or a gap (the missing one
			// will be resent): either way ask for what we need next.
			c.mu.Unlock()
			c.sendAck()
			return
		}
		c.delivered = seq
		c.sinceAck++
		now := c.sinceAck >= ackEvery
		if !now && c.ackTimer == nil {
			c.ackTimer = time.AfterFunc(ackDelay, c.sendAck)
		}
		c.mu.Unlock()
		select {
		case c.inbox <- append([]byte(nil), body...):
		case <-c.done:
			return
		}
		if now {
			c.sendAck()
		}
	case chAck:
		c.mu.Lock()
		// The same ACK twice while frames are outstanding means the
		// receiver saw a gap: resend the first missing frame now rather
		// than waiting for the timer (fast retransmit).
		var retransmit []byte
		if seq == c.lastAck && len(c.unacked) > 0 && c.unacked[0].seq == seq+1 {
			if c.dupAcks++; c.dupAcks >= 2 {
				c.dupAcks = 0
				c.unacked[0].sentAt = time.Now()
				retransmit = c.unacked[0].frame
			}
		} else {
			c.lastAck, c.dupAcks = seq, 0
		}
		i := 0
		for i < len(c.unacked) && c.unacked[i].seq <= seq {
			c.unackedN -= len(c.unacked[i].frame)
			i++
		}
		c.unacked = c.unacked[i:]
		c.mu.Unlock()
		if retransmit != nil {
			_ = c.send(retransmit)
		}
		select {
		case c.space <- struct{}{}:
		default:
		}
	case chClose:
		c.finish(io.EOF)
	}
}

func (c *channel) sendAck() {
	c.mu.Lock()
	seq := c.delivered
	c.sinceAck = 0
	if c.ackTimer != nil {
		c.ackTimer.Stop()
		c.ackTimer = nil
	}
	c.mu.Unlock()
	select {
	case <-c.done:
		return
	default:
	}
	_ = c.send(chFrame(c.sess, chAck, seq, nil))
}

// resend sends unacknowledged frames again: all of them after a
// reconnect, otherwise those older than resendAfter.
func (c *channel) resend(all bool) {
	c.mu.Lock()
	var frames [][]byte
	now := time.Now()
	for i := range c.unacked {
		if all || now.Sub(c.unacked[i].sentAt) >= resendAfter() {
			c.unacked[i].sentAt = now
			frames = append(frames, c.unacked[i].frame)
		}
	}
	c.mu.Unlock()
	for _, f := range frames {
		if c.send(f) != nil {
			return
		}
	}
}
