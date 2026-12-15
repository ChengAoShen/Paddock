package session

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// The message sent stays shown until the conversation has it; the
// thinking line shows while the turn runs and nothing of it shows yet.
func TestSentStaysAndThinking(t *testing.T) {
	items := []client.Item{{ID: "u1", Kind: "user", Text: "hi"}, {ID: "a1", Kind: "agent", Text: "hello"}}
	m := &sentMsg{text: "next", users: userItems(items)}
	if sentArrived(items, m) {
		t.Fatal("arrived before the Hub took it")
	}
	m.delivered, m.at = true, time.Now()
	if sentArrived(items, m) {
		t.Fatal("arrived before the conversation had it")
	}
	items = append(items, client.Item{ID: "u2", Kind: "user", Text: "next", Time: time.Now()})
	if !sentArrived(items, m) {
		t.Fatal("not arrived once the conversation has it")
	}
	st := &state{}
	d := &client.SessionDetail{Busy: true, Items: items}
	if !thinkingNow(d, st) {
		t.Error("no thinking line after the person's message")
	}
	d.Items = append(d.Items, client.Item{ID: "a2", Kind: "agent", Text: "ok"})
	if thinkingNow(d, st) {
		t.Error("thinking line under a reply being written")
	}
	d.Items = append(d.Items, client.Item{ID: "t1", Kind: "tool", Tool: &client.ToolCall{Status: "completed"}})
	if !thinkingNow(d, st) {
		t.Error("no thinking line after a finished step")
	}
	d.Busy = false
	if thinkingNow(d, st) {
		t.Error("thinking line while idle")
	}
}

// A message the Hub queued shows in the queue only: not as "Sending…"
// under the conversation too.
func TestSentGoesWhenQueued(t *testing.T) {
	m := &sentMsg{text: "then this"}
	q := []client.QueuedPrompt{{ID: "q1", Text: "then this", Time: time.Now()}}
	if sentQueued(q, m) {
		t.Fatal("queued before the Hub took it")
	}
	m.delivered, m.at = true, time.Now()
	if !sentQueued(q, m) {
		t.Fatal("still sending with its line in the queue")
	}
	if sentQueued([]client.QueuedPrompt{{ID: "q0", Text: "another", Time: time.Now()}}, m) {
		t.Fatal("another queued message took it for its own")
	}
	if sentQueued([]client.QueuedPrompt{{ID: "q0", Text: "then this", Time: time.Now().Add(-time.Hour)}}, m) {
		t.Fatal("an old queued message of the same words took it for its own")
	}
}

// On a desktop the working state shows once, in the composer's row: the
// list has no "Thinking…" line under the person's message (SPEC §4).
func TestWorkingShownOnce(t *testing.T) {
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy = true
			d.Agent.Status = client.StatusRunning
			d.Items = append(d.Items, client.Item{ID: "u-last", Kind: "user", Text: "go on", Time: time.Now().Add(-time.Minute)})
		}}
	}, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	n := 0
	for _, x := range tt.Texts() {
		if strings.HasPrefix(x, "Thinking…") {
			t.Errorf("a thinking line in the list: %q", x)
		}
		if workingLine(x) {
			n++
		}
	}
	// The composer's line: its words and its label (the whole line).
	if n == 0 || n > 2 {
		t.Errorf("the working line %d times: %q", n, tt.Texts())
	}
}

// In a row of columns the composer's row has little room: the working
// line takes a shorter form that fits whole ("Working for 52 s", "52 s"),
// not the long one cut to "Working f…", the one place saying it works.
func TestWorkingLineFitsColumn(t *testing.T) {
	a, _ := newAppOn(t, func(m *sample.Mock) client.Source {
		return with{m, func(d *client.SessionDetail) {
			d.Busy = true
			d.Agent.Status = client.StatusRunning
			d.Items = append(d.Items,
				client.Item{ID: "u-last", Kind: "user", Text: "go on", Time: time.Now().Add(-52 * time.Second)},
				client.Item{ID: "t-last", Kind: "tool", Tool: &client.ToolCall{Kind: "execute", Title: "go test ./internal/auth/... -run TestPasskeyLogin", Status: "in_progress"}})
		}}
	}, "/session/a-lead", false)
	tt := ui.NewTester(a.View, 1440, 900)
	frames(tt, 3)
	nui.OpenBeside(a, "a-backend")
	frames(tt, 20)
	// Each column's line shows a short form (its label keeps the whole
	// line, " · Running go test …" and all).
	n := 0
	for _, x := range tt.Texts() {
		if workingLine(x) && !strings.Contains(x, " · ") {
			n++
		}
	}
	if n < 2 {
		t.Errorf("%d short working lines in two busy columns: %q", n, tt.Texts())
	}
}

func TestWorkFit(t *testing.T) {
	w := func(s string) float32 { return float32(len(s)) }
	forms := []string{"Working for 52 s · Running go test", "Working for 52 s", "52 s"}
	for room, want := range map[float32]string{100: forms[0], 20: forms[1], 10: forms[2], 2: forms[2]} {
		if got := workFit(forms, room, w); got != want {
			t.Errorf("room %v: %q, want %q", room, got, want)
		}
	}
}

// workingLine: x is the working line in one of its forms ("Working for
// 1 min · …", "Working for 1 min", "1 min", "52 s").
func workingLine(x string) bool {
	return strings.HasPrefix(x, "Working") || regexp.MustCompile(`^(\d+ (s|min)( \d+ s)?|\d+:\d\d(:\d\d)?)$`).MatchString(x)
}

func TestClockSpan(t *testing.T) {
	for d, want := range map[time.Duration]string{52 * time.Second: "0:52", 41*time.Minute + 5*time.Second: "41:05", time.Hour + 2*time.Minute + 3*time.Second: "1:02:03"} {
		if got := clockSpan(d); got != want {
			t.Errorf("%v: %q, want %q", d, got, want)
		}
	}
}
