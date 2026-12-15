package sample

import (
	"context"
	"fmt"
	"strings"
	"time"

	"paddock/app/client"
)

// SoakOptions configure NewSoak.
type SoakOptions struct {
	// Agents is how many agents stream at once.
	Agents int
	// Rate is events per second per agent. One is the pace the soak test
	// calls normal (docs/archive/CONCEPTS-愿景-2026-11.md §13.5: 20 agents streaming for 2 hours);
	// 4 makes 30 minutes carry 2 hours of stream.
	Rate float64
	// For stops the stream after this long (0: never), so the harness can
	// measure the app idle afterwards.
	For time.Duration
}

// Soak is the sample workspace with Agents more agents that stream
// without pause: message and thought chunks, tool calls, new turns. Each
// session keeps the in-memory window (window.go), as Live does, so what
// the app holds stays bounded however long it runs. It is for the soak
// test (app/soak) and is selected with PADDOCK_SOAK.
type Soak struct {
	*Mock
	opt     SoakOptions
	ids     []string
	dropped map[string]int // items the window let go, by session
	seq     map[string]int // items made, by session
	// Events counts what was streamed, for tests.
	events int
}

// NewSoak makes the soak source and starts its stream.
func NewSoak(o SoakOptions) *Soak {
	if o.Agents <= 0 {
		o.Agents = 20
	}
	if o.Rate <= 0 {
		o.Rate = 1
	}
	s := &Soak{Mock: New(true), opt: o, dropped: map[string]int{}, seq: map[string]int{}}
	s.seed()
	go s.run()
	return s
}

var soakPrograms = []struct{ id, name, icon, model string }{
	{"claude", "Claude Code", "claudecode", "claude-sonnet-5-5"},
	{"codex", "Codex", "codex", "gpt-6.2-sol"},
	{"antigravity", "Antigravity CLI", "antigravity", "gemini-3.1-pro"},
	{"opencode", "OpenCode", "opencode", "glm-5.3"},
}

func (s *Soak) seed() {
	m := s.Mock
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now().UTC().Truncate(time.Second)
	m.st.ws.Projects = append(m.st.ws.Projects, client.Project{ID: "soak", Name: "soak", Path: "~/Projects/soak", Branch: "main"})
	for i := range s.opt.Agents {
		p := soakPrograms[i%len(soakPrograms)]
		tid, aid := fmt.Sprintf("t-soak%d", i+1), fmt.Sprintf("a-soak%d", i+1)
		t := client.Task{ID: tid, ProjectID: "soak", Title: fmt.Sprintf("Soak stream %d", i+1), Status: client.StatusRunning, Branch: fmt.Sprintf("paddock/soak-%d", i+1),
			Template: "solo", Lead: aid, Progress: 0.5, Created: now, Updated: now}
		a := client.Agent{ID: aid, TaskID: tid, Name: "Lead", Role: client.RoleLead, Program: p.id, ProgramName: p.name, Icon: p.icon, Model: p.model, ModelIcon: client.IconFor(p.model),
			Device: "Studio Mac", Status: client.StatusRunning, Activity: "Streaming", Branch: t.Branch, Started: now, Updated: now}
		m.st.ws.Tasks = append(m.st.ws.Tasks, t)
		m.st.ws.Agents = append(m.st.ws.Agents, a)
		m.st.sessions[aid] = &client.SessionDetail{Agent: a, Task: t, Busy: true, Models: []client.ModelOption{{Value: p.model, Name: p.model}},
			Items: []client.Item{{ID: aid + "-x1", Kind: "user", Time: now, Text: "Keep working on the soak task until told to stop."}}}
		s.ids = append(s.ids, aid)
	}
}

const soakWords = "the session streams another chunk of its answer while the soak test watches memory stay flat and nothing is written to disk "

