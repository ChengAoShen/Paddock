package nodes

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"paddock/internal/acp"
	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/nodes/sshtest"
	"paddock/internal/store"
	"paddock/internal/team"
)

// crossEnv is a Hub with one server node, driven only through the Hub's
// HTTP API (what the client uses).
type crossEnv struct {
	mode    string // docker | sshtest
	r       *agentd.Remote
	node    string // the server node's name
	nodeOS  string
	nodeDir string // the experiment's directory on the node
	hubDir  string // the local agents' directory on the Hub
	// nodeFile reads a file on the node; nodeHas reports whether the
	// node's own agentd runs a session (by its id there).
	nodeFile func(path string) (string, error)
	nodeHas  func(local string) bool
	// drop cuts the node's connection (as a network failure would) and
	// refuses new ones; allow lets it reconnect.
	drop, allow func()
}

// TestCrossMachineTeam is the multi-machine team scenario (CONCEPTS-愿景-2026-11 (git history)
// §3 "多机器的可视化", DISTRIBUTED.md §5): an experiment agent on a server
// node and several agents on the Hub talk to each other through the team
// bus. It runs against a Linux Docker container when Docker works (or
// PADDOCK_DOCKER=1), else against an in-process SSH node.
//
//  1. A local lead delegates the experiment with device=<node>: the
//     session runs on the node, in its agentd and working directory.
//  2. Two more local workers start.
//  3. The remote agent and a local worker message each other both ways
//     (send_message / wait_for_message); the lead sees everyone in
//     list_teammates with their device; share and report from the node
//     reach the lead with the deliverable.
//  4. An approval raised on the node goes to the lead, which allows it or
//     sends it on to the Hub's queue; answering it either way works.
//  5. The node's connection drops mid-turn: the board shows it offline,
//     messages to it queue, and arrive exactly once after it reconnects.
//  6. The board API has per-member devices, machine state and
//     cross-machine message edges.
func TestCrossMachineTeam(t *testing.T) {
	if testing.Short() {
		t.Skip("runs agents on a second machine")
	}
	// Agents and tools never see the real HOME; the Go caches stay where
	// they are (builds of paddock for the Hub and the node use them).
	if out, err := exec.Command("go", "env", "GOMODCACHE", "GOCACHE", "GOPATH").Output(); err == nil {
		if gv := strings.Fields(string(out)); len(gv) == 3 {
			t.Setenv("GOMODCACHE", gv[0])
			t.Setenv("GOCACHE", gv[1])
			t.Setenv("GOPATH", gv[2])
		}
	}
	t.Setenv("HOME", t.TempDir())
	env := crossDocker(t)
	if env == nil {
		env = crossSSHTest(t)
	}
	t.Logf("node: %s (%s, %s)", env.node, env.mode, env.nodeOS)
	runCrossMachine(t, env)
}

