package pairing

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// The short pairing code. The long offer (Offer.URL) carries everything a
// phone needs as base64 JSON, some 400-800 characters: a QR code of 77 to
// 93 modules a side. The short one carries only what a phone cannot learn
// safely any other way, and fetches the rest from the Hub itself:
//
//	paddock://p/1<BASE32>[?r=<relay>]
//	  "1"      the format's version (one character; a later format takes "2")
//	  BASE32   RFC 4648, upper case, no padding, of:
//	    pin[16]     SHA-256(Hub ID)[:16], the Hub ID being the base64url of
//	                the Hub's Ed25519 key, as the relay and mDNS use it
//	    seed[16]    the one-time secret, 128 bits from crypto/rand
//	    addr[6]     optional: an IPv4 address and port of the Hub (big endian),
//	                the first of its LAN addresses
//	  r        only when the Hub's relay is not the default: "off" for none,
//	           else its URL
//
// The upper-case part is QR alphanumeric (5.5 bits a character), so the
// code with an address is 74 characters: version 5 at level Q, 37 modules,
// with room for a mark in its middle.
//
// What the phone does with it:
//   - It finds the Hub: by the address, by mDNS (whose instance name is
//     the pin's first five bytes, hex), or through the relay's rendezvous
//     (GET /v1/pair/{pin}?offer={id}), which the Hub opened for this offer
//     over its own authenticated room link.
//   - Before the handshake it asks for the Hub's keys (secure.ModeKeys):
//     its Ed25519 key, its X25519 Noise key and the Ed25519 signature of
//     the Noise key. It keeps them only if SHA-256 of the Ed25519 key starts
//     with the pin and the signature checks out (VerifyHubKeys).
//   - It pairs as a long offer does (Noise IKpsk2) with PSK = SHA-256 of a
//     label and the seed, and offer ID = 9 bytes of another such hash. The
//     long offer for the same pairing carries that PSK and ID itself, so
//     one offer is shown either way: phones before 0.0.8 scan the long one.
//
// Threat notes (the relay and the network are never trusted):
//   - Someone who sees the code (over a shoulder, a photo) can pair in the
//     owner's place until it is used or expires (10 minutes): as before. The
//     Hub shows which device paired, and the owner can revoke it.
//   - The relay operator learns the pin (a hash of the Hub ID it already
//     knows) and the offer ID (a hash of the seed): as before it learned the
//     offer ID from the relay token. It cannot derive the PSK from them (a
//     128-bit preimage), so it can drop or delay a pairing, not join it or
//     read it. It cannot stand in for the Hub: the phone checks the Hub's
//     keys against the pin before it sends anything secret, and Noise IK
//     then proves the Hub holds the private half. Squatting a rendezvous
//     needs the Hub's room, which needs the Hub's signature, and a forged
//     answer fails the pin.
//   - A LAN attacker (a fake mDNS answer, a spoofed address) is in the same
//     place as the relay: whatever answers must present keys that hash to
//     the pin, then complete the handshake with them. Before this format the
//     phone had the keys in the code; now it has a 128-bit hash of the
//     Ed25519 key, which signs the Noise key: finding another key with the
//     same 16-byte prefix is a second preimage, 2^128 work.
//   - The fetched keys travel in clear: they are public keys, and anyone who
//     can talk to the Hub's LAN port or relay rendezvous can ask for them.
//     That reveals the Hub ID, which the relay already sees.
const ShortVersion = '1'

// Short offer sizes.
const (
	PinSize  = 16
	SeedSize = 16
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// ShortOffer is a decoded short pairing code.
type ShortOffer struct {
	Pin  []byte // SHA-256(Hub ID)[:16]
	Seed []byte // the one-time secret
	Addr string // host:port to try first, or ""
	// Relay is the relay setting: "" the default relay, "off" none,
	// else a relay URL (resolve with relay.URL).
	Relay string
}

// HubPin is the pin of a Hub ID.
func HubPin(hubID string) []byte {
	sum := sha256.Sum256([]byte(hubID))
	return sum[:PinSize]
}

// PSK is the handshake PSK a short offer's seed stands for.
func PSK(seed []byte) []byte {
	sum := sha256.Sum256(append([]byte("paddock-pair-psk-v1."), seed...))
	return sum[:]
}

// OfferID is the offer ID a short offer's seed stands for.
func OfferID(seed []byte) string {
	sum := sha256.Sum256(append([]byte("paddock-pair-id-v1."), seed...))
	return b64.EncodeToString(sum[:9])
}

// ShortURL is the offer as a short code (see ShortVersion). It is "" for
// an offer made without a seed (only those CreateOffer makes have one).
// defaultRelay is the relay a phone assumes when the code names none.
func (o *Offer) ShortURL(defaultRelay string) string {
	if len(o.seed) != SeedSize {
		return ""
	}
	b := append(HubPin(o.HubID), o.seed...)
	for _, a := range o.Addrs {
		ap, err := netip.ParseAddrPort(a)
		if err == nil && ap.Addr().Is4() {
			ip := ap.Addr().As4()
			b = append(b, ip[:]...)
			b = binary.BigEndian.AppendUint16(b, ap.Port())
			break
		}
	}
	s := ShortPrefix + string(ShortVersion) + b32.EncodeToString(b)
	switch o.Relay {
	case defaultRelay:
	case "":
		s += "?r=off"
	default:
		s += "?r=" + url.QueryEscape(o.Relay)
	}
	return s
}

// ShortPrefix starts every short code. It stays lower case so that a
// system camera hands it to the app (Android matches schemes by case);
// the rest of the code is upper case, which QR codes store compactly.
const ShortPrefix = "paddock://p/"

// IsShortOffer reports whether s looks like a short code (of any version).
func IsShortOffer(s string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), ShortPrefix)
}

