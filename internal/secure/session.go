// Package secure runs end-to-end encrypted sessions between a device and
// its Hub with the Noise Protocol Framework (github.com/flynn/noise), over
// any MsgConn: a TCP connection on the LAN, a relay channel.
//
// # Handshakes
//
// The device always initiates and always knows the Hub's static key in
// advance (it came from the pairing QR code), which is what Noise IK is for:
//
//	Noise_IK_25519_ChaChaPoly_BLAKE2s       a paired device connecting
//	  -> e, es, s, ss
//	  <- e, ee, se
//	Noise_IKpsk2_25519_ChaChaPoly_BLAKE2s   a new device pairing
//	  -> e, es, s, ss
//	  <- e, ee, se, psk
//
// Why IK: the device's identity (its static key) travels encrypted to the
// Hub's key, so a relay or LAN observer never learns which device is
// talking; the Hub is authenticated from the first message (no trust on
// first use: the key came from the QR code); and it costs one round trip.
// XX would expose nothing more but would take 1.5 round trips and would
// let the device learn the Hub key from the wire, which is weaker than a
// key pinned by scanning. KK would need the Hub to know the device's key
// before the first message, which is not true while pairing, and gives the
// initiator no identity hiding.
//
// Pairing adds the QR code's one-time secret as the PSK in position 2, as
// WireGuard does: the Hub reads message 1 (learning the device key and the
// offer ID from its encrypted payload), looks up that offer's secret, and
// mixes it in. Only someone who scanned the code can then complete the
// handshake, and the device key is bound to the secret in the same
// transcript. The Hub treats the pairing as done only after it decrypts the
// first transport message (proof the device holds the PSK).
//
// IK message 1 is replayable (it has no Hub ephemeral contribution), so its
// payload carries hints only (protocol version, offer ID), never commands;
// a replay yields a message 2 nobody but the real device can use.
//
// Each wire message 1 is prefixed with two cleartext bytes, the version
// and the mode (IK or IKpsk2), so the Hub can pick the handshake.
//
// # Asking for the Hub's keys
//
// A device holding only a short pairing code knows a fingerprint of the
// Hub's identity, not its static key. Before message 1 it may send the two
// bytes {Version, ModeKeys}; the Hub answers once per connection with the
// same two bytes and its key statement (ServerConfig.Keys: public keys and
// a signature, in clear), then waits for message 1 as usual. The device
// must check the statement against its fingerprint before using the key
// (pairing.VerifyHubKeys): nothing here vouches for it.
//
// # Transport
//
// After the handshake each message is one Noise transport message (at most
// MaxPayload plaintext bytes). Noise's 64-bit nonces make every message
// single-use and ordered: a tampered, replayed, reordered or dropped
// message fails to decrypt, and the session is then dead (both ends must
// re-handshake). Both directions rekey (Noise Rekey) every RekeyEvery
// messages in lockstep, which needs no signalling because delivery is
// ordered.
package secure

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/flynn/noise"
)

// Version is the wire version byte.
const Version = 1

// Mode picks the handshake pattern.
type Mode byte

const (
	ModeIK      Mode = 1 // paired device
	ModePairing Mode = 2 // IKpsk2 with the offer secret
	ModeKeys    Mode = 3 // not a handshake: a request for the Hub's keys
)

// MaxPayload is the most plaintext one transport message carries.
const MaxPayload = noise.MaxMsgLen - 16

// DefaultRekeyEvery is how many messages each direction sends before its
// key is ratcheted forward.
const DefaultRekeyEvery = 1 << 16

var suite = noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashBLAKE2s)

// Key is an X25519 static key pair.
type Key struct {
	Private []byte
	Public  []byte
}

func (k Key) dh() noise.DHKey { return noise.DHKey{Private: k.Private, Public: k.Public} }

// Errors.
var (
	ErrDecrypt  = errors.New("secure: message failed authentication")
	ErrRejected = errors.New("secure: rejected by peer")
	ErrClosed   = errors.New("secure: session closed")
)

// ClientConfig configures the initiating (device) side.
type ClientConfig struct {
	Static     Key
	PeerStatic []byte // the Hub's static key, from pairing
	PSK        []byte // set when pairing: the offer's one-time secret
	Prologue   []byte // must match the Hub's
	Payload    []byte // carried in message 1 (encrypted, but replayable)
	RekeyEvery uint64
}

// Hello is what the Hub learns from message 1.
type Hello struct {
	Mode       Mode
	PeerStatic []byte
	Payload    []byte
}