func runCrossMachine(t *testing.T, env *crossEnv) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	r := env.r
	ap := startApprover(ctx, t, r)

	// ---- 1 & 2: the lead delegates the experiment to the server and two
	// local workers.
	// On the pool, asked for: with nothing said an agent uses its own
	// sign-in (0.0.22). The team follows its lead, on the node too.
	lead, err := r.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: env.hubDir, Node: "local", Title: "lead", Pool: true})
	if err != nil {
		t.Fatal(err)
	}
	leadW := watch(ctx, t, r, lead.ID)
	// From anyone: Experiment is not in the team yet as Writer starts, and
	// waiting for a name nobody has is an error (0.0.25).
	writer := acptest.Script(
		acptest.Step{Tool: "wait_for_message", Args: raw(`{"timeout_seconds":120}`)},
		acptest.Step{Tool: "send_message", Args: raw(`{"to":"Experiment","text":"pong from the laptop"}`)},
	)
	experiment := acptest.Script(
		acptest.Step{Tool: "list_teammates"},
		acptest.Step{Tool: "send_message", Args: raw(`{"to":"Writer","text":"ping from the server"}`)},
		acptest.Step{Tool: "wait_for_message", Args: raw(`{"from":"Writer","timeout_seconds":120}`)},
		acptest.Step{Write: "results.md", Content: "# Results\n\nloss 0.12\n"},
		acptest.Step{Tool: "present", Args: raw(`{"path":"results.md","title":"Experiment results"}`)},
		acptest.Step{Tool: "share", Args: raw(fmt.Sprintf(`{"to":%q,"path":"results.md","note":"results from the server"}`, lead.ID))},
		acptest.Step{Tool: "report", Args: raw(`{"status":"done","summary":"experiment finished on the server"}`)},
	)
	del := func(name, task, device, dir string) acptest.Step {
		a := map[string]string{"task": task, "agent": "fake", "name": name}
		if device != "" {
			a["device"], a["dir"] = device, dir
		}
		b, _ := json.Marshal(a)
		return acptest.Step{Tool: "delegate", Args: b}
	}
	script := acptest.Script(
		del("Writer", writer, "", ""),
		del("Tester", "stand by", "", ""),
		del("Experiment", experiment, env.node, env.nodeDir),
	)
	if err := r.Prompt(ctx, lead.ID, agentd.PromptRequest{Text: script}); err != nil {
		t.Fatal(err)
	}
	leadW.waitTurns(t, 1)
	if txt := leadW.text(); strings.Count(txt, `"started"`) != 3 || !strings.Contains(txt, `"device": "`+env.node+`"`) {
		t.Fatalf("delegations: %s", txt)
	}
	var ts team.TeamStatus
	var members map[string]team.MemberState
	eventually(t, time.Minute, "three workers in the team", func() bool {
		var meta agentd.Meta
		if r.Do(ctx, "GET", "/v1/sessions/"+lead.ID, nil, &meta) != nil {
			return false
		}
		var teams []team.TeamStatus
		if r.Do(ctx, "GET", "/v1/teams", nil, &teams) != nil {
			return false
		}
		for _, x := range teams {
			if x.Lead == lead.ID {
				ts = x
			}
		}
		members = map[string]team.MemberState{}
		for _, m := range ts.Members {
			members[m.Name] = m
		}
		return len(members) == 4
	})
	exp, wr, te := members["Experiment"], members["Writer"], members["Tester"]
	if exp.Device != env.node || !strings.HasPrefix(exp.ID, env.node+"_") {
		t.Fatalf("experiment not on the node: %+v", exp.Session)
	}
	for _, m := range []team.MemberState{wr, te, members[nameOf(ts, lead.ID)]} {
		if m.Device != "" && m.Device != "local" {
			t.Fatalf("%s should be local: device %q", m.Name, m.Device)
		}
	}
	var em agentd.Meta
	if err := r.Do(ctx, "GET", "/v1/sessions/"+exp.ID, nil, &em); err != nil {
		t.Fatal(err)
	}
	if em.Node != env.node || em.Dir != env.nodeDir || !em.Gateway {
		t.Fatalf("experiment meta: node %q dir %q gateway %v", em.Node, em.Dir, em.Gateway)
	}
	if local := strings.TrimPrefix(exp.ID, env.node+"_"); !env.nodeHas(local) {
		t.Fatalf("the node's agentd does not run %s", local)
	}
	expW, wrW, teW := watch(ctx, t, r, exp.ID), watch(ctx, t, r, wr.ID), watch(ctx, t, r, te.ID)

	// ---- 3: both ways through the bus; share and report reach the lead.
	expW.waitTurns(t, 1)
	wrW.waitTurns(t, 1)
	if txt := wrW.text(); !strings.Contains(txt, "ping from the server") || !strings.Contains(txt, "sent (message") {
		t.Fatalf("writer did not get the server's message: %s", txt)
	}
	etxt := expW.text()
	if !strings.Contains(etxt, "pong from the laptop") {
		t.Fatalf("experiment did not get the writer's reply: %s", etxt)
	}
	if !strings.Contains(etxt, `"device": "`+env.node+`"`) {
		t.Fatalf("experiment's list_teammates lacks its device: %s", etxt)
	}
	if b, err := env.nodeFile(filepath.ToSlash(filepath.Join(env.nodeDir, "results.md"))); err != nil || !strings.Contains(b, "loss 0.12") {
		t.Fatalf("results.md on the node: %q %v", b, err)
	}
	// The lead is prompted with the share and the report.
	leadW.waitText(t, "Report (done): experiment finished on the server")
	leadW.waitText(t, "results from the server")
	if b, err := os.ReadFile(findInbox(t, env.hubDir, "results.md")); err != nil || !strings.Contains(string(b), "loss 0.12") {
		t.Fatalf("shared file in the lead's inbox: %q %v", b, err)
	}
	var ds []store.Deliverable
	eventually(t, time.Minute, "deliverable from the node", func() bool {
		ds = nil
		_ = r.Do(ctx, "GET", "/v1/deliverables?team="+ts.ID, nil, &ds)
		for _, d := range ds {
			if d.Session == exp.ID && d.Title == "Experiment results" {
				return true
			}
		}
		return false
	})
	// The lead's view of the team.
	leadW.prompt(ctx, t, acptest.Script(acptest.Step{Tool: "list_teammates"}))
	mates := leadW.teammates(t)
	if got := mates["Experiment"]; got.Device != env.node || got.Session != exp.ID {
		t.Fatalf("lead's list_teammates, experiment: %+v", got)
	}
	if got := mates["Writer"]; got.Device == env.node || got.Session != wr.ID {
		t.Fatalf("lead's list_teammates, writer: %+v", got)
	}

	// ---- 4: approvals on the node. They go to the lead, which delegated the
	// work: it allows one itself and sends the next on to the person, who
	// answers it in the Hub's queue.
	for i, decision := range []string{"allow", "escalate"} {
		before := expW.promptAsync(ctx, t, "work")
		var id string
		eventually(t, time.Minute, "approval on the node", func() bool {
			asked := expW.approvals()
			if len(asked) > i {
				id = asked[i]
			}
			return id != ""
		})
		if !strings.HasPrefix(id, env.node+"_") {
			t.Fatalf("approval %q is not the node's", id)
		}
		if a, ok := ap.find(exp.ID); ok {
			t.Fatalf("the person was asked before the lead decided: %+v", a)
		}
		args, _ := json.Marshal(map[string]string{"id": id, "decision": decision})
		leadW.prompt(ctx, t, acptest.Script(acptest.Step{Tool: "answer_approval", Args: args}))
		expW.waitTurns(t, before+1)
		if txt := expW.lastTurn(); !strings.Contains(txt, "permission: yes") {
			t.Fatalf("approval on the node (%s): %s", decision, txt)
		}
		if a, ok := ap.find(exp.ID); ok != (decision == "escalate") || ok && (a.ID != id || a.Node != env.node) {
			t.Fatalf("%s: in the person's queue %v: %+v", decision, ok, a)
		}
	}
	if b, err := env.nodeFile(filepath.ToSlash(filepath.Join(env.nodeDir, "hello.txt"))); err != nil || !strings.HasPrefix(b, "hi") {
		t.Fatalf("hello.txt on the node: %q %v", b, err)
	}

	// ---- 6 (online): machines and edges on the board.
	board := getBoard(ctx, t, r, ts.ID)
	checkMachines(t, board, env, true)
	edges := getEdges(ctx, t, r, ts.ID)
	cross, same := 0, 0
	for _, e := range edges {
		if e.From == store.ToHuman || e.To == store.ToHuman || e.To == store.ToAll {
			continue
		}
		if e.CrossMachine {
			cross++
			if e.FromDevice == e.ToDevice {
				t.Fatalf("cross-machine edge between one device: %+v", e)
			}
		} else {
			same++
		}
	}
	if cross < 3 { // ping, pong, share (the report goes to the lead too)
		t.Fatalf("want cross-machine edges, got %d (%+v)", cross, edges)
	}

	// ---- 5: the connection drops mid-turn.
	expW.promptAsync(ctx, t, acptest.Script(
		acptest.Step{Tool: "wait_for_message", Args: raw(`{"timeout_seconds":90}`)},
		acptest.Step{Say: "wait over"},
	))
	eventually(t, time.Minute, "experiment waiting", func() bool {
		return expW.sawToolCall("wait_for_message", 2)
	})
	time.Sleep(300 * time.Millisecond) // the call is on the Hub now
	env.drop()
	eventually(t, time.Minute, "node offline in the nodes API", func() bool {
		var st Status
		return r.Do(ctx, "GET", "/v1/nodes/"+env.node, nil, &st) == nil && st.Status != StatusOnline
	})
	eventually(t, time.Minute, "node offline on the board", func() bool {
		b := getBoard(ctx, t, r, ts.ID)
		for _, m := range b.Members {
			if m.ID == exp.ID {
				return m.Offline
			}
		}
		return false
	})
	checkMachines(t, getBoard(ctx, t, r, ts.ID), env, false)
	// Local agents message the offline agent.
	teW.prompt(ctx, t, acptest.Script(acptest.Step{Tool: "send_message", Args: raw(`{"to":"Experiment","text":"queued-one from the tester"}`)}))
	wrW.prompt(ctx, t, acptest.Script(acptest.Step{Tool: "send_message", Args: raw(`{"to":"Experiment","text":"queued-two from the writer"}`)}))
	if !strings.Contains(teW.lastTurn(), "sent (message") || !strings.Contains(wrW.lastTurn(), "sent (message") {
		t.Fatalf("sending to an offline teammate: %q / %q", teW.lastTurn(), wrW.lastTurn())
	}
	time.Sleep(5 * time.Second) // the bus's sweep runs meanwhile; nothing may be taken
	env.allow()
	eventually(t, 2*time.Minute, "node back online", func() bool {
		var st Status
		return r.Do(ctx, "GET", "/v1/nodes/"+env.node, nil, &st) == nil && st.Status == StatusOnline
	})
	eventually(t, 2*time.Minute, "queued messages delivered", func() bool {
		txt := expW.text()
		return strings.Contains(txt, "queued-one from the tester") && strings.Contains(txt, "queued-two from the writer")
	})
	time.Sleep(6 * time.Second) // a duplicate would show up by now
	for _, s := range []string{"queued-one from the tester", "queued-two from the writer"} {
		if n := expW.delivered(s); n != 1 {
			t.Fatalf("%q delivered %d times; experiment saw:\n%s", s, n, expW.text())
		}
	}
	// The wait that the drop interrupted carried on across the reconnection
	// and got them (rather than failing the tool call).
	txt := expW.text()
	seg, _, _ := strings.Cut(txt[strings.LastIndex(txt, "wait_for_message: "):], "wait over")
	if !strings.HasPrefix(seg, "wait_for_message: [Paddock team]") || !strings.Contains(seg, "queued-one") || !strings.Contains(seg, "queued-two") {
		t.Fatalf("the interrupted wait did not resume:\n%s", txt)
	}
	// And the server can talk to the laptop again.
	expW.waitIdle(ctx, t)
	expW.prompt(ctx, t, acptest.Script(acptest.Step{Tool: "send_message", Args: raw(`{"to":"Writer","text":"back online"}`)}))
	wrW.waitText(t, "back online")
	if n := wrW.delivered("back online"); n != 1 {
		t.Fatalf("back online delivered %d times", n)
	}
	checkMachines(t, getBoard(ctx, t, r, ts.ID), env, true)

	// ---- 5 again, with the remote agent idle: messages queue on the Hub
	// (they are not handed to an unreachable agent) and arrive once.
	expW.waitIdle(ctx, t)
	env.drop()
	eventually(t, time.Minute, "idle experiment offline", func() bool {
		var m agentd.Meta
		return r.Do(ctx, "GET", "/v1/sessions/"+exp.ID, nil, &m) == nil && m.Offline
	})
	teW.prompt(ctx, t, acptest.Script(acptest.Step{Tool: "send_message", Args: raw(`{"to":"Experiment","text":"queued-three while idle"}`)}))
	leadW.prompt(ctx, t, acptest.Script(acptest.Step{Tool: "send_message", Args: raw(`{"to":"*","text":"queued-four to everyone"}`)}))
	time.Sleep(5 * time.Second) // the sweep runs meanwhile
	env.allow()
	eventually(t, 2*time.Minute, "idle-phase messages delivered", func() bool {
		txt := expW.text()
		return strings.Contains(txt, "queued-three while idle") && strings.Contains(txt, "queued-four to everyone")
	})
	time.Sleep(6 * time.Second)
	for _, s := range []string{"queued-three while idle", "queued-four to everyone"} {
		if n := expW.delivered(s); n != 1 {
			t.Fatalf("%q delivered %d times; experiment saw:\n%s", s, n, expW.text())
		}
	}
	for _, w := range []*watcher{wrW, teW} {
		if n := w.delivered("queued-four to everyone"); n != 1 {
			t.Fatalf("broadcast delivered %d times to %s", n, w.id)
		}
	}
	// The broadcast from the laptop reached the server: a cross-machine edge.
	for _, e := range getEdges(ctx, t, r, ts.ID) {
		if e.Text == "queued-four to everyone" && (!e.CrossMachine || e.To != store.ToAll) {
			t.Fatalf("broadcast edge: %+v", e)
		}
	}
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func nameOf(ts team.TeamStatus, id string) string {
	for _, m := range ts.Members {
		if m.ID == id {
			return m.Name
		}
	}
	return ""
}

