package agentcfg

import "testing"

// The capability records agree with the flags that change behaviour, and
// each names the version it was checked at.
func TestCanRecords(t *testing.T) {
	n := 0
	for _, a := range Agents {
		c := a.Can
		if c == nil {
			continue
		}
		n++
		if c.Verified == "" {
			t.Errorf("%s: no version", a.ID)
		}
		if a.NoAsk && c.Approvals {
			t.Errorf("%s: NoAsk but approvals", a.ID)
		}
		if a.NoMCP && c.TeamTools {
			t.Errorf("%s: NoMCP but team tools", a.ID)
		}
		if (a.GatewayOnly || len(a.ACP) == 0) && c.Sessions {
			t.Errorf("%s: sessions it cannot have", a.ID)
		}
	}
	if n < 10 {
		t.Errorf("only %d records", n)
	}
}
