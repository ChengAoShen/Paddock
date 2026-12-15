package agentd

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
	"paddock/internal/agentcfg"
)

// compactEnv is the fake agent that lists a compact command.
var compactEnv = map[string]string{acptest.CommandsEnv: "review,compact"}

// compactSession starts a session of agent (a copy of the fake under that
// id) whose defaults ask for compaction as c says, and waits until the
// agent has listed its commands.
func compactSession(t *testing.T, env map[string]string, agent string, c *agentcfg.Compact) (*Manager, *Session, <-chan Event) {
	t.Helper()
	m := fakeWith(t, env)
	if agent != "fake" {
		a, _ := m.reg.Get("fake")
		a.ID = agent
		m.reg.Add(a)
	}
	if _, err := m.SetDefault(agent, agentcfg.Default{Settings: agentcfg.Settings{Compact: c}}); err != nil {
		t.Fatal(err)
	}
	// a real program's id (goose) is not wired here: its session is direct
	meta, ch := create(t, m, CreateRequest{Agent: agent, Dir: t.TempDir(), Direct: agent != "fake"})
	nextEvent(t, ch, isKind(EventReady))
	s := m.get(meta.ID)
	if env[acptest.CommandsEnv] != "" {
		// cmdsSeen is set after the compact command is noted (or not).
		for i := 0; i < 300; i++ {
			s.mu.Lock()
			seen := s.cmdsSeen
			s.mu.Unlock()
			if seen {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	return m, s, ch
}

// run sends prompts one after another, each to the end of its turn, and
// returns everything seen up to the session being idle after the last
// one with nothing left to do: a compaction runs between a turn's end and
// the next, so a closing probe prompt marks that there is no more.
func run(t *testing.T, m *Manager, s *Session, ch <-chan Event, prompts ...string) []Event {
	t.Helper()
	id := s.Meta().ID
	var seen []Event
	for _, p := range append(prompts, "probe") {
		if err := m.Prompt(context.Background(), id, PromptRequest{Text: p}); err != nil {
			t.Fatal(err)
		}
		nextEvent(t, ch, func(e Event) bool {
			seen = append(seen, e)
			return e.Kind == EventPrompt && strings.Contains(string(e.Data), `"`+p+`"`)
		})
		nextEvent(t, ch, func(e Event) bool {
			seen = append(seen, e)
			return e.Kind == EventTurnEnd
		})
	}
	return seen
}

// marks is what the events say of the compaction: the notices (start,
// end, failed) and the agent's messages, in order.
func marks(events []Event) []string {
	var out []string
	for _, e := range events {
		switch e.Kind {
		case EventNotice:
			var n struct {
				Compact string `json:"compact"`
			}
			_ = json.Unmarshal(e.Data, &n)
			if n.Compact != "" {
				out = append(out, "notice:"+n.Compact)
			}
		case EventPrompt:
			var p PromptRecord
			_ = json.Unmarshal(e.Data, &p)
			out = append(out, "prompt:"+p.Text)
		case EventUpdate:
			var n acp.SessionNotification
			_ = json.Unmarshal(e.Data, &n)
			if n.Update.Kind == acp.UpdateAgentMessage && n.Update.Content != nil && n.Update.Content.Text == "compacted" {
				out = append(out, "compacted")
			}
		}
	}
	return out
}

func count(list []string, want string) int {
	n := 0
	for _, s := range list {
		if s == want {
			n++
		}
	}
	return n
}

// A turn that ends at the threshold is followed by the agent's compact
// command, before the prompt that waited, and it is not a prompt of the
// user's.
func TestAutoCompactBeforeNextPrompt(t *testing.T) {
	m, s, ch := compactSession(t, compactEnv, "fake", &agentcfg.Compact{At: .8})
	if ac := s.Meta().AutoCompact; ac == nil || ac.Command != "compact" || ac.At != .8 {
		t.Fatalf("meta.AutoCompact = %+v", ac)
	}
	if err := m.Prompt(context.Background(), s.Meta().ID, PromptRequest{Text: "usage 90 100"}); err != nil {
		t.Fatal(err)
	}
	// This one waits behind the first turn (or just after it).
	if err := m.Prompt(context.Background(), s.Meta().ID, PromptRequest{Text: "next"}); err != nil {
		t.Fatal(err)
	}
	var seen []Event
	nextEvent(t, ch, func(e Event) bool {
		seen = append(seen, e)
		return e.Kind == EventPrompt && strings.Contains(string(e.Data), `"next"`)
	})
	got := strings.Join(marks(seen), ",")
	want := "prompt:usage 90 100,notice:start,compacted,notice:end,prompt:next"
	if got != want {
		t.Fatalf("events = %s, want %s", got, want)
	}
	for _, e := range seen {
		if e.Kind == EventNotice && strings.Contains(string(e.Data), `"start"`) && !strings.Contains(string(e.Data), "Compacting at 90% of the context") {
			t.Errorf("start notice = %s", e.Data)
		}
	}
	// The agent's compact command is kept for the defaults editor.
	for i := 0; ; i++ {
		if r, ok := m.Reported("fake", ""); ok && r.Compact == "compact" {
			break
		}
		if i > 300 {
			t.Fatal("reported.json lacks the compact command")
		}
		time.Sleep(10 * time.Millisecond)
	}
	ags := m.Agents()
	for _, a := range ags {
		if a.ID == "fake" && (a.Tunable.Compact != "percent" || a.Tunable.CompactVia != "compact" || !a.Tunable.CompactToggle) {
			t.Errorf("tunable = %+v", a.Tunable)
		}
		if a.ID == "claude" && a.Tunable.CompactVia != "" {
			t.Errorf("claude's threshold is native: %+v", a.Tunable)
		}
	}
}

func TestAutoCompactTokenThreshold(t *testing.T) {
	m, s, ch := compactSession(t, compactEnv, "fake", &agentcfg.Compact{Tokens: 5000})
	got := marks(run(t, m, s, ch, "usage 6000 100000"))
	if count(got, "compacted") != 1 {
		t.Fatalf("events = %v", got)
	}
}

// No compaction: below the threshold, a program with a threshold of its
// own (left to it), an agent with no compact command, or turned off.
func TestAutoCompactNothing(t *testing.T) {
	off := false
	for _, tc := range []struct {
		name, agent, usage string
		env                map[string]string
		c                  agentcfg.Compact
	}{
		{"below the threshold", "fake", "usage 79 100", compactEnv, agentcfg.Compact{At: .8}},
		{"native program", "goose", "usage 95 100", compactEnv, agentcfg.Compact{At: .8}},
		{"no command", "fake", "usage 95 100", map[string]string{acptest.CommandsEnv: "review"}, agentcfg.Compact{At: .8}},
		{"off", "fake", "usage 95 100", compactEnv, agentcfg.Compact{Auto: &off, At: .8}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, s, ch := compactSession(t, tc.env, tc.agent, &tc.c)
			if tc.name != "below the threshold" && s.Meta().AutoCompact != nil {
				t.Errorf("shown as Paddock-side and active: %+v", s.Meta().AutoCompact)
			}
			got := marks(run(t, m, s, ch, tc.usage))
			if count(got, "compacted") != 0 || count(got, "notice:start") != 0 {
				t.Fatalf("compacted: %v", got)
			}
			if r, _ := m.Reported("fake", ""); tc.name == "no command" && r.Compact != "" {
				t.Errorf("compact kept as %q", r.Compact)
			}
		})
	}
}

// A compaction that frees nothing is told once, and is not tried again
// until the use has changed.
func TestAutoCompactDoesNotLoop(t *testing.T) {
	env := map[string]string{acptest.CommandsEnv: "compact", acptest.CompactStuckEnv: "1"}
	m, s, ch := compactSession(t, env, "fake", &agentcfg.Compact{At: .8})
	got := marks(run(t, m, s, ch, "usage 90 100", "usage 90 100", "usage 91 100"))
	if count(got, "compacted") != 1 || count(got, "notice:failed") != 1 {
		t.Fatalf("events = %v", got)
	}
	// Once the use falls and rises again it may try again.
	got = marks(run(t, m, s, ch, "usage 40 100", "usage 95 100"))
	if count(got, "compacted") != 1 || count(got, "notice:failed") != 1 {
		t.Fatalf("after the use changed: %v", got)
	}
}

// A compaction that did free context is not a failure, and a later turn
// above the threshold compacts again.
func TestAutoCompactAgain(t *testing.T) {
	m, s, ch := compactSession(t, compactEnv, "fake", &agentcfg.Compact{At: .8})
	got := marks(run(t, m, s, ch, "usage 90 100", "usage 92 100"))
	if count(got, "compacted") != 2 || count(got, "notice:failed") != 0 {
		t.Fatalf("events = %v", got)
	}
}

// With a permission request or question waiting it does not run; it does
// once that is answered.
func TestAutoCompactWaitsForPending(t *testing.T) {
	m, s, ch := compactSession(t, compactEnv, "fake", &agentcfg.Compact{At: .8})
	s.mu.Lock()
	s.pending, s.compactCheck, s.ctxUsed, s.ctxSize = 1, true, 90, 100
	s.mu.Unlock()
	s.autoCompact()
	s.mu.Lock()
	still, running := s.compactCheck, s.compacting
	s.pending = 0
	s.mu.Unlock()
	if !still || running {
		t.Fatalf("with a request pending: check kept = %v, compacting = %v", still, running)
	}
	var seen []Event
	s.poke()
	nextEvent(t, ch, func(e Event) bool {
		seen = append(seen, e)
		return e.Kind == EventNotice && strings.Contains(string(e.Data), `"end"`)
	})
	if got := marks(seen); count(got, "compacted") != 1 {
		t.Fatalf("events = %v", got)
	}
	_ = m
}
