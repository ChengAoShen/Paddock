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
//	kind 4 CAPS   seq 0; body is what the sender understands (capBatch)
//	kind 5 BATCH  seq 0; body is whole frames of this session, each
//	              preceded by its length (u32 BE)
//
// Every WebSocket message through the relay is a billed request of its
// Durable Object, so once both ends have said they understand BATCH (CAPS)
// the frames a channel sends close together go as one message (batchWait),
// and an acknowledgement waiting to go rides along with data. Peers from
// before CAPS and BATCH (0.0.13 and earlier) ignore kinds they do not
// know: they never announce, and so are never sent a batch.
//
// A peer that also says LAZY (0.0.22) waits resendAfter (20 s) before it
// resends, so acknowledgements to it may wait ackDelayLazy (10 s: a reply
// streaming in at a patch every 2 s is acknowledged once in five), and a stream
// to it (a reply being written) leaves in batches up to batchBusyMax
// apart. Peers from 0.0.14 to 0.0.21 resend after 2 s: they are
// acknowledged within ackDelayBatched as before.
const (
	chData  byte = 1
	chAck   byte = 2
	chClose byte = 3
	chCaps  byte = 4
	chBatch byte = 5

	chHeader = 8 + 1 + 8
)

// CAPS bits.
const (
	capBatch byte = 1
	capLazy  byte = 2
)

// Channel limits.
const (
	maxUnacked = 4 << 20 // bytes sent but not acknowledged before writers wait
	ackEvery   = 16
	ackDelay   = 100 * time.Millisecond

	// With a peer that takes batches: frames queue a while (or up to
	// batchMax bytes) and leave together. After a quiet spell (quietGap
	// since the last batch) they wait batchFirst, for the frames written
	// with them (a request's, a reply's); while frames keep coming they
	// wait batchBusy, and to a lazy peer longer and longer, up to
	// batchBusyMax. Acknowledgements wait longer still, most riding along
	// with data, and well within the peer's resend time.
	batchFirst      = 15 * time.Millisecond
	batchBusy       = 200 * time.Millisecond
	batchBusyMax    = time.Second
	quietGap        = time.Second
	batchMax        = 48 << 10 // under the relay's 70 KiB message limit
	ackEveryBatched = 64
	ackBytesBatched = 1 << 20
	ackDelayBatched = 400 * time.Millisecond
	ackDelayLazy    = 10 * time.Second

	// reconnectGrace is how long a link that came back waits for the
	// other end's ACK (buffered by the relay, or answering ours) before
	// resending what is still unacknowledged.
	reconnectGrace = 750 * time.Millisecond
)

// resendAfter is how long a frame waits for its ACK before being resent
// (a variable so tests can shorten it; atomic, as links of earlier tests
// may still be reading it).
var resendAfterNs atomic.Int64

// Frames are lost only around a link's drop, after which what is not
// acknowledged is resent at once (reconnected), so the timer is a last
// resort and may be long.
func init() { resendAfterNs.Store(int64(20 * time.Second)) }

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

// batchFrame packs frames of one session into a BATCH frame.
func batchFrame(sess sessionID, frames [][]byte) []byte {
	n := 0
	for _, f := range frames {
		n += 4 + len(f)
	}
	body := make([]byte, 0, n)
	for _, f := range frames {
		body = binary.BigEndian.AppendUint32(body, uint32(len(f)))
		body = append(body, f...)
	}
	return chFrame(sess, chBatch, 0, body)
}

// unbatch calls fn with each frame of a BATCH frame's body, in order,
// leaving out batches inside it and stopping at the first malformed one.
func unbatch(body []byte, fn func(frame []byte)) {
	for len(body) >= 4 {
		n := binary.BigEndian.Uint32(body)
		if uint64(n) > uint64(len(body)-4) || n < chHeader {
			return
		}
		f := body[4 : 4+n]
		body = body[4+n:]
		if f[8] != chBatch {
			fn(f)
		}
	}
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
	send func(frame []byte) error // c.out: batches when the peer takes them; nil error does not mean delivered
	raw  func(frame []byte) error // the link itself

	mu         sync.Mutex
	nextSeq    uint64
	unacked    []outFrame
	unackedN   int
	delivered  uint64
	sinceAck   int
	sinceAckN  int
	lastAck    uint64
	dupAcks    int
	ackTimer   *time.Timer
	space      chan struct{}
	resendWait *time.Timer // reconnected's delayed resend
	// announceFirst: send CAPS right after the first DATA frame (a
	// device; the Hub announces when that frame arrives).
	announceFirst bool

	// batching: the peer sent CAPS with capBatch (and so takes BATCH);
	// lazy: with capLazy. caps is what this end announces.
	// held: the link was let go on purpose (DeviceConn.Park): no resend
	// and no ACK goes out, so neither makes the link again; reconnected
	// resends what is due once it is back.
	held     atomic.Bool
	batching atomic.Bool
	lazy     atomic.Bool
	caps     byte
	// heard: data came from the peer since the last batch began.
	heard  atomic.Bool
	qmu    sync.Mutex // the queue below, and the order frames leave in
	q      [][]byte
	qN     int
	qAck   int // index of the queued ACK, -1 none
	qTimer *time.Timer
	// lastFlush is when the last batch left, and streak how many have
	// left since the last quiet spell (batchWait).
	lastFlush time.Time
	streak    int

	inbox     chan []byte
	done      chan struct{}
	closeOnce sync.Once
	err       error
	onClose   func()
}