// ParseShortOffer decodes a short code. It cannot tell whether the code
// expired: the Hub says so when the phone tries it.
func ParseShortOffer(s string) (*ShortOffer, error) {
	s = strings.TrimSpace(s)
	if !IsShortOffer(s) {
		return nil, errors.New("offer: not a paddock pairing link")
	}
	rest := s[len(ShortPrefix):]
	body, query, _ := strings.Cut(rest, "?")
	if body == "" {
		return nil, errors.New("offer: empty code")
	}
	if body[0] != ShortVersion {
		return nil, fmt.Errorf("offer: code version %q is newer than this app; update Paddock", body[:1])
	}
	raw, err := b32.DecodeString(strings.ToUpper(body[1:]))
	if err != nil {
		return nil, fmt.Errorf("offer: %w", err)
	}
	if len(raw) != PinSize+SeedSize && len(raw) != PinSize+SeedSize+6 {
		return nil, fmt.Errorf("offer: code is %d bytes", len(raw))
	}
	o := &ShortOffer{Pin: raw[:PinSize], Seed: raw[PinSize : PinSize+SeedSize]}
	if a := raw[PinSize+SeedSize:]; len(a) == 6 {
		ip := net.IPv4(a[0], a[1], a[2], a[3])
		o.Addr = net.JoinHostPort(ip.String(), strconv.Itoa(int(binary.BigEndian.Uint16(a[4:]))))
	}
	if query != "" {
		q, err := url.ParseQuery(query)
		if err != nil {
			return nil, fmt.Errorf("offer: %w", err)
		}
		o.Relay = q.Get("r")
	}
	return o, nil
}

// OfferID is the ID of the offer the code stands for.
func (o *ShortOffer) OfferID() string { return OfferID(o.Seed) }

// PSK is the handshake PSK of the code.
func (o *ShortOffer) PSK() []byte { return PSK(o.Seed) }

// hubKeysDomain separates the Hub's signature over its Noise key from its
// relay tokens.
const hubKeysDomain = "paddock-hub-keys-v1."

// HubKeys is what a Hub tells a phone that holds only its pin.
type HubKeys struct {
	ID  string `json:"id"`  // the Hub ID (Ed25519 key, base64url)
	Key string `json:"key"` // the Hub's X25519 Noise key, base64url
	Sig string `json:"sig"` // Ed25519 over hubKeysDomain + Key
}

// Keys is the Hub's signed key statement, as JSON.
func (h *Hub) Keys() []byte {
	key := EncodeKey(h.Noise.Public)
	b, _ := json.Marshal(HubKeys{ID: h.ID(), Key: key, Sig: b64.EncodeToString(h.Sign([]byte(hubKeysDomain + key)))})
	return b
}

// VerifyHubKeys checks a key statement against a pin, returning the Hub ID
// and its Noise key.
func VerifyHubKeys(b, pin []byte) (hubID string, noise []byte, err error) {
	var k HubKeys
	if err := json.Unmarshal(b, &k); err != nil {
		return "", nil, fmt.Errorf("hub keys: %w", err)
	}
	if len(pin) != PinSize || subtle.ConstantTimeCompare(HubPin(k.ID), pin) != 1 {
		return "", nil, errors.New("hub keys: not the Hub in the code")
	}
	pub, err := DecodeKey(k.ID)
	if err != nil {
		return "", nil, fmt.Errorf("hub keys: id: %w", err)
	}
	noise, err = DecodeKey(k.Key)
	if err != nil {
		return "", nil, fmt.Errorf("hub keys: key: %w", err)
	}
	sig, err := b64.DecodeString(k.Sig)
	if err != nil || !ed25519.Verify(ed25519.PublicKey(pub), []byte(hubKeysDomain+k.Key), sig) {
		return "", nil, errors.New("hub keys: bad signature")
	}
	return k.ID, noise, nil
}