func eventually(t *testing.T, d time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// findInbox finds a file materialized in dir/.paddock/inbox.
func findInbox(t *testing.T, dir, name string) string {
	t.Helper()
	var hit string
	eventually(t, 30*time.Second, "inbox file "+name, func() bool {
		ms, _ := filepath.Glob(filepath.Join(dir, ".paddock", "inbox", "*-"+name))
		if len(ms) > 0 {
			hit = ms[0]
		}
		return hit != ""
	})
	return hit
}

func getBoard(ctx context.Context, t *testing.T, r *agentd.Remote, id string) team.TeamStatus {
	t.Helper()
	var ts team.TeamStatus
	if err := r.Do(ctx, "GET", "/v1/teams/"+id, nil, &ts); err != nil {
		t.Fatal(err)
	}
	return ts
}

func getEdges(ctx context.Context, t *testing.T, r *agentd.Remote, id string) []team.MessageView {
	t.Helper()
	var out []team.MessageView
	if err := r.Do(ctx, "GET", "/v1/teams/"+id+"/messages", nil, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// checkMachines checks the board's machines: the Hub and the node, with
// their state and how many of the team's agents each runs.
func checkMachines(t *testing.T, ts team.TeamStatus, env *crossEnv, online bool) {
	t.Helper()
	ms := map[string]team.Machine{}
	for _, m := range ts.Machines {
		ms[m.Name] = m
	}
	hub, node := ms["local"], ms[env.node]
	if hub.Name == "" || !hub.Online || !hub.This || hub.OS != runtime.GOOS || hub.Agents != 3 {
		t.Fatalf("hub machine: %+v (all %+v)", hub, ts.Machines)
	}
	if node.Name == "" || node.Online != online || node.Agents != 1 || node.Kind != KindSSH {
		t.Fatalf("node machine (online %v): %+v", online, node)
	}
	if node.OS != env.nodeOS {
		t.Fatalf("node os %q, want %q", node.OS, env.nodeOS)
	}
	if online && (node.LatencyMS <= 0 || node.CPUs <= 0) {
		t.Fatalf("online node without latency or cpus: %+v", node)
	}
	if online && env.nodeOS == "linux" && (node.MemUsed <= 0 || node.MemUsed >= 1) {
		t.Fatalf("linux node without memory load: %+v", node)
	}
	for _, m := range ts.Members {
		want := "local"
		if m.Device == env.node {
			want = env.node
		}
		if m.Machine != want {
			t.Fatalf("member %s machine %q, want %q", m.Name, m.Machine, want)
		}
	}
}

// ---- approvals ----

// approver answers every approval on the Hub "allow" and remembers them.
type approver struct {
	mu   sync.Mutex
	seen []agentd.Approval
}

func startApprover(ctx context.Context, t *testing.T, r *agentd.Remote) *approver {
	a := &approver{}
	go func() {
		done := map[string]bool{}
		for ctx.Err() == nil {
			var list []agentd.Approval
			if r.Do(ctx, "GET", "/v1/approvals", nil, &list) == nil {
				for _, x := range list {
					if done[x.ID] {
						continue
					}
					if err := r.Answer(ctx, x.ID, "allow"); err == nil {
						done[x.ID] = true
						a.mu.Lock()
						a.seen = append(a.seen, x)
						a.mu.Unlock()
					}
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
	}()
	return a
}

func (a *approver) find(session string) (agentd.Approval, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, x := range a.seen {
		if x.Session == session {
			return x, true
		}
	}
	return agentd.Approval{}, false
}

// ---- watching a session through the Hub ----

type turn struct {
	text strings.Builder
}

type watcher struct {
	r     *agentd.Remote
	id    string
	mu    sync.Mutex
	turns []*turn
	cur   *turn
	ended int
	tools []string // tool call titles
	asked []string // approvals it asked for, by id
}

func (w *watcher) approvals() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.asked...)
}

func watch(ctx context.Context, t *testing.T, r *agentd.Remote, id string) *watcher {
	t.Helper()
	w := &watcher{r: r, id: id, cur: &turn{}}
	go func() {
		var since int64
		for ctx.Err() == nil {
			ch, err := r.Events(ctx, id, since)
			if err != nil {
				time.Sleep(200 * time.Millisecond)
				continue
			}
			for e := range ch {
				since = e.Seq
				w.handle(e)
			}
			time.Sleep(200 * time.Millisecond)
		}
	}()
	return w
}

func (w *watcher) handle(e agentd.Event) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch e.Kind {
	case agentd.EventUpdate:
		var n acp.SessionNotification
		_ = json.Unmarshal(e.Data, &n)
		switch n.Update.Kind {
		case acp.UpdateAgentMessage:
			if n.Update.Content != nil {
				w.cur.text.WriteString(n.Update.Content.Text)
			}
		case acp.UpdateToolCall:
			if n.Update.ToolCall != nil {
				w.tools = append(w.tools, n.Update.ToolCall.Title)
			}
		}
	case agentd.EventPermission:
		var a agentd.Approval
		_ = json.Unmarshal(e.Data, &a)
		w.asked = append(w.asked, a.ID)
	case agentd.EventTurnEnd:
		w.turns = append(w.turns, w.cur)
		w.cur = &turn{}
		w.ended++
	}
}

func (w *watcher) text() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	var b strings.Builder
	for _, x := range w.turns {
		b.WriteString(x.text.String())
		b.WriteString("\n")
	}
	b.WriteString(w.cur.text.String())
	return b.String()
}

func (w *watcher) lastTurn() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.turns) == 0 {
		return ""
	}
	return w.turns[len(w.turns)-1].text.String()
}

