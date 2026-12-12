package nui

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// QuotaBars' one-line form says what is left of every window, and a
// window past its reset counts as full again.
func TestQuotaLine(t *testing.T) {
	SetLang("en")
	t.Cleanup(func() { SetLang("en") })
	a := client.Account{Windows: []client.QuotaWindow{
		{Kind: "5h", UsedPercent: 38, ResetAt: time.Now().Add(time.Hour)},
		{Kind: "week", UsedPercent: 70},
		{Kind: "week", Scope: "Opus", UsedPercent: 90, ResetAt: time.Now().Add(-time.Minute)},
	}}
	if got, want := QuotaLine(a), "5h 62% · Week 30% · Week · Opus 100%"; got != want {
		t.Errorf("QuotaLine = %q, want %q", got, want)
	}
	if got := QuotaLine(client.Account{}); got != "" {
		t.Errorf("QuotaLine(no windows) = %q", got)
	}
	// Both forms build.
	tt := ui.NewTesterWith(func(c *ui.Context) {
		ui.Column(c).Width(400).Children(func() {
			QuotaBars(c.Key("full"), a, false)
			QuotaBars(c.Key("compact"), a, true)
		})
	}, 600, 300, ui.TesterOptions{})
	tt.Frame()
}
