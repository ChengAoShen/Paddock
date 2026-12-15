package sample

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"paddock/app/client"
)

type mockSplits struct {
	outs      map[string][]client.SplitOut // by the conversation split
	mode      map[string]string
	dismissed map[string]bool
	seeded    bool
}

// splitStore keeps each Mock's splits (guarded by the Mock's mu).
var splitStore sync.Map

func (m *Mock) splitsLocked() *mockSplits {
	v, _ := splitStore.LoadOrStore(m, &mockSplits{outs: map[string][]client.SplitOut{}, mode: map[string]string{}, dismissed: map[string]bool{}})
	s := v.(*mockSplits)
	if !s.seeded {
		s.seeded = true
		m.seedSplitsLocked(s)
	}
	return s
}

// seedSplitsLocked: the pricing page was split into its variants; B is
// done and reported back, C hit its quota.
func (m *Mock) seedSplitsLocked(s *mockSplits) {
	d := m.st.sessions["a-pv-claude"]
	if d == nil || len(d.Items) == 0 {
		return
	}
	anchor := d.Items[0].ID
	for _, id := range []string{"a-pv-agy", "a-pv-kimi"} {
		a := m.agentLocked(id)
		if a == nil {
			continue
		}
		a.SplitAt = anchor
		o := client.SplitOut{Session: id, Goal: a.TaskDesc, Anchor: anchor, Program: a.Program, Icon: a.Icon, Model: a.Model, Device: a.Device, Created: a.Started}
		switch id {
		case "a-pv-agy":
			o.Progress = 1
			o.Result = &client.SplitResultCard{Summary: "Variant B is in paddock/pricing/b: a comparison table first, plans in three columns, the FAQ below. Light and dark screenshots attached.",
				Files:        []client.ChangedFile{{Path: "web/src/routes/pricing/+page.svelte", Added: 212, Removed: 40, Status: "modified"}, {Path: "web/src/lib/PlanTable.svelte", Added: 96, Status: "added"}},
				Deliverables: []string{"Pricing B, light", "Pricing B, dark"}, Done: a.Updated}
		case "a-pv-kimi":
			o.Progress = 0.45
		}
		s.outs["a-pv-claude"] = append(s.outs["a-pv-claude"], o)
	}
	s.mode["a-pv-claude"] = "lead"
}

// recommend picks an agent, model and device for a line from what it is
// about, as the gateway's cheap model would.
func recommend(text string) (agent, model, device, why string) {
	t := strings.ToLower(text)
	has := func(ks ...string) bool {
		for _, k := range ks {
			if strings.Contains(t, k) {
				return true
			}
		}
		return false
	}
	switch {
	case has("experiment", "benchmark", "gpu", "实验", "训练"):
		return "claude", "claude-sonnet-5-5", "gpu-workstation", "Experiments run on the GPU computer"
	case has("ui", "page", "form", "button", "css", "页", "界面", "前端", "frontend", "screenshot"):
		return "antigravity", "gemini-3.1-pro", "Studio Mac", "Antigravity is strongest at UI work"
	case has("research", "perf", "调研", "性能", "investigate", "compare"):
		return "claude", "claude-sonnet-5-5", "Studio Mac", "Claude reads widely and writes careful notes"
	case has("test", "flaky", "测试", "legacy", "遗留", "fixture"):
		return "opencode", "glm-5.3", "build-server", "Tests run on the build server, near CI"
	}
	return "codex", "gpt-6.2-sol", "Studio Mac", "Codex is strongest at backend changes"
}

