// Package hotupdate keeps the client's page layer up to date without a new
// shell: signed page bundles (a zip of the built frontend) are checked
// for, downloaded, verified, unpacked into a directory of their own and
// served from there once the pages next load. The previous version is
// kept; a new version that does not report "ready" within a timeout is
// rolled back automatically and never offered again.
//
// A channel (stable, beta) is a feed: <feed>/<channel>.json holds the
// Manifest of the newest bundle, whose URL names the zip, relative to the
// feed. Manifests are signed with Ed25519 over their canonical payload,
// which includes the zip's SHA-256, so a bundle is trusted only if both
// the signature and the hash check out.
//
// The package uses only the standard library: the shell (MyGo) serves
// Handler through mygo.Protocol.Handle.
package hotupdate

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Manifest describes one page bundle.
type Manifest struct {
	// Version is the bundle's semantic version, e.g. 1.4.0 or 1.5.0-beta.2.
	Version string `json:"version"`
	// MinShell is the oldest shell version that can run the bundle (its
	// Go API, the bound services the pages call).
	MinShell string `json:"min_shell"`
	// Channel is the feed the bundle was published to.
	Channel string `json:"channel"`
	// URL locates the zip, absolute or relative to the feed's URL.
	URL string `json:"url"`
	// SHA256 is the lower-case hex digest of the zip.
	SHA256 string `json:"sha256"`
	// Size is the zip's length in bytes.
	Size int64 `json:"size"`
	// Released is when the bundle was published.
	Released time.Time `json:"released,omitzero"`
	// Notes are release notes, shown to the user.
	Notes string `json:"notes,omitempty"`
	// Signature is the base64 Ed25519 signature of Payload().
	Signature string `json:"signature"`
}

// Payload is what the signature covers: every field that decides what
// runs, one per line, so no field can be moved into another.
func (m *Manifest) Payload() []byte {
	return []byte(strings.Join([]string{
		"paddock-pages/1",
		m.Version,
		m.MinShell,
		m.Channel,
		strings.ToLower(m.SHA256),
		strconv.FormatInt(m.Size, 10),
	}, "\n"))
}

// Sign fills in Signature with priv.
func (m *Manifest) Sign(priv ed25519.PrivateKey) {
	m.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(priv, m.Payload()))
}

// ErrSignature is returned for a manifest whose signature does not verify.
var ErrSignature = errors.New("hotupdate: bad manifest signature")

// Verify checks the manifest's fields and its signature against pub.
func (m *Manifest) Verify(pub ed25519.PublicKey) error {
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("hotupdate: no public key")
	}
	if _, err := ParseVersion(m.Version); err != nil {
		return err
	}
	if m.MinShell != "" {
		if _, err := ParseVersion(m.MinShell); err != nil {
			return fmt.Errorf("hotupdate: min_shell: %w", err)
		}
	}
	if len(m.SHA256) != 64 {
		return errors.New("hotupdate: manifest has no sha256")
	}
	if m.Size <= 0 {
		return errors.New("hotupdate: manifest has no size")
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	if err != nil || !ed25519.Verify(pub, m.Payload(), sig) {
		return ErrSignature
	}
	return nil
}

// ParsePublicKey reads a base64 Ed25519 public key.
func ParsePublicKey(s string) (ed25519.PublicKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("hotupdate: bad public key")
	}
	return ed25519.PublicKey(b), nil
}

// ParsePrivateKey reads a base64 Ed25519 private key (64 bytes) or seed
// (32 bytes).
func ParsePrivateKey(s string) (ed25519.PrivateKey, error) {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, errors.New("hotupdate: bad private key")
	}
	switch len(b) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(b), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(b), nil
	}
	return nil, errors.New("hotupdate: bad private key length")
}

// Version is a parsed semantic version.
type Version struct {
	Major, Minor, Patch int
	Pre                 string
}

// ParseVersion parses MAJOR.MINOR.PATCH with an optional prerelease after
// a hyphen and build metadata after a plus sign, which is ignored; a
// leading "v" is allowed.
func ParseVersion(s string) (Version, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	var v Version
	if i := strings.IndexByte(s, '-'); i >= 0 {
		v.Pre, s = s[i+1:], s[:i]
		if v.Pre == "" {
			return Version{}, fmt.Errorf("hotupdate: bad version %q", s)
		}
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return Version{}, fmt.Errorf("hotupdate: bad version %q", s)
	}
	nums := [3]*int{&v.Major, &v.Minor, &v.Patch}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return Version{}, fmt.Errorf("hotupdate: bad version %q", s)
		}
		*nums[i] = n
	}
	return v, nil
}

// Compare returns -1, 0 or 1 as v is older than, the same as or newer
// than o. A prerelease is older than its release; prereleases compare by
// their dot-separated identifiers, numeric ones numerically.
func (v Version) Compare(o Version) int {
	for _, d := range [3]int{v.Major - o.Major, v.Minor - o.Minor, v.Patch - o.Patch} {
		if d != 0 {
			return sign(d)
		}
	}
	switch {
	case v.Pre == o.Pre:
		return 0
	case v.Pre == "":
		return 1
	case o.Pre == "":
		return -1
	}
	a, b := strings.Split(v.Pre, "."), strings.Split(o.Pre, ".")
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] == b[i] {
			continue
		}
		na, ea := strconv.Atoi(a[i])
		nb, eb := strconv.Atoi(b[i])
		switch {
		case ea == nil && eb == nil:
			return sign(na - nb)
		case ea == nil:
			return -1
		case eb == nil:
			return 1
		}
		return strings.Compare(a[i], b[i])
	}
	return sign(len(a) - len(b))
}

func (v Version) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if v.Pre != "" {
		s += "-" + v.Pre
	}
	return s
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// CompareVersions compares two version strings; unparsable ones sort
// first.
func CompareVersions(a, b string) int {
	va, ea := ParseVersion(a)
	vb, eb := ParseVersion(b)
	switch {
	case ea != nil && eb != nil:
		return strings.Compare(a, b)
	case ea != nil:
		return -1
	case eb != nil:
		return 1
	}
	return va.Compare(vb)
}
