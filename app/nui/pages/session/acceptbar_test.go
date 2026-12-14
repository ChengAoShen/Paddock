package session

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// A member of a task waiting for acceptance shows the bar over its
// composer; 通过 accepts the task and the bar goes.
func TestAcceptBar(t *testing.T) {
	a, m := newApp(t, "/board", false)
	w, err := m.Workspace(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	lead := ""
	for _, task := range w.Tasks {
		if s := client.BoardSummary(w, task, time.Now()); s.Phase == client.PhaseAccept && s.Lead != "" {
			lead = s.Lead
			break
		}
	}
	if lead == "" {
		t.Skip("no task waiting for acceptance in the sample")
	}
	a.Router.Push("/session/" + lead)
	tt := ui.NewTester(a.View, 1440, 900)
	for range 4 {
		tt.Frame()
	}
	if !tt.HasText("Waiting for your acceptance") && !hasPrefixText(tt, "Waiting for your acceptance") {
		t.Fatalf("no accept bar: %q", tt.Texts())
	}
	if err := tt.Click("Pass"); err != nil {
		t.Fatal(err)
	}
	for range 6 {
		tt.Frame()
	}
	if hasPrefixText(tt, "Waiting for your acceptance") {
		t.Errorf("the bar stays after Pass")
	}
}

func hasPrefixText(tt *ui.Tester, p string) bool {
	for _, s := range tt.Texts() {
		if len(s) >= len(p) && s[:len(p)] == p {
			return true
		}
	}
	return false
}
