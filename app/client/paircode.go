package client

import "paddock/internal/pairing"

// ShortPairPrefix starts a short pairing code (pairing.ShortPrefix): the
// interface draws its upper-case rest compactly.
const ShortPairPrefix = pairing.ShortPrefix

// IsShortPairCode reports whether s is a short pairing code rather than
// the long offer link.
func IsShortPairCode(s string) bool { return pairing.IsShortOffer(s) }
