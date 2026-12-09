package session

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The header says how a session reaches its models; a direct session's
// model menu offers the agent's own models, not the pool's.
func TestHeaderRouteAndDirectModels(t *testing.T) {
	a, _ := newApp(t, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("Quota pool") {
		t.Errorf("pooled session: no route in %q", tt.Texts())
	}
	if err := clickButton(tt, "Claude Code · Claude Opus 5.5"); err != nil { // the model by its button's name
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Pools") {
		t.Errorf("pooled session's model menu has no pools: %q", tt.Texts())
	}

	a, _ = newApp(t, "/session/a-review", false)
	tt = ui.NewTester(a.View, 1440, 900)
	tt.Frame()
	if !tt.HasText("Direct (OpenCode sign-in)") {
		t.Errorf("direct session: no route in %q", tt.Texts())
	}
	if err := clickButton(tt, "OpenCode · glm-5.3"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Pools") || tt.HasText("group/coding") {
		t.Errorf("direct session is offered the pool: %q", tt.Texts())
	}
}

// clickButton clicks the button named name (a text of the same words may
// come before it, as the header's line under the name).
func clickButton(tt *ui.Tester, name string) error {
	for _, x := range tt.AccessAll() {
		if x.Name == name && x.Focusable {
			tt.ClickAt(x.Bounds.X+x.Bounds.W/2, x.Bounds.Y+x.Bounds.H/2)
			return nil
		}
	}
	return fmt.Errorf("no button %q", name)
}
