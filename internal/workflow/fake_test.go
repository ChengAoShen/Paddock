package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"paddock/internal/team"
)

// ---- fake clock ----

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	c    *fakeClock
	at   time.Time
	f    func()
	done bool
}

func newFakeClock(t time.Time) *fakeClock { return &fakeClock{now: t} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{c: c, at: c.now.Add(d), f: f}
	if d <= 0 {
		t.done = true
		go f()
		return t
	}
	c.timers = append(c.timers, t)
	return t
}

func (t *fakeTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	if t.done {
		return false
	}
	t.done = true
	return true
}

// Advance moves time forward and runs the timers that came due.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var due []*fakeTimer
	keep := c.timers[:0]
	for _, t := range c.timers {
		switch {
		case t.done:
		case !t.at.After(c.now):
			t.done = true
			due = append(due, t)
		default:
			keep = append(keep, t)
		}
	}
	c.timers = keep
	c.mu.Unlock()
	sort.Slice(due, func(i, j int) bool { return due[i].at.Before(due[j].at) })
	for _, t := range due {
		go t.f()
	}
}

// Armed counts the pending timers.
func (c *fakeClock) Armed() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if !t.done {
			n++
		}
	}
	return n
}

// ---- fake runtime ----

// fakeRT simulates agent sessions: every prompt's turn ends at once with
// the text behave returns (or waits while hold is set).
type fakeRT struct {
	mu       sync.Mutex
	n        int
	prompts  map[string][]string // session -> prompts
	parent   map[string]string
	team     map[string]string
	reports  map[string][2]string
	cost     map[string]float64
	stopped  map[string]bool
	tags     map[string]Tag
	modes    map[string]string // session -> the permission mode it started in
	asks     []Ask             // the approval queue (Asks)
	trees    int
	behave   func(session, prompt string) string
	turnCost float64
	hold     chan struct{} // when set, turns end only when it is closed
	goals    map[string]string
	goalEnd  string
	done     map[string]chan Finish
	reviews  []fakeReview
}

// fakeReview is a review asked of the fake.
type fakeReview struct {
	Session string
	Req     team.ReviewRequest
}

func (f *fakeRT) Review(ctx context.Context, session string, req team.ReviewRequest) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.team[session]; !ok {
		return fmt.Errorf("no session %s", session)
	}
	f.reviews = append(f.reviews, fakeReview{session, req})
	return nil
}

func (f *fakeRT) reviewsAsked() []fakeReview {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.reviews)
}

func newFakeRT() *fakeRT {
	return &fakeRT{prompts: map[string][]string{}, parent: map[string]string{}, team: map[string]string{}, reports: map[string][2]string{},
		cost: map[string]float64{}, stopped: map[string]bool{}, tags: map[string]Tag{}, modes: map[string]string{}}
}

func (f *fakeRT) newSession(team, parent, prompt, mode string) string {
	f.n++
	id := fmt.Sprintf("s%d", f.n)
	f.team[id], f.parent[id], f.modes[id] = team, parent, mode
	if prompt != "" {
		f.prompts[id] = append(f.prompts[id], prompt)
		f.cost[id] += f.turnCost
	}
	return id
}

func (f *fakeRT) NewTree(ctx context.Context, s TreeSpec) (Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trees++
	team := fmt.Sprintf("t%d", f.trees)
	return Node{Session: f.newSession(team, "", s.Goal, s.Lead.Mode), Team: team}, nil
}

func (f *fakeRT) Continue(ctx context.Context, from string, s NodeSpec) (Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Node{Session: f.newSession(f.team[from], from, s.Prompt, s.Mode), Team: f.team[from]}, nil
}

func (f *fakeRT) Attach(ctx context.Context, team, parent, dir string, s NodeSpec) (Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Node{Session: f.newSession(team, parent, "", s.Mode), Team: team}, nil
}

func (f *fakeRT) Delegate(ctx context.Context, from string, s NodeSpec) (Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return Node{Session: f.newSession(f.team[from], from, s.Prompt, s.Mode), Team: f.team[from]}, nil
}

func (f *fakeRT) Prompt(ctx context.Context, session, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.prompts[session] = append(f.prompts[session], text)
	f.cost[session] += f.turnCost
	f.stopped[session] = false
	return nil
}

func (f *fakeRT) WaitTurn(ctx context.Context, session, marker string) (Turn, error) {
	f.mu.Lock()
	hold := f.hold
	var prompt string
	for _, p := range f.prompts[session] {
		if strings.Contains(p, marker) {
			prompt = p
		}
	}
	f.mu.Unlock()
	if prompt == "" {
		return Turn{}, fmt.Errorf("no prompt with %q in %s", marker, session)
	}
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return Turn{}, ctx.Err()
		}
	}
	text := "ok"
	if f.behave != nil {
		text = f.behave(session, prompt)
	}
	return Turn{Text: text, StopReason: "end_turn"}, nil
}