func newChannel(sess sessionID, send func([]byte) error) *channel {
	c := &channel{sess: sess, raw: send, nextSeq: 1, space: make(chan struct{}, 1), qAck: -1, caps: capBatch | capLazy,
		inbox: make(chan []byte, 1024), done: make(chan struct{})}
	c.send = c.out
	return c
}

// announce tells the peer what this end understands.
func (c *channel) announce() {
	_ = c.raw(chFrame(c.sess, chCaps, 0, []byte{c.caps}))
}

// out sends a frame: at once to a peer that does not take batches, else
// queued for batchWait with the frames that follow. Frames keep their
// order; a newer ACK replaces a queued one; CLOSE and big frames flush.
func (c *channel) out(f []byte) error {
	if !c.batching.Load() {
		return c.raw(f)
	}
	c.qmu.Lock()
	defer c.qmu.Unlock()
	kind := f[8]
	if len(f) > batchMax/2 || kind == chClose {
		if err := c.flushLocked(); err != nil {
			return err
		}
		return c.raw(f)
	}
	if kind == chAck && c.qAck >= 0 {
		c.q[c.qAck] = f // ACKs are cumulative: the newest says it all
		return nil
	}
	if c.qN+len(f)+4 > batchMax {
		if err := c.flushLocked(); err != nil {
			return err
		}
	}
	if kind == chAck {
		c.qAck = len(c.q)
	}
	c.q = append(c.q, f)
	c.qN += len(f) + 4
	if c.qTimer == nil {
		c.qTimer = time.AfterFunc(c.batchWait(), c.flush)
	}
	return nil
}

// batchWait is how long a batch begun now waits for more frames (qmu
// held): batchFirst after a quiet spell or when the peer sent data since
// the last batch (requests and their answers: each waits on the other),
// else batchBusy (frames keep coming unasked: a reply being written), and
// to a lazy peer twice as long for each batch in a row up to batchBusyMax.
func (c *channel) batchWait() time.Duration {
	heard := c.heard.Swap(false)
	if heard || c.lastFlush.IsZero() || time.Since(c.lastFlush) > quietGap {
		c.streak = 0
		return batchFirst
	}
	c.streak++
	if !c.lazy.Load() {
		return batchBusy
	}
	return min(batchBusy<<min(c.streak-1, 8), batchBusyMax)
}

func (c *channel) flush() {
	c.qmu.Lock()
	defer c.qmu.Unlock()
	_ = c.flushLocked()
}

func (c *channel) flushLocked() error {
	if c.qTimer != nil {
		c.qTimer.Stop()
		c.qTimer = nil
	}
	q := c.q
	if len(q) > 0 && (c.qAck < 0 || len(q) > 1) {
		// Data leaves: the acknowledgement this end owes goes with it.
		if ack := c.takeAck(); ack != nil {
			if c.qAck >= 0 {
				q[c.qAck] = ack
			} else {
				q = append(q, ack)
			}
		}
	}
	c.q, c.qN, c.qAck = nil, 0, -1
	if len(q) > 0 {
		c.lastFlush = time.Now()
	}
	switch len(q) {
	case 0:
		return nil
	case 1:
		return c.raw(q[0])
	}
	return c.raw(batchFrame(c.sess, q))
}

