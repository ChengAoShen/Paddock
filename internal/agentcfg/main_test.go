package agentcfg

import (
	"os"
	"testing"

	"paddock/internal/config/hometest"
)

// The tests never see the machine's own home: the programs' settings
// there are the person's (hometest).
func TestMain(m *testing.M) { os.Exit(hometest.Run(m)) }