// ServerConfig configures the responding (Hub) side.
type ServerConfig struct {
	Static   Key
	Prologue []byte
	// Check decides whether to go on after message 1. For ModePairing it
	// must return the PSK. Reply is carried in message 2.
	Check      func(h Hello) (psk, reply []byte, err error)
	RekeyEvery uint64
	// Keys answers a ModeKeys request; nil refuses it.
	Keys []byte
}

// Session is an established encrypted session. Send and Recv may be used
// concurrently with each other.
type Session struct {
	conn       MsgConn
	peer       []byte
	hash       []byte
	peerReply  []byte
	hello      Hello
	rekeyEvery uint64

	smu   sync.Mutex
	send  *noise.CipherState
	sent  uint64
	rmu   sync.Mutex
	recv  *noise.CipherState
	recvd uint64

	closeOnce sync.Once
	mu        sync.Mutex
	err       error
}

func pattern(m Mode) (noise.HandshakePattern, int, error) {
	switch m {
	case ModeIK:
		return noise.HandshakeIK, 0, nil
	case ModePairing:
		return noise.HandshakeIK, 2, nil
	}
	return noise.HandshakePattern{}, 0, fmt.Errorf("secure: unknown mode %d", m)
}

// withContext closes conn if ctx ends before fn returns, so a handshake
// cannot hang on a silent peer. Once fn has returned the connection is
// left alone: callers end ctx as soon as the handshake is done, and a
// watcher that saw both "done" and "ended" could close a good session.
func withContext(ctx context.Context, conn MsgConn, fn func() error) error {
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	err := fn()
	if !stop() {
		return ctx.Err() // ended during fn: conn is closed
	}
	return err
}

// Client runs the device side of the handshake.
func Client(ctx context.Context, conn MsgConn, cfg ClientConfig) (*Session, error) {
	mode := ModeIK
	if cfg.PSK != nil {
		mode = ModePairing
	}
	pat, place, _ := pattern(mode)
	if len(cfg.PeerStatic) != 32 {
		return nil, errors.New("secure: hub key missing")
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite: suite, Pattern: pat, Initiator: true, Prologue: cfg.Prologue,
		StaticKeypair: cfg.Static.dh(), PeerStatic: cfg.PeerStatic,
		PresharedKey: cfg.PSK, PresharedKeyPlacement: place,
	})
	if err != nil {
		return nil, err
	}
	var s *Session
	err = withContext(ctx, conn, func() error {
		msg, _, _, err := hs.WriteMessage([]byte{Version, byte(mode)}, cfg.Payload)
		if err != nil {
			return err
		}
		if err := conn.WriteMsg(msg); err != nil {
			return err
		}
		in, err := conn.ReadMsg()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrRejected, err)
		}
		reply, c1, c2, err := hs.ReadMessage(nil, in)
		if err != nil {
			return ErrDecrypt
		}
		s = newSession(conn, c1, c2, cfg.PeerStatic, hs.ChannelBinding(), cfg.RekeyEvery)
		s.peerReply = reply
		return nil
	})
	if err != nil {
		conn.Close()
		return nil, err
	}
	return s, nil
}

// FetchKeys asks the Hub for its key statement (see "Asking for the
// Hub's keys") on a fresh connection, before Client. The answer is
// unauthenticated: check it before use.
func FetchKeys(ctx context.Context, conn MsgConn) ([]byte, error) {
	var out []byte
	err := withContext(ctx, conn, func() error {
		if err := conn.WriteMsg([]byte{Version, byte(ModeKeys)}); err != nil {
			return err
		}
		in, err := conn.ReadMsg()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrRejected, err)
		}
		if len(in) < 2 || in[0] != Version || Mode(in[1]) != ModeKeys {
			return fmt.Errorf("%w: not a key statement", ErrRejected)
		}
		out = in[2:]
		return nil
	})
	if err != nil {
		conn.Close()
		return nil, err
	}
	return out, nil
}

