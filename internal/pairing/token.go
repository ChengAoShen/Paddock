package pairing

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Relay tokens let the relay admit a connection to a Hub's room without
// knowing anything else about the Hub: the room name is the Hub's Ed25519
// public key, and every token is signed by it.
//
//	token   = base64url(claims JSON) "." base64url(signature)
//	signed  = "paddock-relay-v1." + base64url(claims JSON)
//
// Subjects:
//
//	"hub"            the Hub itself (short-lived, minted per connection)
//	"dev:<id>"       a paired device (long-lived, refreshed over the channel)
//	"pair:<offer>"   a phone completing pairing (lives as long as the offer)
//
// The relay only uses tokens to keep strangers out of a room; who may do
// what is decided by the Hub after the end-to-end handshake.
const tokenDomain = "paddock-relay-v1."

// Claims are a relay token's contents.
type Claims struct {
	Hub string `json:"hub"`
	Sub string `json:"sub"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
}

// Token lifetimes.
const (
	// HubTokenTTL stays under the 15 minutes the relay accepts for a
	// Hub token (relay/src/token.ts); the Hub link renews it before then.
	HubTokenTTL    = 14 * time.Minute
	DeviceTokenTTL = 30 * 24 * time.Hour
)

// Subject helpers.
func DeviceSubject(id string) string     { return "dev:" + id }
func PairingSubject(offer string) string { return "pair:" + offer }

// IssueToken signs a relay token for sub valid for ttl.
func (h *Hub) IssueToken(sub string, ttl time.Duration) string {
	now := time.Now()
	c := Claims{Hub: h.ID(), Sub: sub, Iat: now.Unix(), Exp: now.Add(ttl).Unix()}
	body, _ := json.Marshal(c)
	p := b64.EncodeToString(body)
	return p + "." + b64.EncodeToString(h.Sign([]byte(tokenDomain+p)))
}

// VerifyToken checks a token's signature against the Hub key it names and
// its expiry, returning its claims.
func VerifyToken(tok string, now time.Time) (*Claims, error) {
	p, s, ok := strings.Cut(tok, ".")
	if !ok {
		return nil, errors.New("token: malformed")
	}
	body, err := b64.DecodeString(p)
	if err != nil {
		return nil, fmt.Errorf("token: %w", err)
	}
	sig, err := b64.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("token: %w", err)
	}
	var c Claims
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, fmt.Errorf("token: %w", err)
	}
	pub, err := DecodeKey(c.Hub)
	if err != nil {
		return nil, fmt.Errorf("token: hub: %w", err)
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), []byte(tokenDomain+p), sig) {
		return nil, errors.New("token: bad signature")
	}
	if now.Unix() >= c.Exp {
		return nil, errors.New("token: expired")
	}
	return &c, nil
}

// TokenExpiry reads a token's expiry without verifying it (the holder uses
// it to decide when to ask for a fresh one).
func TokenExpiry(tok string) time.Time {
	p, _, _ := strings.Cut(tok, ".")
	body, err := b64.DecodeString(p)
	if err != nil {
		return time.Time{}
	}
	var c Claims
	if json.Unmarshal(body, &c) != nil {
		return time.Time{}
	}
	return time.Unix(c.Exp, 0)
}
