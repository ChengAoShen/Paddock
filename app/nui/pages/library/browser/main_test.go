package browser_test

import (
	"os"
	"testing"

	"paddock/app/nui"
	"paddock/internal/config/hometest"
)

// The real-browser tests launch Chrome, whose arguments read the proxy
// setting from Paddock's home: hometest's, never the person's.
func TestMain(m *testing.M) {
	nui.SyncReads = true
	os.Exit(hometest.Run(m))
}
