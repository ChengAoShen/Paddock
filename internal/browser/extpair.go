package browser

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Pairing a Chrome extension installed from the Chrome Web Store. An
// unpacked copy Paddock writes carries config.json (the bridge's address
// and the token); a store copy has none, so it asks. Paddock (Extensions ›
// Browser) shows a short one-time code, the bridge's port and eight
// letters ("10333-K7QF-2M9D"); the extension's popup takes it and asks the
// bridge on that port for the address and the token (POST /ext/pair),
// which it keeps in chrome.storage.local (trusted contexts only). The
// code is good for ten minutes, once; five wrong tries end it. It lives in
// a file under the browser's folder: the app makes it, the bridge (in the
// Hub's process) takes it.
//
//	POST /ext/pair  {"code": "K7QF2M9D"}  → {"bridgeUrl": "ws://…/ext/ws", "token": "…"}

// PairTTL is how long a pairing code is good for.
const PairTTL = 10 * time.Minute

// pairTries is how many wrong codes end the code made.
const pairTries = 5

// pairAlphabet is Crockford's base32: no I, L, O or U to misread.
const pairAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

type pairFile struct {
	Code    string    `json:"code"`
	Expires time.Time `json:"expires"`
	Tries   int       `json:"tries,omitempty"`
}

var pairMu sync.Mutex

func (b *Browser) pairPath() string { return filepath.Join(b.Dir(), "pair-code.json") }

// NewPairCode makes a new one-time pairing code (the last one made stops
// working) and says when it expires. It reads as the bridge's port and
// eight letters in two groups.
func (b *Browser) NewPairCode(now time.Time) (string, time.Time, error) {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	code := make([]byte, len(raw))
	for i, x := range raw {
		code[i] = pairAlphabet[int(x)%len(pairAlphabet)]
	}
	f := pairFile{Code: string(code), Expires: now.Add(PairTTL)}
	pairMu.Lock()
	defer pairMu.Unlock()
	if err := os.MkdirAll(b.Dir(), 0o700); err != nil {
		return "", time.Time{}, err
	}
	data, _ := json.Marshal(f)
	if err := os.WriteFile(b.pairPath(), data, 0o600); err != nil {
		return "", time.Time{}, err
	}
	return fmt.Sprintf("%d-%s-%s", b.ExtPort(), f.Code[:4], f.Code[4:]), f.Expires, nil
}

// normPairCode is a typed code's eight letters: dashes and spaces dropped,
// the port before them dropped too, upper case, O read as 0 and I or L
// as 1.
func normPairCode(s string) string {
	s = strings.NewReplacer("-", "", " ", "", "\t", "").Replace(strings.ToUpper(strings.TrimSpace(s)))
	if len(s) > 8 {
		s = s[len(s)-8:] // "10333-K7QF-2M9D": the port goes
	}
	return strings.NewReplacer("O", "0", "I", "1", "L", "1").Replace(s)
}

// errPairCode is any code that does not pair: wrong, used, expired.
var errPairCode = errors.New("that pairing code does not work: make a new one in Paddock (Extensions › Browser)")

// takePairCode checks a typed code against the one made: right and in
// time, it is used up; wrong, it counts a try, and the fifth ends it.
func (b *Browser) takePairCode(typed string, now time.Time) error {
	pairMu.Lock()
	defer pairMu.Unlock()
	data, err := os.ReadFile(b.pairPath())
	if err != nil {
		return errPairCode
	}
	var f pairFile
	if json.Unmarshal(data, &f) != nil || f.Code == "" || !now.Before(f.Expires) || f.Tries >= pairTries {
		_ = os.Remove(b.pairPath())
		return errPairCode
	}
	if subtle.ConstantTimeCompare([]byte(normPairCode(typed)), []byte(f.Code)) != 1 {
		f.Tries++
		if f.Tries >= pairTries {
			_ = os.Remove(b.pairPath())
		} else if data, err := json.Marshal(f); err == nil {
			_ = os.WriteFile(b.pairPath(), data, 0o600)
		}
		return errPairCode
	}
	_ = os.Remove(b.pairPath())
	return nil
}

// handlePair gives the extension the bridge's address and its token for a
// pairing code (guard has checked the Host and the Origin).
func (eb *ExtBridge) handlePair(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := eb.b.takePairCode(in.Code, time.Now()); err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"bridgeUrl": eb.ExtWSURL(), "token": eb.tok})
}
