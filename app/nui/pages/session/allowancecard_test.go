package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The waiting card says it once: who rests until when, and Stop waiting
// in the same row; "out of allowance" is the conversation's line above
// it, and that Paddock goes on by itself is the card's tooltip.
func TestAllowanceCardOnce(t *testing.T) {
	now := time.Now()
	until := now.Add(5 * time.Minute)
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy, d.Items = false, allowanceItems(now, true)[:4]
			d.Items[3].Note.Detail = until.Format(time.RFC3339)
			d.Allowance = &client.AllowanceWait{Until: until, Resting: []client.AllowanceRest{{Provider: "codex", Account: "dev@example.com", Why: "used_up", Until: until}}}
		}}
	}, "/session/a-docs", false)
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	n := 0
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Out of allowance") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("out of allowance said %d times: %q", n, tt.Texts())
	}
	if !tt.HasText("dev@example.com · used up · until "+allowanceClock(until)) || !tt.HasText("Stop waiting") {
		t.Errorf("no resting account or Stop waiting: %q", tt.Texts())
	}
	if tt.HasText("Paddock continues this conversation by itself then.") {
		t.Error("the card still says what its tooltip says")
	}
	rest, _ := tt.Find("dev@example.com · used up · until " + allowanceClock(until))
	stop, _ := tt.Find("Stop waiting")
	if d := (rest.Y + rest.H/2) - (stop.Y + stop.H/2); d > 2 || d < -2 {
		t.Errorf("Stop waiting is not on the account's row: %v, %v", rest, stop)
	}
	if dir := os.Getenv("NUI_SHOTS"); dir != "" {
		nuitest.SavePNG(t, filepath.Join(dir, "allowance-card.png"), tt.Image())
	}
	_ = nui.T
}
