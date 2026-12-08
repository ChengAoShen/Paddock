//go:build paddock_testkey

package selfupdate

import "os"

// Test builds only (go build -tags paddock_testkey): a real check of the
// CLI's self-update runs a release server of its own, signed with a key of
// its own. Release builds never have this tag, so neither variable means
// anything to them.
//
//	PADDOCK_UPDATE_TEST_KEY       the public key SHA256SUMS is checked with
//	PADDOCK_UPDATE_TEST_RELEASES  where releases are fetched from
func init() {
	TestBuild = true
	if k := os.Getenv("PADDOCK_UPDATE_TEST_KEY"); k != "" {
		publicKey = k
	}
	testReleases = os.Getenv("PADDOCK_UPDATE_TEST_RELEASES")
}