func (f *fakeRT) WaitTeam(ctx context.Context, team string) (string, error) {
	f.mu.Lock()
	hold := f.hold
	f.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	return "done", nil
}

func (f *fakeRT) Report(session string) (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := f.reports[session]
	return r[0], r[1]
}

func (f *fakeRT) ClearReport(session string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.reports, session)
}

func (f *fakeRT) Cost(sessions []string) float64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	c := 0.0
	for _, s := range sessions {
		c += f.cost[s]
	}
	return c
}

func (f *fakeRT) Dir(session string) string { return "" }

func (f *fakeRT) Cancel(ctx context.Context, session string) {}

func (f *fakeRT) Stop(ctx context.Context, session string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stopped[session] = true
}

func (f *fakeRT) Asks(team string, sessions []string) []Ask {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Ask
	for _, a := range f.asks {
		if team != "" && f.team[a.Session] == team || slices.Contains(sessions, a.Session) {
			out = append(out, a)
		}
	}
	return out
}

func (f *fakeRT) setAsks(a ...Ask) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asks = a
}

func (f *fakeRT) Tag(team string, tag Tag, lead string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tags[team] = tag
}

func (f *fakeRT) Place(session string) (string, string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.team[session]; !ok {
		return "", ""
	}
	return session, f.team[session]
}

func (f *fakeRT) SetGoal(ctx context.Context, session, objective string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.goals == nil {
		f.goals = map[string]string{}
	}
	f.goals[session] = objective
	return nil
}

// WaitGoal ends the goal as goalEnd says (default done), once hold is
// closed when set.
func (f *fakeRT) WaitGoal(ctx context.Context, session string) (string, string, error) {
	f.mu.Lock()
	hold, end := f.hold, f.goalEnd
	f.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-ctx.Done():
			return "", "", ctx.Err()
		}
	}
	return firstNonEmpty(end, "done"), "met", nil
}

// Finishes hands out the place's channel: a test sends on it with
// finish.
func (f *fakeRT) Finishes(ctx context.Context, place string) <-chan Finish {
	f.mu.Lock()
	if f.done == nil {
		f.done = map[string]chan Finish{}
	}
	in := make(chan Finish)
	f.done[place] = in
	f.mu.Unlock()
	out := make(chan Finish)
	go func() {
		defer close(out)
		for {
			select {
			case x := <-in:
				select {
				case out <- x:
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}

// finish says the place finished its work (once a rule watches it).
func (f *fakeRT) finish(t *testing.T, place string, x Finish) {
	t.Helper()
	var ch chan Finish
	waitUntil(t, "a rule watching "+place, 2*time.Second, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		ch = f.done[place]
		return ch != nil
	})
	select {
	case ch <- x:
	case <-time.After(2 * time.Second):
		t.Fatal("nobody took the finish")
	}
}

func (f *fakeRT) goalOf(s string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.goals[s]
}

// ---- helpers ----

func waitUntil(t *testing.T, what string, d time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func runStatus(t *testing.T, e *Engine, id string) *Run {
	t.Helper()
	r, err := e.Run(id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func waitStatus(t *testing.T, e *Engine, id string, status string, d time.Duration) *Run {
	t.Helper()
	var r *Run
	deadline := time.Now().Add(d)
	for {
		r = runStatus(t, e, id)
		if r.Status == status {
			return r
		}
		if time.Now().After(deadline) {
			r.Def = Definition{}
			b, _ := json.MarshalIndent(r, "", "  ")
			t.Fatalf("timed out waiting for run %s to be %s:\n%s", id, status, b)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// goroutineBaseline returns a check that the goroutine count came back
// to what it was (give or take a few that belong to the test runtime).
func goroutineBaseline(t *testing.T) func() {
	t.Helper()
	base := runtime.NumGoroutine()
	return func() {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			n := runtime.NumGoroutine()
			if n <= base {
				return
			}
			if time.Now().After(deadline) {
				buf := make([]byte, 1<<20)
				buf = buf[:runtime.Stack(buf, true)]
				t.Fatalf("goroutines leaked: %d now, %d before\n%s", n, base, buf)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func openTest(t *testing.T, rt Runtime, c Clock) *Engine {
	t.Helper()
	e, err := Open(Options{Home: t.TempDir(), Runtime: rt, Clock: c, GitHub: noGitHub{}})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

type noGitHub struct{}

func (noGitHub) Get(ctx context.Context, path, etag string) (GHResponse, error) {
	return GHResponse{}, fmt.Errorf("no GitHub in tests")
}

func (f *fakeRT) tagOf(team string) Tag {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tags[team]
}

func (f *fakeRT) parentOf(s string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.parent[s]
}

func (f *fakeRT) isStopped(s string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopped[s]
}

func (f *fakeRT) modeOf(s string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.modes[s]
}

func (f *fakeRT) promptsOf(s string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.prompts[s]...)
}
