package conversations_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The list in Chinese, wide and in a narrow column (NUI_SHOTS=dir).
func TestNarrowListShots(t *testing.T) {
	client.Language, client.EnglishRoles = "zh", false
	t.Cleanup(func() { client.Language, client.EnglishRoles = "en", true })
	for _, w := range []int{1440, 520} {
		b := nui.NewSourceBackend(client.NewMock(false), nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: "/sessions", Sync: true})
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt := ui.NewTester(a.View, w, 900)
		tt.SetScale(2)
		for range 4 {
			tt.Frame()
		}
		shotTo(t, tt, "conversations-zh-"+itoa(w)+".png")
		b.Close()
		a.Close()
	}
}

func itoa(n int) string {
	s := ""
	for ; n > 0; n /= 10 {
		s = string(rune('0'+n%10)) + s
	}
	return s
}
