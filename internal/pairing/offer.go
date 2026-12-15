package pairing

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// OfferScheme is the URL scheme of a pairing offer.
const OfferScheme = "paddock"

// Offer is what the Hub shows as a QR code. Whoever scans it learns the
// Hub's static key (so the handshake cannot be intercepted) and a one-time
// secret that proves to the Hub they saw the code (the Noise PSK). It is
// good for one pairing until it expires.
type Offer struct {
	Version    int      `json:"v"`
	HubID      string   `json:"h"`           // Hub Ed25519 key: relay room
	HubName    string   `json:"n,omitempty"` // shown on the phone
	HubKey     string   `json:"k"`           // Hub X25519 static key
	ID         string   `json:"i"`           // offer ID
	Secret     string   `json:"s"`           // 32-byte one-time secret
	Addrs      []string `json:"a,omitempty"` // host:port to try directly (LAN, Tailscale)
	Relay      string   `json:"r,omitempty"` // relay base URL, wss://…
	RelayToken string   `json:"t,omitempty"` // pair:<ID> token for the relay
	Expires    int64    `json:"e"`           // unix seconds

	// seed is the short code's secret (short.go), which Secret and ID are
	// derived from; only the Hub that made the offer has it.
	seed []byte
}

// URL encodes the offer for a QR code: paddock://pair?o=<base64url JSON>.
func (o *Offer) URL() string {
	b, _ := json.Marshal(o)
	return OfferScheme + "://pair?o=" + b64.EncodeToString(b)
}

// ParseOffer decodes an offer URL (or the bare base64 payload) and checks
// it is complete and unexpired.
func ParseOffer(s string) (*Offer, error) {
	s = strings.TrimSpace(s)
	payload := s
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("offer: %w", err)
		}
		if u.Scheme != OfferScheme || u.Host != "pair" {
			return nil, errors.New("offer: not a paddock pairing link")
		}
		payload = u.Query().Get("o")
	}
	b, err := b64.DecodeString(payload)
	if err != nil {
		return nil, fmt.Errorf("offer: %w", err)
	}
	var o Offer
	if err := json.Unmarshal(b, &o); err != nil {
		return nil, fmt.Errorf("offer: %w", err)
	}
	if o.Version != 1 {
		return nil, fmt.Errorf("offer: version %d not supported", o.Version)
	}
	if _, err := DecodeKey(o.HubID); err != nil {
		return nil, fmt.Errorf("offer: hub id: %w", err)
	}
	if _, err := DecodeKey(o.HubKey); err != nil {
		return nil, fmt.Errorf("offer: hub key: %w", err)
	}
	if _, err := DecodeKey(o.Secret); err != nil {
		return nil, fmt.Errorf("offer: secret: %w", err)
	}
	if o.ID == "" {
		return nil, errors.New("offer: no id")
	}
	if len(o.Addrs) == 0 && o.Relay == "" {
		return nil, errors.New("offer: no address or relay to reach the hub")
	}
	if time.Now().Unix() >= o.Expires {
		return nil, errors.New("offer: expired; show a new code with `paddock devices pair`")
	}
	return &o, nil
}

// SecretBytes is the decoded one-time secret.
func (o *Offer) SecretBytes() []byte { k, _ := DecodeKey(o.Secret); return k }

// HubKeyBytes is the decoded Hub static key.
func (o *Offer) HubKeyBytes() []byte { k, _ := DecodeKey(o.HubKey); return k }