func (w *watcher) turnCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.ended
}

func (w *watcher) waitTurns(t *testing.T, n int) {
	t.Helper()
	eventually(t, 2*time.Minute, fmt.Sprintf("%s: %d turns", w.id, n), func() bool { return w.turnCount() >= n })
}

func (w *watcher) waitText(t *testing.T, s string) {
	t.Helper()
	eventually(t, 2*time.Minute, fmt.Sprintf("%s: %q", w.id, s), func() bool { return strings.Contains(w.text(), s) })
}

// delivered counts the prompts (bus deliveries) and tool results that
// carried s to the agent.
func (w *watcher) delivered(s string) int {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := 0
	for _, x := range append(append([]*turn(nil), w.turns...), w.cur) {
		// The fake agent echoes prompts and says tool results, so either
		// way the text shows it once per delivery.
		n += strings.Count(x.text.String(), s)
	}
	return n
}

func (w *watcher) sawToolCall(title string, n int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := 0
	for _, x := range w.tools {
		if strings.Contains(x, title) {
			c++
		}
	}
	return c >= n
}

// asleep: Paddock stopped its program as it had nothing left to do. A worker
// that reported done sleeps at once; a message or Resume wakes it.
func asleep(m agentd.Meta) bool {
	return m.Status == agentd.StatusStopped && m.StopReason == agentd.StopIdle
}

