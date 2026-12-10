package session

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// longConv is a-backend with a long history before what the mock has:
// turns of a message, tool runs, a thought and a Markdown answer.
type longConv struct {
	*client.Mock
	history []client.Item
}

func (s longConv) Session(ctx context.Context, id string) (*client.SessionDetail, error) {
	d, err := s.Mock.Session(ctx, id)
	if err != nil || id != "a-backend" {
		return d, err
	}
	d.Items = append(append([]client.Item(nil), s.history...), d.Items...)
	return d, nil
}

func longHistory(turns int) []client.Item {
	start := time.Now().Add(-time.Duration(turns) * time.Hour)
	var items []client.Item
	for n := range turns {
		at := start.Add(time.Duration(n) * time.Hour)
		items = append(items, client.Item{ID: fmt.Sprintf("u%d", n), Kind: "user", Time: at, Text: fmt.Sprintf("Turn %d: tidy the auth module and run the tests.", n)})
		for k := range 8 {
			id := fmt.Sprintf("c%d-%d", n, k)
			kind, title := "execute", fmt.Sprintf("go test ./internal/auth/... -run Test%d", k)
			if k%2 == 1 {
				kind, title = "read", fmt.Sprintf("Read internal/auth/file%d.go", k)
			}
			items = append(items, client.Item{ID: "t-" + id, Kind: "tool", Time: at.Add(time.Duration(k) * time.Second), Duration: 1,
				Tool: &client.ToolCall{ID: id, Title: title, Kind: kind, Status: "completed"}})
		}
		items = append(items, client.Item{ID: fmt.Sprintf("th%d", n), Kind: "thought", Time: at.Add(9 * time.Second), Duration: 2, Text: "Checking the token refresh path."})
		var md strings.Builder
		fmt.Fprintf(&md, "## Turn %d done\n\nI changed **three** files:\n\n", n)
		for k := range 4 {
			fmt.Fprintf(&md, "- `internal/auth/file%d.go`: the refresh now waits for the lock, see [docs](https://example.com/%d)\n", k, k)
		}
		md.WriteString("\n```go\nfunc refresh(ctx context.Context) error {\n\tmu.Lock()\n\tdefer mu.Unlock()\n\treturn nil\n}\n```\n\nAll tests pass.\n")
		items = append(items, client.Item{ID: fmt.Sprintf("a%d", n), Kind: "agent", Time: at.Add(10 * time.Second), Text: md.String()})
	}
	return items
}

func longConvApp(tb testing.TB, turns int) (*nui.App, *client.Mock, *ui.Tester) {
	a, m, tt, _ := longConvAppCounting(tb, turns)
	return a, m, tt
}

// longConvAppCounting is longConvApp with the count of the view's builds.
func longConvAppCounting(tb testing.TB, turns int) (*nui.App, *client.Mock, *ui.Tester, *int) {
	nui.SetLang("en")
	client.SetLanguage("en", true)
	nui.SyncReads = true
	states = map[string]*state{}
	side = false
	m := client.NewMock(false)
	m.SetTurnTime(time.Hour)
	b := nui.NewSourceBackend(longConv{Mock: m, history: longHistory(turns)}, nui.Platform{Sample: true, ShellVersion: "test"})
	a := nui.New(b, nui.Options{Start: "/session/a-backend", Sync: true})
	tb.Cleanup(func() { a.Close(); b.Close(); nui.SyncReads = false })
	a.SaveSettings(func(s *nui.Settings) { s.TurnsOpen = false })
	builds := new(int)
	tt := ui.NewTester(func(c *ui.Context) { *builds++; a.View(c) }, 1440, 900)
	for range 5 {
		tt.Advance(30 * time.Millisecond)
		tt.Frame()
	}
	toEnd(tt)
	if err := tt.Click("Send a message"); err != nil {
		tb.Fatal(err)
	}
	tt.Frame()
	tt.Advance(3 * time.Second)
	return a, m, tt, builds
}

// BenchmarkComposerKeystroke is one key typed in the composer of a long
// conversation and the frames it asks for; build-ns is what one build of
// the view costs (a window builds once a key, the Tester more while
// something moves).
// go test ./nui/pages/session -run '^$' -bench Composer -benchmem
func BenchmarkComposerKeystroke(b *testing.B) {
	for _, turns := range []int{20, 200} {
		b.Run(fmt.Sprint("turns=", turns), func(b *testing.B) {
			_, _, tt, builds := longConvAppCounting(b, turns)
			b.ReportAllocs()
			*builds = 0
			b.ResetTimer()
			for i := range b.N {
				if i%200 == 199 { // keep the draft short
					tt.Key(ui.Cmd, ui.KeyA)
					tt.Key(0, ui.KeyBackspace)
				}
				tt.Type("a")
				tt.Advance(16 * time.Millisecond)
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(max(*builds, 1)), "build-ns")
			b.ReportMetric(float64(*builds)/float64(b.N), "builds/op")
		})
	}
}

// BenchmarkComposerSend is a message typed and sent (Enter) in a long
// conversation, and the frames until it shows.
func BenchmarkComposerSend(b *testing.B) {
	_, _, tt, builds := longConvAppCounting(b, 200)
	b.ReportAllocs()
	*builds = 0
	b.ResetTimer()
	for range b.N {
		tt.Type("go on")
		tt.Key(0, ui.KeyEnter)
		tt.Advance(100 * time.Millisecond)
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(max(*builds, 1)), "build-ns")
	b.ReportMetric(float64(*builds)/float64(b.N), "builds/op")
}

// The benchmark's conversation shows, and a key types into its composer.
func TestLongConvTypes(t *testing.T) {
	_, _, tt := longConvApp(t, 50)
	tt.Type("hello")
	tt.Frame()
	if st := states["a-backend"]; st == nil || st.comp.text != "hello" {
		t.Fatalf("the draft is not typed: %+v", st)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	tt.Frame()
	if !tt.HasText("hello") {
		t.Fatalf("the sent message does not show: %q", tt.Texts())
	}
}

// While the agent works, a second of the conversation with nothing typed
// builds the view about once (its clock), not at each of the display's
// refreshes: the working dots move as drawings.
func TestWorkingIdleBuilds(t *testing.T) {
	a, m, _ := longConvApp(t, 20)
	if err := m.Prompt(t.Context(), "a-backend", client.PromptInput{Text: "first thing"}); err != nil {
		t.Fatal(err)
	}
	a.Reload("session:a-backend")
	n := 0
	tt := ui.NewTester(func(c *ui.Context) { n++; a.View(c) }, 1440, 900)
	for range 5 {
		tt.Advance(30 * time.Millisecond)
		tt.Frame()
	}
	if !tt.HasText(nui.T("Thinking…")) && !strings.Contains(strings.Join(tt.Texts(), "|"), "Working") {
		t.Logf("texts: %q", tt.Texts())
	}
	tt.Advance(3 * time.Second) // what came in glides into place
	n = 0
	tt.Advance(time.Second)
	t.Logf("builds in an idle second while working: %d", n)
	if n > 5 {
		t.Errorf("%d builds in a second with nothing changing", n)
	}
}