func (m *Mock) SuggestSplit(ctx context.Context, sessionID string, sel client.SplitSelection) ([]client.SplitLine, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.st.sessions[sessionID]
	if d == nil {
		return nil, fmt.Errorf("no session %s", sessionID)
	}
	text := func(id string) string {
		for _, it := range d.Items {
			if it.ID == id {
				return it.Text
			}
		}
		return ""
	}
	find := func(ks ...string) []string {
		var out []string
		for _, it := range d.Items {
			if it.Kind != "user" && it.Kind != "agent" && it.Kind != "tool" {
				continue
			}
			s := strings.ToLower(it.Text)
			if it.Tool != nil {
				s += " " + strings.ToLower(it.Tool.Title)
			}
			for _, k := range ks {
				if strings.Contains(s, k) {
					out = append(out, it.ID)
					break
				}
			}
		}
		return out
	}
	line := func(n int, name, goal string, items, files []string) client.SplitLine {
		ag, mo, dev, why := recommend(name + " " + goal)
		return client.SplitLine{ID: fmt.Sprintf("l%d", n), Name: name, Goal: client.Zh(goal), Why: client.Zh(why), Items: items, Files: files, Agent: ag, Model: mo, Device: dev}
	}
	// A selection is one line.
	if len(sel.Items) > 0 || strings.TrimSpace(sel.Text) != "" {
		body := strings.TrimSpace(sel.Text)
		for _, id := range sel.Items {
			body += " " + text(id)
		}
		goal := firstLine(strings.TrimSpace(body), 120)
		if goal == "" {
			goal = "Carry on with the selected part"
		}
		ag, _, _, _ := recommend(body)
		name := map[string]string{"antigravity": "Interface line", "claude": "Research line", "opencode": "Testing line", "codex": "Build line"}[ag]
		return []client.SplitLine{line(1, name, goal, sel.Items, nil)}, nil
	}
	if sessionID == "a-lead" {
		return []client.SplitLine{
			line(1, "Sign-in UI", "Build the passkey button and the fallback on /signin, light and dark, matching the design.", find("signin", "frontend", "form", "button"), []string{"web/src/routes/signin/+page.svelte"}),
			line(2, "Backend API", "Finish BeginLogin/FinishLogin with discoverable credentials and the challenge store.", find("beginlogin", "handler", "backend", "passkey.go"), []string{"internal/auth/passkey.go", "internal/auth/store.go"}),
			line(3, "Load study", "Measure the WebAuthn round trip and the challenge store under load; write up what to change.", find("expiry", "challenge"), nil),
			line(4, "Legacy cleanup", "Remove the legacy login fixtures and fix the tests that still use them.", find("legacy", "fixture", "test"), []string{"internal/auth/testdata/legacy"}),
		}, nil
	}
	var all []string
	for _, it := range d.Items {
		if it.Kind == "user" || it.Kind == "agent" {
			all = append(all, it.ID)
		}
	}
	half := len(all) / 2
	return []client.SplitLine{
		line(1, "实现", "Carry the main change through: "+nonEmpty(d.Task.Title, d.Agent.Name), all[:half], nil),
		line(2, "测试", "Write and run the tests for it, and fix what fails.", all[half:], nil),
	}, nil
}

func (m *Mock) PreviewSplit(ctx context.Context, sessionID string, lines []client.SplitLine) ([]client.SplitLine, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.st.sessions[sessionID]
	if d == nil {
		return nil, fmt.Errorf("no session %s", sessionID)
	}
	var decisions []string
	for _, it := range d.Items {
		if it.Kind == "user" {
			for _, s := range strings.Split(it.Text, ".") {
				l := strings.ToLower(s)
				if strings.Contains(l, "keep") || strings.Contains(l, "must") || strings.Contains(l, "don't") || strings.Contains(l, "fall back") {
					decisions = append(decisions, strings.TrimSpace(s)+".")
				}
			}
		}
	}
	out := slices.Clone(lines)
	for i := range out {
		l := &out[i]
		p := &client.ContextPack{Goal: l.Goal, Decisions: decisions, Files: l.Files}
		for _, it := range d.Items {
			if !slices.Contains(l.Items, it.ID) {
				continue
			}
			role := map[string]string{"user": "user", "agent": "agent"}[it.Kind]
			txt := it.Text
			if it.Tool != nil {
				role, txt = "note", it.Tool.Title
			}
			if role == "" || txt == "" {
				continue
			}
			p.Excerpts = append(p.Excerpts, client.Excerpt{Item: it.ID, Role: role, Text: firstLine(txt, 280)})
		}
		if len(p.Files) == 0 {
			for _, f := range d.Files {
				p.Files = append(p.Files, f.Path)
			}
		}
		p.Open = []string{"Report back to the original conversation when done, with what changed and what is left."}
		n := len(p.Goal)
		for _, e := range p.Excerpts {
			n += len(e.Text)
		}
		for _, s := range p.Decisions {
			n += len(s)
		}
		p.Tokens = n/4 + 120
		l.Pack = p
	}
	client.ZhAll(&out)
	return out, nil
}