// waitIdle waits until it works on nothing: idle, or asleep.
func (w *watcher) waitIdle(ctx context.Context, t *testing.T) (m agentd.Meta) {
	t.Helper()
	eventually(t, 2*time.Minute, w.id+" idle", func() bool {
		m = agentd.Meta{}
		return w.r.Do(ctx, "GET", "/v1/sessions/"+w.id, nil, &m) == nil && (m.Status == agentd.StatusIdle || asleep(m)) && !m.Offline
	})
	return m
}

// promptAsync sends a prompt once the session is idle (bus deliveries may
// be running a turn), woken first if it sleeps, as the app does.
func (w *watcher) promptAsync(ctx context.Context, t *testing.T, text string) int {
	t.Helper()
	var before int
	eventually(t, 2*time.Minute, w.id+" takes a prompt", func() bool {
		if asleep(w.waitIdle(ctx, t)) {
			if w.r.Do(ctx, "POST", "/v1/sessions/"+w.id+"/resume", nil, nil) != nil {
				return false
			}
		}
		before = w.turnCount()
		return w.r.Prompt(ctx, w.id, agentd.PromptRequest{Text: text}) == nil
	})
	return before
}

// prompt runs one turn and waits for it to end.
func (w *watcher) prompt(ctx context.Context, t *testing.T, text string) {
	t.Helper()
	before := w.promptAsync(ctx, t, text)
	w.waitTurns(t, before+1)
}

