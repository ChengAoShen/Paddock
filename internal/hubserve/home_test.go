package hubserve

import (
	"testing"

	"paddock/internal/team/teamtest"
)

// The test binary is also the fake agent and the `paddock` MCP server
// (teamtest), for the Needs-You tests on a real team layer.
func TestMain(m *testing.M) { teamtest.Main(m, nil) }