func (s *Soak) run() {
	tick := time.Duration(float64(time.Second) / s.opt.Rate)
	t := time.NewTicker(tick)
	defer t.Stop()
	var stop <-chan time.Time
	if s.opt.For > 0 {
		stop = time.After(s.opt.For)
	}
	lastWS := time.Time{}
	for n := 0; ; n++ {
		select {
		case <-s.closed:
			return
		case <-stop:
			s.finish()
			return
		case <-t.C:
		}
		m := s.Mock
		m.mu.Lock()
		now := time.Now().UTC()
		for i, id := range s.ids {
			s.step(id, n+i*7, now)
			m.notify(client.Change{Kind: "session", SessionID: id})
		}
		s.events += len(s.ids)
		if now.Sub(lastWS) >= time.Second {
			lastWS = now
			for i := range m.st.ws.Agents {
				if a := &m.st.ws.Agents[i]; strings.HasPrefix(a.ID, "a-soak") {
					a.Updated, a.TokensOut = now, a.TokensOut+int64(40*s.opt.Rate)
				}
			}
			m.notify(client.Change{Kind: "workspace"})
		}
		m.mu.Unlock()
	}
}

// step streams one event into session id: n picks what it is.
func (s *Soak) step(id string, n int, now time.Time) {
	d := s.st.sessions[id]
	if d == nil {
		return
	}
	last := func(kind string) *client.Item {
		if k := len(d.Items); k > 0 && d.Items[k-1].Kind == kind {
			return &d.Items[k-1]
		}
		return nil
	}
	chunk := soakWords[n%40:] + fmt.Sprintf("(%d) ", n)
	switch {
	case n%60 == 0:
		s.add(d, client.Item{Kind: "user", Time: now, Text: fmt.Sprintf("Next step %d: carry on.", n/60)})
	case n%12 == 0:
		s.add(d, client.Item{Kind: "tool", Time: now, Text: "go test ./...", Tool: &client.ToolCall{ID: fmt.Sprintf("tc%d", n), Title: "go test ./...",
			Kind: "execute", Status: "completed", Input: "go test ./...", Output: strings.Repeat("ok  \tpaddock/internal/x\t0.12s\n", 8)}})
	case n%12 < 3:
		if it := last("thought"); it != nil {
			it.Text = client.CapText(it.Text + chunk)
		} else {
			s.add(d, client.Item{Kind: "thought", Time: now, Text: chunk})
		}
	default:
		// A message turns over every ~30 chunks, as answers end.
		if it := last("agent"); it != nil && len(it.Text) < 30*len(soakWords) {
			it.Text = client.CapText(it.Text + chunk)
		} else {
			s.add(d, client.Item{Kind: "agent", Time: now, Text: chunk})
		}
	}
}

// add appends an item and keeps the window, the first item standing for
// what was dropped.
func (s *Soak) add(d *client.SessionDetail, it client.Item) {
	id := d.Agent.ID
	s.seq[id]++
	it.ID = fmt.Sprintf("%s-x%d", id, s.seq[id]+1)
	items := d.Items
	if len(items) > 0 && items[0].ID == client.OlderItemID {
		items = items[1:]
	}
	items, n := client.TrimWindow(append(items, it))
	if n > 0 {
		s.dropped[id] += n
	}
	if s.dropped[id] > 0 {
		items = append([]client.Item{client.OlderNotice(s.dropped[id], items[0])}, items...)
	}
	d.Items = items
}

// finish ends the stream: the agents go idle.
func (s *Soak) finish() {
	m := s.Mock
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.st.ws.Agents {
		if a := &m.st.ws.Agents[i]; strings.HasPrefix(a.ID, "a-soak") {
			a.Status, a.Activity = client.StatusIdle, "Soak stream ended"
		}
	}
	for _, id := range s.ids {
		if d := s.st.sessions[id]; d != nil {
			d.Busy = false
		}
	}
	m.notify(client.Change{Kind: "workspace"})
}

// Older has nothing to give: the soak's dropped items were never kept.
func (s *Soak) Older(ctx context.Context, id, before string, limit int) ([]client.Item, error) {
	return nil, nil
}

// Stats reports what the soak streamed and holds, for tests.
func (s *Soak) Stats() (events, maxItems int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, id := range s.ids {
		if d := s.st.sessions[id]; d != nil && len(d.Items) > maxItems {
			maxItems = len(d.Items)
		}
	}
	return s.events, maxItems
}
