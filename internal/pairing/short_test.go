package pairing

import (
	"strings"
	"testing"
)

func shortOffer(t *testing.T, o OfferOptions) (*Hub, *Offer) {
	t.Helper()
	dir := t.TempDir()
	h, err := LoadOrCreateHub(dir)
	if err != nil {
		t.Fatal(err)
	}
	off, err := OpenRegistry(dir).CreateOffer(h, o)
	if err != nil {
		t.Fatal(err)
	}
	return h, off
}

// The short code round-trips, is the same offer as the long one (its PSK
// and ID), and stays short: the prefix, the version, then QR alphanumerics.
func TestShortOfferRoundTrip(t *testing.T) {
	const def = "wss://relay.paddock.ing"
	h, off := shortOffer(t, OfferOptions{Addrs: []string{"[fd7a::1]:3537", "192.168.1.23:3537", "100.101.102.103:3537"}, Relay: def})
	s := off.ShortURL(def)
	if len(s) != 74 || !strings.HasPrefix(s, "paddock://p/1") || strings.ToUpper(s[12:]) != s[12:] {
		t.Fatalf("short code %q (%d)", s, len(s))
	}
	so, err := ParseShortOffer(s)
	if err != nil {
		t.Fatal(err)
	}
	if string(so.Pin) != string(HubPin(h.ID())) || so.Addr != "192.168.1.23:3537" || so.Relay != "" {
		t.Fatalf("parsed %+v", so)
	}
	if so.OfferID() != off.ID || EncodeKey(so.PSK()) != off.Secret {
		t.Fatal("the short code is not the long offer's pairing")
	}
	if !IsShortOffer(s) || IsShortOffer(off.URL()) {
		t.Fatal("IsShortOffer")
	}

	// Relay off, or one of one's own: said in the code.
	_, off = shortOffer(t, OfferOptions{Addrs: []string{"10.0.0.2:4000"}})
	if so, _ := ParseShortOffer(off.ShortURL(def)); so == nil || so.Relay != "off" {
		t.Fatalf("relay off: %q", off.ShortURL(def))
	}
	_, off = shortOffer(t, OfferOptions{Relay: "wss://relay.example.com/x"})
	if so, _ := ParseShortOffer(off.ShortURL(def)); so == nil || so.Relay != "wss://relay.example.com/x" || so.Addr != "" {
		t.Fatalf("own relay: %q", off.ShortURL(def))
	}
	// A later version, or a damaged code, is refused with a reason.
	if _, err := ParseShortOffer("paddock://p/2ABC"); err == nil || !strings.Contains(err.Error(), "update") {
		t.Fatalf("version 2: %v", err)
	}
	if _, err := ParseShortOffer(s[:len(s)-3]); err == nil {
		t.Fatal("a cut code parsed")
	}
	// An offer not made here (parsed from a link) has no short code.
	long, err := ParseOffer(off.URL())
	if err != nil || long.ShortURL(def) != "" {
		t.Fatalf("%v %q", err, long.ShortURL(def))
	}
}

// The Hub's key statement checks against its pin; another Hub's, or one
// with the Noise key swapped, does not.
func TestHubKeys(t *testing.T) {
	h, _ := NewHub("a")
	other, _ := NewHub("b")
	id, key, err := VerifyHubKeys(h.Keys(), HubPin(h.ID()))
	if err != nil || id != h.ID() || string(key) != string(h.Noise.Public) {
		t.Fatalf("%v %s", err, id)
	}
	if _, _, err := VerifyHubKeys(other.Keys(), HubPin(h.ID())); err == nil {
		t.Fatal("another Hub's keys matched the pin")
	}
	// The right ID with someone else's Noise key: the signature fails.
	swapped := strings.Replace(string(h.Keys()), EncodeKey(h.Noise.Public), EncodeKey(other.Noise.Public), 1)
	if _, _, err := VerifyHubKeys([]byte(swapped), HubPin(h.ID())); err == nil {
		t.Fatal("a swapped Noise key passed")
	}
	if _, _, err := VerifyHubKeys(h.Keys(), HubPin(h.ID())[:8]); err == nil {
		t.Fatal("a short pin passed")
	}
}