// Server runs the Hub side of the handshake on a connection whose first
// message has not been read yet.
func Server(ctx context.Context, conn MsgConn, cfg ServerConfig) (*Session, error) {
	var s *Session
	err := withContext(ctx, conn, func() error {
		in, err := conn.ReadMsg()
		if err != nil {
			return err
		}
		if len(in) == 2 && in[0] == Version && Mode(in[1]) == ModeKeys && cfg.Keys != nil {
			if err := conn.WriteMsg(append([]byte{Version, byte(ModeKeys)}, cfg.Keys...)); err != nil {
				return err
			}
			if in, err = conn.ReadMsg(); err != nil {
				return err
			}
		}
		if len(in) < 2 || in[0] != Version {
			return errors.New("secure: unsupported handshake version")
		}
		mode := Mode(in[1])
		pat, place, err := pattern(mode)
		if err != nil {
			return err
		}
		hs, err := noise.NewHandshakeState(noise.Config{
			CipherSuite: suite, Pattern: pat, Initiator: false, Prologue: cfg.Prologue,
			StaticKeypair: cfg.Static.dh(), PresharedKeyPlacement: place,
		})
		if err != nil {
			return err
		}
		payload, _, _, err := hs.ReadMessage(nil, in[2:])
		if err != nil {
			return ErrDecrypt
		}
		hello := Hello{Mode: mode, PeerStatic: append([]byte(nil), hs.PeerStatic()...), Payload: payload}
		var psk, reply []byte
		if cfg.Check != nil {
			if psk, reply, err = cfg.Check(hello); err != nil {
				return err
			}
		}
		if mode == ModePairing {
			if err := hs.SetPresharedKey(psk); err != nil {
				return err
			}
		}
		out, c1, c2, err := hs.WriteMessage(nil, reply)
		if err != nil {
			return err
		}
		if err := conn.WriteMsg(out); err != nil {
			return err
		}
		// The responder's ciphers come back in the same order: c1 is
		// initiator->responder.
		s = newSession(conn, c2, c1, hello.PeerStatic, hs.ChannelBinding(), cfg.RekeyEvery)
		s.hello = hello
		return nil
	})
	if err != nil {
		conn.Close()
		return nil, err
	}
	return s, nil
}

func newSession(conn MsgConn, send, recv *noise.CipherState, peer, hash []byte, rekey uint64) *Session {
	if rekey == 0 {
		rekey = DefaultRekeyEvery
	}
	return &Session{conn: conn, send: send, recv: recv, peer: peer, hash: hash, rekeyEvery: rekey}
}

// PeerStatic is the other side's static public key.
func (s *Session) PeerStatic() []byte { return s.peer }

// HandshakeHash identifies this session (the Noise channel binding); both
// ends see the same value.
func (s *Session) HandshakeHash() []byte { return s.hash }

// Reply is the Hub's message 2 payload, on the device side.
func (s *Session) Reply() []byte { return s.peerReply }

// Hello is what the device sent in message 1, on the Hub side.
func (s *Session) Hello() Hello { return s.hello }

// Conn is the carrier underneath.
func (s *Session) Conn() MsgConn { return s.conn }

// Send encrypts and sends one message of at most MaxPayload bytes.
func (s *Session) Send(p []byte) error {
	if len(p) > MaxPayload {
		return ErrTooLarge
	}
	if err := s.Err(); err != nil {
		return err
	}
	s.smu.Lock()
	defer s.smu.Unlock()
	out, err := s.send.Encrypt(make([]byte, 0, len(p)+16), nil, p)
	if err != nil {
		return s.fail(err)
	}
	s.sent++
	if s.sent%s.rekeyEvery == 0 {
		s.send.Rekey()
	}
	if err := s.conn.WriteMsg(out); err != nil {
		return s.fail(err)
	}
	return nil
}

// Recv returns the next decrypted message. Any authentication failure
// (tampering, replay, reordering, wrong key) ends the session.
func (s *Session) Recv() ([]byte, error) {
	s.rmu.Lock()
	defer s.rmu.Unlock()
	if err := s.Err(); err != nil {
		return nil, err
	}
	in, err := s.conn.ReadMsg()
	if err != nil {
		return nil, s.fail(err)
	}
	p, err := s.recv.Decrypt(nil, nil, in)
	if err != nil {
		return nil, s.fail(ErrDecrypt)
	}
	s.recvd++
	if s.recvd%s.rekeyEvery == 0 {
		s.recv.Rekey()
	}
	return p, nil
}

func (s *Session) fail(err error) error {
	s.mu.Lock()
	if s.err == nil {
		s.err = err
	}
	err = s.err
	s.mu.Unlock()
	s.closeOnce.Do(func() { s.conn.Close() })
	return err
}

// Err is the error that ended the session, if any.
func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Close ends the session.
func (s *Session) Close() error {
	s.fail(ErrClosed)
	return nil
}
