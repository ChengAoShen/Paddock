//go:build !js

package pagetest

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// "Make more versions" on an agent starts that many versions of its task,
// each a fork at its start named after it; not offered on a sub-agent or
// an advisor.
func TestMoreVersions(t *testing.T) {
	nui.SetLang("en")
	a, _ := newApp(t, "/board")
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	w := a.Workspace()
	var ag client.Agent
	for _, x := range w.Agents {
		if x.ID == "a-backend" {
			ag = x
		}
	}
	if !a.CanMoreVersions(w, ag) {
		t.Fatalf("not offered on %+v", ag)
	}
	for _, x := range w.Agents {
		if (x.Role == client.RoleSubagent || x.Role == client.RoleAdvisor) && a.CanMoreVersions(w, x) {
			t.Errorf("offered on a %s", x.Role)
		}
	}
	before := len(w.Agents)
	a.MoreVersions(ag, 2)
	for range 3 {
		tt.Frame()
	}
	w = a.Workspace()
	if n := len(w.Agents); n != before+2 {
		t.Fatalf("agents %d → %d", before, n)
	}
	named := 0
	for _, x := range w.Agents {
		if strings.HasPrefix(x.Name, nui.RoleName(ag)+" · version ") {
			named++
		}
	}
	if named != 2 {
		t.Errorf("%d versions named after it", named)
	}
}
