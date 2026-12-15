package conversations_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	_ "paddock/app/nui/pages/conversations"
)

// remoteHub is the sample workspace as a remote Hub's.
type remoteHub struct{ *sample.Mock }

func (remoteHub) Kind() string { return "hub" }

// The import sheet says whose histories it lists: a remote Hub's are its
// machine's, not this computer's.
func TestImportSaysWhichMachine(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	for _, tc := range []struct {
		src  client.Source
		says bool
	}{{sample.New(false), false}, {remoteHub{sample.New(false)}, true}} {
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
type noHistories struct{ *sample.Mock }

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
		b := nui.NewSourceBackend(noHistories{sample.New(false)}, nui.Platform{Sample: true, ShellVersion: "test"})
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

// manyHistories is a machine with 120 conversations to import, whose
// import stops in the third batch.
type manyHistories struct {
	*sample.Mock
	batches int
}

func (m *manyHistories) Importable(context.Context) ([]client.ImportCandidate, error) {
	out := make([]client.ImportCandidate, 120)
	for i := range out {
		out[i] = client.ImportCandidate{ID: fmt.Sprintf("claude:%03d", i), Program: "claude", ProgramName: "Claude Code", Icon: "claude",
			Path: fmt.Sprintf("/h/%03d.jsonl", i), Dir: "/work/p", Title: fmt.Sprintf("Question number %03d", i), Size: 2048, Updated: time.Now()}
	}
	return out, nil
}

func (m *manyHistories) ImportBatched(ctx context.Context, ids []string, progress client.ImportProgress) ([]string, error) {
	var got []string
	for i := 0; i < len(ids); i += client.ImportBatchSize {
		m.batches++
		if m.batches == 3 {
			return got, &client.ImportStopped{Done: len(got), Total: len(ids), Imported: len(got), Err: errors.New("Client.Timeout exceeded")}
		}
		for _, id := range ids[i:min(i+client.ImportBatchSize, len(ids))] {
			got = append(got, "s-"+id)
		}
		progress(len(got), len(ids))
	}
	return got, nil
}

// An import of 120 that stops after 20 says so at the top of the dialog,
// above the long list, with how far it got; the 20 stay imported.
func TestImportStoppedHalfwayShowsAtTop(t *testing.T) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	src := &manyHistories{Mock: sample.New(false)}
	b := nui.NewSourceBackend(src, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/sessions?import=1", Sync: true})
	defer a.Close()
	defer b.Close()
	tt := ui.NewTester(a.View, 1440, 1000)
	for range 4 {
		tt.Frame()
	}
	if err := tt.Click("Select all"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Import 120"); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		tt.Frame()
	}
	const stopped = "Imported 20 of 120 before it stopped"
	var line string
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, stopped) {
			line = s
		}
	}
	if line == "" {
		t.Fatal("no 'stopped' line")
	}
	top, _ := tt.Find(line)
	first, ok := tt.Find("Question number 000")
	if !ok || top.Y >= first.Y {
		t.Errorf("the message (y=%v) is not above the list (first row y=%v, found %v)", top.Y, first.Y, ok)
	}
	cause, ok := tt.Find("It took too long to answer. Check the network and try again.")
	if !ok || cause.Y >= first.Y {
		t.Errorf("the cause is not shown above the list (y=%v, found %v)", cause.Y, ok)
	}
	// What the two batches imported stays imported: the page tells so.
	if !tt.HasText("Imported 20 conversations.") {
		t.Error("the 20 imported are not kept")
	}
}
