package conversations_test

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/conversations"
)

// remoteHub is the sample workspace as a remote Hub's.
type remoteHub struct{ *client.Mock }

func (remoteHub) Kind() string { return "hub" }

// The import sheet says whose histories it lists: a remote Hub's are its
// machine's, not this computer's.
func TestImportSaysWhichMachine(t *testing.T) {
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
	for _, tc := range []struct {
		src  client.Source
		says bool
	}{{client.NewMock(false), false}, {remoteHub{client.NewMock(false)}, true}} {
		b := nui.NewSourceBackend(tc.src, nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: "/sessions?import=1", Sync: true})
		tt := ui.NewTester(a.View, 1440, 1000)
		for range 3 {
			tt.Frame()
		}
		if got := tt.HasText("Conversations found on Studio Mac"); got != tc.says {
			t.Errorf("%s: says where %v, want %v: %q", tc.src.Kind(), got, tc.says, tt.Texts())
		}
		a.Close()
		b.Close()
	}
}