func (m *Mock) SplitLines(ctx context.Context, sessionID string, req client.SplitRequest) ([]string, error) {
	if len(req.Lines) == 0 {
		return nil, errors.New("choose at least one line")
	}
	seen := map[string]bool{}
	for _, l := range req.Lines {
		n := strings.TrimSpace(l.Name)
		if n == "" || strings.TrimSpace(l.Goal) == "" {
			return nil, errors.New("every line needs a name and a goal")
		}
		if seen[n] {
			return nil, fmt.Errorf("two lines are called %s", n)
		}
		seen[n] = true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.st.sessions[sessionID]
	src := m.agentLocked(sessionID)
	if d == nil || src == nil {
		return nil, fmt.Errorf("no session %s", sessionID)
	}
	m.nameAgentsLocked()
	s := m.splitsLocked()
	anchor := req.From
	if anchor == "" && len(d.Items) > 0 {
		anchor = d.Items[len(d.Items)-1].ID
	}
	now := time.Now().UTC().Truncate(time.Second)
	mode := nonEmpty(req.Parent, "plain")
	var ids, names []string
	for i, l := range req.Lines {
		pi := programIcon[l.Agent]
		if pi[0] == "" {
			pi = [2]string{l.Agent, l.Agent}
		}
		id := fmt.Sprintf("%s-split%d", sessionID, len(m.st.ws.Agents)+i+1)
		a := client.Agent{ID: id, TaskID: src.TaskID, ParentID: sessionID, SplitAt: anchor, Name: strings.TrimSpace(l.Name), NameSource: "auto", TaskDesc: l.Goal,
			Role: client.RoleWorker, Program: l.Agent, ProgramName: pi[0], Icon: pi[1], Model: l.Model, ModelIcon: client.IconFor(l.Model),
			Device: nonEmpty(l.Device, src.Device), Mode: src.Mode, Status: client.StatusStarting, Activity: client.Zh("Reading its context pack"),
			Branch: src.Branch + "-" + slug(l.Name+l.ID), Started: now, Updated: now}
		if mode == "lead" {
			a.DelegatedBy = sessionID
		}
		m.st.ws.Agents = append(m.st.ws.Agents, a)
		var pack strings.Builder
		fmt.Fprintf(&pack, "Goal: %s\n", l.Goal)
		if l.Pack != nil {
			for _, e := range l.Pack.Excerpts {
				fmt.Fprintf(&pack, "\n> %s: %s", e.Role, e.Text)
			}
			if len(l.Pack.Decisions) > 0 {
				fmt.Fprintf(&pack, "\n\nDecided: %s", strings.Join(l.Pack.Decisions, " "))
			}
			if len(l.Pack.Files) > 0 {
				fmt.Fprintf(&pack, "\nFiles: %s", strings.Join(l.Pack.Files, ", "))
			}
		}
		m.st.sessions[id] = &client.SessionDetail{Agent: a, Task: d.Task, Busy: true, Models: []client.ModelOption{{Value: l.Model, Name: l.Model}}, Items: []client.Item{
			{ID: id + "-1", Kind: "notice", Time: now, Text: fmt.Sprintf("Split from %s's conversation; it starts with a context pack, not the whole history", src.Name)},
			{ID: id + "-2", Kind: "user", Time: now, Text: pack.String()},
		}}
		s.outs[sessionID] = append(s.outs[sessionID], client.SplitOut{Session: id, Goal: l.Goal, Anchor: anchor, Items: l.Items, Program: a.Program, Icon: a.Icon,
			Model: a.Model, Device: a.Device, Created: now})
		ids = append(ids, id)
		names = append(names, a.Name)
	}
	m.nameAgentsLocked() // unique in the tree
	s.mode[sessionID] = mode
	m.addItemLocked(sessionID, client.Item{Kind: "notice", Text: fmt.Sprintf("Split into %d lines: %s", len(ids), strings.Join(names, ", "))})
	m.recomputeTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
	m.notify(client.Change{Kind: "session", SessionID: sessionID})
	go m.runLines(sessionID, ids)
	return ids, nil
}

// runLines moves split lines along until they finish and report back.
func (m *Mock) runLines(parent string, ids []string) {
	for step := 1; step <= 4; step++ {
		select {
		case <-time.After(m.delay * 2):
		case <-m.closed:
			return
		}
		m.mu.Lock()
		s := m.splitsLocked()
		for i := range s.outs[parent] {
			o := &s.outs[parent][i]
			if !slices.Contains(ids, o.Session) {
				continue
			}
			a := m.agentLocked(o.Session)
			if a == nil || o.Result != nil {
				continue
			}
			o.Progress = float64(step) / 4
			a.Status, a.Activity, a.Updated = client.StatusRunning, client.Zh([]string{"", "Working through the goal", "Checking its changes", "Writing the report"}[step-1]), time.Now().UTC()
			if step == 1 {
				a.Activity = client.Zh("Planning from its context pack")
			}
			if step == 4 {
				a.Status, a.Activity = client.StatusDone, client.Zh("Reported back")
				o.Result = &client.SplitResultCard{Summary: fmt.Sprintf("%s is done: %s", a.Name, firstLine(o.Goal, 100)),
					Files: []client.ChangedFile{{Path: "src/" + slug(a.Name+a.ID) + ".go", Added: 48, Removed: 6, Status: "modified"}}, Done: time.Now().UTC()}
				if d := m.st.sessions[o.Session]; d != nil {
					d.Busy = false
				}
				m.addItemLocked(parent, client.Item{Kind: "notice", Text: fmt.Sprintf("%s finished and reported back", a.Name)})
			}
		}
		m.recomputeTasksLocked()
		m.notify(client.Change{Kind: "workspace"})
		m.notify(client.Change{Kind: "session", SessionID: parent})
		m.mu.Unlock()
	}
}

func (m *Mock) SplitState(ctx context.Context, sessionID string) (*client.SplitState, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.st.sessions[sessionID] == nil {
		return nil, fmt.Errorf("no session %s", sessionID)
	}
	m.nameAgentsLocked()
	s := m.splitsLocked()
	st := &client.SplitState{Mode: s.mode[sessionID], Outs: []client.SplitOut{}}
	for _, o := range s.outs[sessionID] {
		a := m.agentLocked(o.Session)
		if a == nil {
			if d := m.st.sessions[o.Session]; d != nil {
				a = &d.Agent // archived
			} else {
				continue // deleted
			}
		}
		o.Name, o.Status, o.Icon, o.Program, o.Model, o.Device = a.Name, a.Status, a.Icon, a.Program, a.Model, a.Device
		st.Outs = append(st.Outs, o)
	}
	if sessionID == "a-lead" && !s.dismissed[sessionID] && len(st.Outs) == 0 {
		d := m.st.sessions[sessionID]
		st.Hint = &client.SplitHint{Text: "This conversation now carries four lines of work at once. Splitting them lets each go to the agent that suits it, with only its own context.",
			Lines: []string{"Sign-in UI", "Backend API", "Load study", "Legacy cleanup"}, Anchor: d.Items[len(d.Items)-1].ID}
	}
	client.ZhAll(st)
	return st, nil
}

func (m *Mock) DismissSplitHint(ctx context.Context, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.splitsLocked().dismissed[sessionID] = true
	m.notify(client.Change{Kind: "session", SessionID: sessionID})
	return nil
}

func (m *Mock) Rejoin(ctx context.Context, sessionID string, in client.RejoinInput) (string, error) {
	if len(in.Lines) == 0 {
		return "", errors.New("choose the lines to join back")
	}
	if !in.Code && !in.Digest {
		return "", errors.New("join the code, the conversations or both")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.splitsLocked()
	outs := s.outs[sessionID]
	var names, digest []string
	for _, id := range in.Lines {
		i := slices.IndexFunc(outs, func(o client.SplitOut) bool { return o.Session == id })
		if i < 0 {
			return "", fmt.Errorf("%s was not split out of this conversation", id)
		}
		outs[i].Rejoined = true
		name := id
		if a := m.agentLocked(id); a != nil {
			name = a.Name
		}
		names = append(names, name)
		if r := outs[i].Result; r != nil {
			digest = append(digest, "- "+name+": "+r.Summary)
		} else {
			digest = append(digest, "- "+name+": not finished; joined as it stands")
		}
	}
	by := ""
	if in.Digest {
		m.addItemLocked(sessionID, client.Item{Kind: "agent", Text: "Digest of the lines joined back (" + strings.Join(names, ", ") + "):\n\n" + strings.Join(digest, "\n")})
	}
	if in.Code {
		m.addItemLocked(sessionID, client.Item{Kind: "user", Text: fmt.Sprintf("Merge the branches of %s into this one: compare the diffs and keep the best of each.", strings.Join(names, ", "))})
		if a := m.agentLocked(sessionID); a != nil {
			a.Status, a.Activity = client.StatusRunning, client.Zh("Merging the lines' branches")
		}
		by = sessionID
	}
	m.recomputeTasksLocked()
	m.notify(client.Change{Kind: "workspace"})
	m.notify(client.Change{Kind: "session", SessionID: sessionID})
	return by, nil
}
