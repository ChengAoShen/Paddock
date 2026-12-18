package pairing

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestHubIdentityPersistsPrivately(t *testing.T) {
	dir := t.TempDir()
	h1, err := LoadOrCreateHub(dir)
	if err != nil {
		t.Fatal(err)
	}
	h2, err := LoadOrCreateHub(dir)
	if err != nil {
		t.Fatal(err)
	}
	if h1.ID() != h2.ID() || string(h1.Noise.Public) != string(h2.Noise.Public) {
		t.Fatal("identity changed on reload")
	}
	st, err := os.Stat(filepath.Join(dir, HubFile))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("hub.json mode %v", st.Mode().Perm())
	}
	d, err := LoadOrCreateDevice(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.ID()) != 16 {
		t.Fatalf("device id %q", d.ID())
	}
}

func TestTokens(t *testing.T) {
	h, _ := NewHub("h")
	tok := h.IssueToken(DeviceSubject("abc"), time.Hour)
	c, err := VerifyToken(tok, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if c.Hub != h.ID() || c.Sub != "dev:abc" {
		t.Fatalf("claims %+v", c)
	}
	if _, err := VerifyToken(tok, time.Now().Add(2*time.Hour)); err == nil {
		t.Fatal("expired token accepted")
	}
	// Tamper with the claims: swap in another hub's key.
	other, _ := NewHub("o")
	p, s, _ := strings.Cut(tok, ".")
	op, _, _ := strings.Cut(other.IssueToken("dev:abc", time.Hour), ".")
	if _, err := VerifyToken(op+"."+s, time.Now()); err == nil {
		t.Fatal("signature from another hub accepted")
	}
	// A signature changed in its middle (its last characters may already
	// be what a fixed replacement would write).
	bad := []byte(s)
	if bad[len(bad)/2] == 'A' {
		bad[len(bad)/2] = 'B'
	} else {
		bad[len(bad)/2] = 'A'
	}
	if _, err := VerifyToken(p+"."+string(bad), time.Now()); err == nil {
		t.Fatal("bad signature accepted")
	}
	if !TokenExpiry(tok).After(time.Now()) {
		t.Fatal("expiry")
	}
}

func TestOfferRoundTripAndPairing(t *testing.T) {
	dir := t.TempDir()
	h, _ := LoadOrCreateHub(dir)
	reg := OpenRegistry(dir)
	off, err := reg.CreateOffer(h, OfferOptions{Perm: PermView, Addrs: []string{"192.168.1.2:3537"}, Relay: "wss://relay.example"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ParseOffer(off.URL())
	if err != nil {
		t.Fatal(err)
	}
	if got.Secret != off.Secret || got.HubKey != off.HubKey || got.Addrs[0] != "192.168.1.2:3537" {
		t.Fatalf("round trip %+v", got)
	}
	if c, err := VerifyToken(got.RelayToken, time.Now()); err != nil || c.Sub != "pair:"+off.ID {
		t.Fatalf("pairing token %v %+v", err, c)
	}
	sec, err := reg.OfferSecret(off.ID)
	if err != nil || string(sec) != string(got.SecretBytes()) {
		t.Fatal("secret", err)
	}
	dev, _ := NewDevice("phone")
	pd, err := reg.CompletePairing(PairRequest{OfferID: off.ID, PublicKey: dev.Noise.Public, Name: "Phone", Platform: "ios"})
	if err != nil {
		t.Fatal(err)
	}
	if pd.ID != dev.ID() || pd.Perm != PermView {
		t.Fatalf("device %+v", pd)
	}
	if _, err := reg.CompletePairing(PairRequest{OfferID: off.ID, PublicKey: dev.Noise.Public}); err != ErrOfferUsed {
		t.Fatalf("reuse: %v", err)
	}
	if _, err := reg.OfferSecret(off.ID); err != ErrOfferUsed {
		t.Fatalf("secret after use: %v", err)
	}
	if id, _ := reg.OfferDevice(off.ID); id != dev.ID() {
		t.Fatal("offer device")
	}
	if _, err := reg.Lookup(dev.Noise.Public); err != nil {
		t.Fatal(err)
	}
	if err := reg.SetPerm(dev.ID()[:6], PermFull); err != nil {
		t.Fatal(err)
	}
	if err := reg.Revoke(dev.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Lookup(dev.Noise.Public); err != ErrRevoked {
		t.Fatalf("revoked lookup: %v", err)
	}
	stranger, _ := NewDevice("x")
	if _, err := reg.Lookup(stranger.Noise.Public); err != ErrNotFound {
		t.Fatalf("stranger: %v", err)
	}
	list, _ := reg.Devices()
	if len(list) != 1 || list[0].Perm != PermFull || !list[0].Revoked {
		t.Fatalf("list %+v", list)
	}
}

func TestOfferExpiryAndParseErrors(t *testing.T) {
	dir := t.TempDir()
	h, _ := NewHub("h")
	reg := OpenRegistry(dir)
	off, _ := reg.CreateOffer(h, OfferOptions{TTL: time.Millisecond, Addrs: []string{"x:1"}})
	time.Sleep(5 * time.Millisecond)
	if _, err := reg.OfferSecret(off.ID); err != ErrOfferExpired {
		t.Fatalf("expired: %v", err)
	}
	if _, err := ParseOffer(off.URL()); err == nil {
		t.Fatal("expired offer parsed")
	}
	for _, bad := range []string{"", "https://pair?o=xx", "paddock://pair?o=!!", "paddock://pair?o=e30"} {
		if _, err := ParseOffer(bad); err == nil {
			t.Fatalf("parsed %q", bad)
		}
	}
}

func TestRegistryConcurrentWriters(t *testing.T) {
	dir := t.TempDir()
	h, _ := NewHub("h")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			reg := OpenRegistry(dir)
			off, err := reg.CreateOffer(h, OfferOptions{Addrs: []string{"x:1"}})
			if err != nil {
				t.Error(err)
				return
			}
			d, _ := NewDevice("d")
			if _, err := reg.CompletePairing(PairRequest{OfferID: off.ID, PublicKey: d.Noise.Public}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	list, _ := OpenRegistry(dir).Devices()
	if len(list) != 8 {
		t.Fatalf("got %d devices", len(list))
	}
}

func TestHubsStore(t *testing.T) {
	s := OpenHubs(t.TempDir())
	if err := s.Put(HubRecord{ID: "a", Name: "mac", PairedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update("a", func(h *HubRecord) { h.RelayToken = "t" }); err != nil {
		t.Fatal(err)
	}
	h, err := s.Get("")
	if err != nil || h.RelayToken != "t" {
		t.Fatal(h, err)
	}
	if _, err := s.Get("zzz"); err != ErrNotFound {
		t.Fatal(err)
	}
}

func TestListedFoldsRepeatPairingsAndHidesRevoked(t *testing.T) {
	t0 := time.Now()
	ds := []PairedDevice{
		{ID: "a", Name: "iPhone", Platform: "ios", PairedAt: t0},
		{ID: "b", Name: "iPhone", Platform: "ios", PairedAt: t0.Add(time.Hour)},
		{ID: "c", Name: "iPhone", Platform: "ios", PairedAt: t0.Add(-time.Hour), Online: true},
		{ID: "d", Name: "iPhone", Platform: "ios", PairedAt: t0.Add(2 * time.Hour), Revoked: true},
		{ID: "e", Name: "Mac", Platform: "macos", PairedAt: t0},
	}
	var got []string
	for _, d := range Listed(ds) {
		got = append(got, d.ID)
	}
	if strings.Join(got, "") != "bce" {
		t.Fatalf("listed %v, want b c e", got)
	}
}