// teammates parses the last list_teammates result the agent said.
func (w *watcher) teammates(t *testing.T) map[string]team.Teammate {
	t.Helper()
	txt := w.lastTurn()
	i := strings.LastIndex(txt, "list_teammates: ")
	if i < 0 {
		t.Fatalf("no list_teammates result: %s", txt)
	}
	var list []team.Teammate
	if err := json.NewDecoder(strings.NewReader(txt[i+len("list_teammates: "):])).Decode(&list); err != nil {
		t.Fatalf("list_teammates: %v\n%s", err, txt)
	}
	out := map[string]team.Teammate{}
	for _, x := range list {
		out[x.Name] = x
	}
	return out
}

// ---- environments ----

// crossSSHTest: the node is an agentd in this process behind the test
// SSH server; the Hub's API is served on loopback.
func crossSSHTest(t *testing.T) *crossEnv {
	node := startNode(t)
	client, priv := sshtest.NewKey()
	srv, err := sshtest.Start("", client.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	hub := startHub(t, sshSetup(t, "gpu-server", srv, priv), node.port())
	if _, err := hub.h.AddSSHPassword(context.Background(), "gpu-server", "", ssh.FingerprintSHA256(srv.HostKey.PublicKey()), ""); err != nil {
		t.Fatal(err)
	}
	hub.team.SetMachines(hub.h.Machines)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	hs := &http.Server{Handler: hub.m.Handler()}
	go hs.Serve(ln)
	t.Cleanup(func() { hs.Close() })
	nodeDir, hubDir := filepath.Join(node.home, "experiment"), filepath.Join(hub.home, "laptop")
	os.MkdirAll(nodeDir, 0o755)
	os.MkdirAll(hubDir, 0o755)
	return &crossEnv{
		mode: "sshtest", r: agentd.NewRemote(ln.Addr().String()), node: "gpu-server", nodeOS: runtime.GOOS,
		nodeDir: nodeDir, hubDir: hubDir,
		nodeFile: func(p string) (string, error) { b, err := os.ReadFile(p); return string(b), err },
		nodeHas:  func(local string) bool { _, err := node.m.Session(local); return err == nil },
		drop:     srv.DropAll, allow: srv.Allow,
	}
}

// crossDocker: the node is a Linux container reached over SSH; the Hub
// is a real `paddock agentd` process that cross-compiles, uploads and
// starts agentd in it. nil when Docker is not usable.
func crossDocker(t *testing.T) *crossEnv {
	if os.Getenv("PADDOCK_NO_DOCKER") != "" {
		return nil
	}
	if exec.Command("docker", "info").Run() != nil {
		if os.Getenv("PADDOCK_DOCKER") != "" {
			t.Fatal("PADDOCK_DOCKER is set but docker does not work")
		}
		t.Log("docker not available: using the in-process SSH node")
		return nil
	}
	image := dockerImage(t)
	if image == "" {
		t.Log("no docker image available: using the in-process SSH node")
		return nil
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "paddock")
	if out, err := exec.Command("go", "build", "-o", bin, "paddock/cmd/paddock").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	share := filepath.Join(tmp, "share")
	os.MkdirAll(share, 0o755)
	tb := exec.Command("go", "test", "-c", "-o", filepath.Join(share, "nodes.test"), ".")
	tb.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+runtime.GOARCH, "CGO_ENABLED=0")
	if out, err := tb.CombinedOutput(); err != nil {
		t.Fatalf("build test binary for linux: %v\n%s", err, out)
	}
	client, priv := sshtest.NewKey()
	auth := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(client.PublicKey())))
	out, err := exec.Command("docker", "run", "-d", "--rm", "-p", "127.0.0.1::2222", "-v", share+":/t",
		"-e", "SSHTEST_SERVE=0.0.0.0:2222", "-e", "SSHTEST_AUTH="+auth, "-e", "SSHTEST_CONTROL=/t/drop",
		image, "/t/nodes.test", "-test.run=^$").CombinedOutput()
	if err != nil {
		t.Fatalf("docker run: %v\n%s", err, out)
	}
	ctr := strings.TrimSpace(string(out))
	t.Cleanup(func() { exec.Command("docker", "rm", "-f", ctr).Run() })
	var fp string
	eventually(t, time.Minute, "ssh server in the container", func() bool {
		logs, _ := exec.Command("docker", "logs", ctr).CombinedOutput()
		if _, after, ok := strings.Cut(string(logs), "HOSTKEY "); ok {
			fp = strings.Fields(after)[0]
			return true
		}
		return false
	})
	pout, _ := exec.Command("docker", "port", ctr, "2222/tcp").Output()
	port := portStr(strings.TrimSpace(strings.Split(string(pout), "\n")[0]))
	dexec := func(args ...string) (string, error) {
		out, err := exec.Command("docker", append([]string{"exec", ctr}, args...)...).CombinedOutput()
		return string(out), err
	}
	// The node's agents: the fake ACP agent (the Linux test binary).
	agents, _ := json.Marshal([]map[string]any{{"id": "fake", "name": "Fake", "command": "/t/nodes.test", "args": []string{"-test.run=^$"},
		"env": map[string]string{"PADDOCK_FAKE_ACP_AGENT": "1"}}})
	os.WriteFile(filepath.Join(share, "agents.json"), agents, 0o644)
	if out, err := dexec("sh", "-c", "mkdir -p /root/"+NodeDir+" /root/experiment && cp /t/agents.json /root/"+NodeDir+"/"); err != nil {
		t.Fatalf("prepare the container: %v\n%s", err, out)
	}

	// The Hub: its own PADDOCK_HOME and HOME, the fake agent (this test
	// binary) and a stand-in gateway.
	hubHome, hubUser := filepath.Join(tmp, "hub"), filepath.Join(tmp, "hubuser")
	sshDir := filepath.Join(hubUser, ".ssh")
	os.MkdirAll(hubHome, 0o700)
	os.MkdirAll(sshDir, 0o700)
	fakeEnv := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		fakeEnv[k] = v
	}
	hubAgents, _ := json.Marshal([]map[string]any{{"id": "fake", "name": "Fake", "command": acptest.Command(), "args": acptest.Args(), "env": fakeEnv}})
	os.WriteFile(filepath.Join(hubHome, "agents.json"), hubAgents, 0o600)
	blk, _ := ssh.MarshalPrivateKey(priv, "")
	os.WriteFile(filepath.Join(sshDir, "id_ed25519"), pem.EncodeToMemory(blk), 0o600)
	os.WriteFile(filepath.Join(sshDir, "config"), []byte("Host gpu-server\n  HostName 127.0.0.1\n  Port "+port+"\n  User root\n"), 0o600)
	gw := newGateway(t)
	os.WriteFile(filepath.Join(hubHome, "gateway.json"), []byte(fmt.Sprintf(`{"listen": %q}`, strings.TrimPrefix(gw.URL, "http://"))), 0o600)
	src, _ := filepath.Abs("../..")
	hubAPI := freeAddr(t)
	hub := exec.Command(bin, "agentd", "--listen", hubAPI)
	hub.Env = append(os.Environ(), "PADDOCK_HOME="+hubHome, "HOME="+hubUser, "SSH_AUTH_SOCK=", "XDG_CONFIG_HOME=", "PADDOCK_SRC="+src)
	logf, _ := os.Create(filepath.Join(tmp, "hub.log"))
	hub.Stdout, hub.Stderr = logf, logf
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		hub.Process.Kill()
		hub.Wait()
		if t.Failed() {
			b, _ := os.ReadFile(filepath.Join(tmp, "hub.log"))
			t.Logf("hub log:\n%s", b)
			nl, _ := dexec("sh", "-c", "tail -n 200 /root/"+NodeDir+"/agentd.log")
			t.Logf("node log:\n%s", nl)
		}
	})
	r := agentd.NewRemote(hubAPI)
	eventually(t, 30*time.Second, "hub agentd", func() bool { return r.Ping(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	var st Status
	if err := r.Do(ctx, "POST", "/v1/nodes", AddRequest{Host: "gpu-server", Trust: fp}, &st); err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusOnline || st.Info == nil || st.Info.OS != "linux" {
		t.Fatalf("node status %+v", st)
	}
	hubDir := filepath.Join(tmp, "laptop")
	os.MkdirAll(hubDir, 0o755)
	control := filepath.Join(share, "drop")
	return &crossEnv{
		mode: "docker " + image, r: r, node: "gpu-server", nodeOS: "linux", nodeDir: "/root/experiment", hubDir: hubDir,
		nodeFile: func(p string) (string, error) { return dexec("cat", p) },
		nodeHas: func(local string) bool {
			out, _ := dexec("env", "-u", "SSHTEST_SERVE", "SSHTEST_GET=http://127.0.0.1:3546/v1/sessions/"+local, "/t/nodes.test", "-test.run=^$")
			return strings.HasPrefix(out, "200")
		},
		drop:  func() { os.WriteFile(control, nil, 0o644) },
		allow: func() { os.Remove(control) },
	}
}

// dockerImage picks a local Linux image with /bin/sh (PADDOCK_DOCKER_IMAGE,
// else ubuntu:24.04 or alpine:3, pulling alpine:3 if neither is there).
func dockerImage(t *testing.T) string {
	cands := []string{"ubuntu:24.04", "alpine:3"}
	if img := os.Getenv("PADDOCK_DOCKER_IMAGE"); img != "" {
		cands = []string{img}
	}
	for _, img := range cands {
		if exec.Command("docker", "image", "inspect", img).Run() == nil {
			return img
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	img := cands[len(cands)-1]
	if out, err := exec.CommandContext(ctx, "docker", "pull", img).CombinedOutput(); err != nil {
		t.Logf("docker pull %s: %v\n%s", img, err, out)
		return ""
	}
	return img
}
