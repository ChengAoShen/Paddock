package conversations_test

import (
	"context"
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
	client.SetLanguage("en", true)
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

// noHistories is a machine whose agents have no conversations of their own.
type noHistories struct{ *client.Mock }

func (noHistories) Importable(context.Context) ([]client.ImportCandidate, error) { return nil, nil }

// After setting up this machine the sheet opens by itself only to offer
// something: with nothing found it closes (a new person met an empty
// "Nothing new to import" first); opened by hand it says so.
func TestImportAfterSetUpQuietWhenEmpty(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	for _, tc := range []struct {
		start string
		shown bool
	}{{"/sessions?import=first", false}, {"/sessions?import=1", true}} {
		b := nui.NewSourceBackend(noHistories{client.NewMock(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
		a := nui.New(b, nui.Options{Start: tc.start, Sync: true})
		tt := ui.NewTester(a.View, 1440, 1000)
		for range 4 {
			tt.Frame()
		}
		if got := tt.HasText("Nothing new to import"); got != tc.shown {
			t.Errorf("%s: empty sheet shown %v, want %v", tc.start, got, tc.shown)
		}
		a.Close()
		b.Close()
	}
}
