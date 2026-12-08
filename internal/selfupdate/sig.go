// Package selfupdate is how a Paddock updates itself to the latest
// release: the check of a release's SHA256SUMS against its signature (made
// with the updater key of app/mygo.json, whose public half is compiled in
// here), and the CLI's own update (`paddock update`, and a Hub run by
// `paddock hub` updated at a paired device's request): download, verify,
// replace the binary, restart the services, roll back when the new one
// does not come up.
package selfupdate

import (
	"bufio"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
)

// releaseKey is the public half of the updater key pair: updates.publicKey
// in app/mygo.json, which the desktop app's updater checks its updates
// with. The private half (the MYGO_UPDATER_PRIVATE_KEY secret of the
// release workflow) signs each release's SHA256SUMS too (scripts/sign-sums),
// as SHA256SUMS.sig. A test of this package keeps the two the same.
const releaseKey = "yGYtU+C42DHd/efb2hWdKS8iyXiE+XzP8L+TkiovEuM="

// SigName is the signature of a release's SHA256SUMS, among its files.
const SigName = "SHA256SUMS.sig"

// publicKey is the key SHA256SUMS must be signed with: releaseKey, but in
// builds with the paddock_testkey tag (testkey.go), which a test may give
// another. Release builds do not have the tag.
var publicKey = releaseKey

// TestBuild: built with the paddock_testkey tag, whose key and release
// server a test may set (testkey.go). Always false in a release build.
var TestBuild bool

// testReleases replaces where releases come from, in a test build only.
var testReleases string

// ErrUnsigned: the release has no signature of its SHA256SUMS. Releases
// before 0.0.6 have none, so a CLI does not update itself to them.
var ErrUnsigned = errors.New("the release's SHA256SUMS is not signed")

// ErrBadSignature: SHA256SUMS.sig is not a signature of SHA256SUMS by the
// release key.
var ErrBadSignature = errors.New("the release's SHA256SUMS is not signed with Paddock's release key")

// ParseKey reads a public key as app/mygo.json keeps it (base64 of its 32
// bytes).
func ParseKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid release public key")
	}
	return ed25519.PublicKey(b), nil
}

// Key is the public key releases are checked with.
func Key() ed25519.PublicKey {
	k, err := ParseKey(publicKey)
	if err != nil {
		panic(err)
	}
	return k
}

// SignSums signs SHA256SUMS: Ed25519 over the SHA-256 of the file, in
// base64, as the desktop updater's archives are signed (mygo's
// update.Sign). key is the 64-byte private key.
func SignSums(key ed25519.PrivateKey, sums []byte) string {
	d := sha256.Sum256(sums)
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, d[:]))
}

// VerifySums checks sig, SHA256SUMS.sig's text, against sums with pub.
func VerifySums(pub ed25519.PublicKey, sums []byte, sig string) error {
	sig = strings.TrimSpace(sig)
	if sig == "" {
		return ErrUnsigned
	}
	b, err := base64.StdEncoding.DecodeString(sig)
	if err != nil {
		return ErrBadSignature
	}
	d := sha256.Sum256(sums)
	if !ed25519.Verify(pub, d[:], b) {
		return ErrBadSignature
	}
	return nil
}

// SumFor is the SHA-256 (lowercase hex) SHA256SUMS lists for name.
func SumFor(sums []byte, name string) (string, bool) {
	sc := bufio.NewScanner(bytes.NewReader(sums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			return strings.ToLower(f[0]), true
		}
	}
	return "", false
}