// takeAck is the ACK this end owes (its timer running), which then need
// not go on its own; nil when none is owed.
func (c *channel) takeAck() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ackTimer == nil {
		return nil
	}
	c.ackTimer.Stop()
	c.ackTimer = nil
	c.sinceAck, c.sinceAckN = 0, 0
	return chFrame(c.sess, chAck, c.delivered, nil)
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
	first := c.nextSeq == 1
	c.nextSeq++
	c.mu.Unlock()
	_ = c.send(f) // lost frames are resent
	if first && c.announceFirst {
		// The Hub learns of a session from its first DATA frame, and
		// ignores anything about one it does not know.
		c.announce()
	}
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
		if c.resendWait != nil {
			c.resendWait.Stop()
		}
		c.mu.Unlock()
		c.qmu.Lock()
		if c.qTimer != nil {
			c.qTimer.Stop()
			c.qTimer = nil
		}
		c.q, c.qN, c.qAck = nil, 0, -1
		c.qmu.Unlock()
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
		c.heard.Store(true)
		c.sinceAck++
		c.sinceAckN += len(body)
		every, delay := ackEvery, ackDelay
		if c.batching.Load() {
			every, delay = ackEveryBatched, ackDelayBatched
			if c.lazy.Load() {
				delay = ackDelayLazy
			}
		}
		now := c.sinceAck >= every || c.sinceAckN >= ackBytesBatched
		if !now && c.ackTimer == nil {
			c.ackTimer = time.AfterFunc(delay, c.sendAck)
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
		if retransmit != nil && !c.held.Load() {
			_ = c.send(retransmit)
		}
		select {
		case c.space <- struct{}{}:
		default:
		}
	case chClose:
		c.finish(io.EOF)
	case chCaps:
		if len(body) > 0 && body[0]&capLazy != 0 {
			c.lazy.Store(true)
		}
		if len(body) > 0 && body[0]&capBatch != 0 && !c.batching.Swap(true) {
			// The first we hear of it: answer, in case our own
			// announcement was lost.
			c.announce()
		}
	case chBatch:
		unbatch(body, func(f []byte) {
			if s, k, sq, b, ok := parseChFrame(f); ok && s == c.sess {
				c.handle(k, sq, b)
			}
		})
	}
}

// reconnected is called when the link under the channel is back. It
// tells the other end what arrived here (sendAck), and announces again if
// that end has not answered; then, after reconnectGrace (time for the
// other end's ACKs, which the relay kept or which answer ours, to arrive),
// it resends what was sent before and is still unacknowledged, rather than
// everything at once.
func (c *channel) reconnected() {
	t0 := time.Now()
	c.mu.Lock()
	started := c.nextSeq > 1 || c.delivered > 0
	got := c.delivered > 0
	if c.resendWait != nil {
		c.resendWait.Stop()
	}
	c.resendWait = time.AfterFunc(reconnectGrace, func() { c.resendBefore(t0) })
	c.mu.Unlock()
	if started && !c.batching.Load() && (c.announceFirst || got) {
		c.announce()
	}
	if got {
		c.sendAck()
	}
}

// peerBack is called when the relay says the peer is connected again:
// after reconnectGrace (time for its ACK of what it has), what is still
// unacknowledged is sent again, rather than waiting for the next resend.
func (c *channel) peerBack() { c.resendSoon(reconnectGrace) }

// linkRenewed is called when the link under the channel was replaced by
// a newer one while up (the Hub renewing its token): a frame written to
// the old one as the relay closed it is lost, so what is unacknowledged
// once the peer had time to acknowledge it (lazily) is sent again.
func (c *channel) linkRenewed() { c.resendSoon(ackDelayLazy + time.Second) }

// resendSoon sends again, after wait, what was sent before now and is
// still unacknowledged then.
// hold stops (on) or allows again the resends and ACKs, and with on
// stops the timers that would send them.
func (c *channel) hold(on bool) {
	c.held.Store(on)
	if !on {
		return
	}
	c.mu.Lock()
	if c.resendWait != nil {
		c.resendWait.Stop()
	}
	if c.ackTimer != nil {
		c.ackTimer.Stop()
		c.ackTimer = nil
	}
	c.mu.Unlock()
}

func (c *channel) resendSoon(wait time.Duration) {
	t0 := time.Now()
	c.mu.Lock()
	if c.resendWait != nil {
		c.resendWait.Stop()
	}
	c.resendWait = time.AfterFunc(wait, func() { c.resendBefore(t0) })
	c.mu.Unlock()
}

func (c *channel) sendAck() {
	if c.held.Load() {
		return // the next ACK, once the link is back, says it all
	}
	c.mu.Lock()
	seq := c.delivered
	c.sinceAck, c.sinceAckN = 0, 0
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

// resend sends unacknowledged frames again: all of them, or those older
// than resendAfter.
func (c *channel) resend(all bool) {
	if all {
		c.resendBefore(time.Now().Add(time.Hour))
		return
	}
	c.resendBefore(time.Now().Add(-resendAfter()))
}

// resendBefore sends again the unacknowledged frames last sent at or
// before t.
func (c *channel) resendBefore(t time.Time) {
	if c.held.Load() {
		return
	}
	c.mu.Lock()
	var frames [][]byte
	now := time.Now()
	for i := range c.unacked {
		if !c.unacked[i].sentAt.After(t) {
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
