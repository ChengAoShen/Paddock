package nui

import (
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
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
	if got, want := QuotaLine(a), "5 hours 62% · This week 30% · This week · Opus 100%"; got != want {
		t.Errorf("QuotaLine = %q, want %q", got, want)
	}
	if got := QuotaLine(client.Account{}); got != "" {
		t.Errorf("QuotaLine(no windows) = %q", got)
	}
	// Both forms build.
	tt := ui.NewTesterWith(func() {
		ui.Column().Style(s.Width(400)).Children(func() {
			QuotaBars(a, false)
			QuotaBars(a, true)
		})
	}, 600, 300, ui.TesterOptions{})
	tt.Frame()
}

// One standard of what is left, everywhere: 50% and up green, 25–50
// orange, under 25 red; and one name for each window.
func TestQuotaStandard(t *testing.T) {
	for left, want := range map[int]Tone{100: ToneOK, 50: ToneOK, 49: ToneWarn, 25: ToneWarn, 24: ToneError, 0: ToneError} {
		if got := QuotaLevel(left); got != want {
			t.Errorf("%d%%: %v, want %v", left, got, want)
		}
	}
	SetLang("zh")
	t.Cleanup(func() { SetLang("en") })
	for kind, want := range map[string]string{"5h": "5 小时", "week": "本周", "month": "本月", "monthly": "本月"} {
		if got := QuotaWindowName(client.QuotaWindow{Kind: kind}); got != want {
			t.Errorf("%s is %q, want %q", kind, got, want)
		}
	}
}
