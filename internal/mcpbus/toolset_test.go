package mcpbus

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
)

// An agent that starts on its own is offered the tools that need no
// teammate and team; the list stays the same when agentd later says it is
// in a team (no list_changed, nothing added), and team runs the team
// tools by name.
func TestSoloToolsStay(t *testing.T) {
	var mu sync.Mutex
	set := SetSolo
	var forwarded []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Tool      string
			Arguments json.RawMessage
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		mu.Lock()
		defer mu.Unlock()
		if b.Tool == ToolsetCall {
			_ = json.NewEncoder(w).Encode(Text(set))
			return
		}
		forwarded = append(forwarded, b.Tool+" "+string(b.Arguments))
		_ = json.NewEncoder(w).Encode(Text("ok " + b.Tool))
	}))
	defer srv.Close()
	env := []string{"MCPBUS_TEST_SERVER=1", EnvURL + "=" + srv.URL, EnvSession + "=s1", EnvToken + "=tok"}
	c, err := Dial(context.Background(), os.Args[0], []string{"-test.run=^$"}, env)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	got := map[string]bool{}
	for _, x := range c.Tools {
		got[x.Name] = true
	}
	for _, want := range []string{"present", "brief", "request_mode", "generate_image", "vision", "web_search", "web_fetch", "delegate", "send_message", "team"} {
		if !got[want] {
			t.Errorf("solo: %s missing", want)
		}
	}
	for name := range teamOnly {
		if got[name] {
			t.Errorf("solo: %s offered", name)
		}
	}
	first := toolNames(c.Tools)
	if len(c.Tools) != len(ToolsOf(SetSolo, false)) {
		t.Errorf("solo tools %d", len(c.Tools))
	}

	// It joins a team: the list is the same.
	mu.Lock()
	set = SetTeam
	mu.Unlock()
	ctx := context.Background()
	r, err := c.Call(ctx, "team", map[string]any{"action": "list"})
	if err != nil || r.IsError {
		t.Fatalf("team list: %+v %v", r, err)
	}
	for _, want := range []string{"- report(status: done|failed|stuck|working, summary: string,", "- wait_for_message(", "- delegate(task: string, "} {
		if !strings.Contains(r.Joined(), want) {
			t.Errorf("team list lacks %q:\n%s", want, r.Joined())
		}
	}
	r, err = c.Call(ctx, "team", map[string]any{"action": "report", "args": map[string]any{"task_id": "t1", "status": "done", "summary": "ok"}})
	if err != nil || r.Joined() != "ok report" {
		t.Fatalf("team report: %+v %v", r, err)
	}
	if r, _ := c.Call(ctx, "team", map[string]any{"action": "present"}); !r.IsError {
		t.Errorf("team ran a tool that is not a team tool: %+v", r)
	}
	if r, _ := c.Call(ctx, "team", map[string]any{"action": "list_teammates"}); r.Joined() != "ok list_agents" {
		t.Errorf("old name: %+v", r)
	}
	if err := c.ListTools(ctx); err != nil || toolNames(c.Tools) != first {
		t.Errorf("tools changed: %s, was %s (%v)", toolNames(c.Tools), first, err)
	}
	select {
	case <-c.Changed:
		t.Error("list_changed sent")
	default:
	}
	mu.Lock()
	defer mu.Unlock()
	if len(forwarded) != 2 || forwarded[0] != `report {"status":"done","summary":"ok","task_id":"t1"}` {
		t.Errorf("forwarded %q", forwarded)
	}
}

// The server says its tools never change and gives the short solo
// instructions with the solo set.
func TestServeFixedList(t *testing.T) {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	go func() {
		_ = Serve(context.Background(), inR, outW, "paddock", "t", ToolsOf(SetSolo, false),
			func(context.Context, string, json.RawMessage) (Result, error) { return Text("ok"), nil })
	}()
	out := bufio.NewReader(outR)
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	line, err := out.ReadBytes('\n')
	if err != nil {
		t.Fatal(err)
	}
	var m rpcMsg
	_ = json.Unmarshal(line, &m)
	if !strings.Contains(string(m.Result), `"listChanged":false`) || !strings.Contains(string(m.Result), SoloInstructions[:30]) {
		t.Errorf("initialize: %s", m.Result)
	}
	inW.Close()
}

// Codex cuts a server's instructions after some 250 characters: a real run
// lost the line about brief at their end and wrote none.
func TestBriefSaidFirst(t *testing.T) {
	for _, x := range []string{SoloInstructions, Instructions} {
		if i := strings.Index(x, "call brief."); i < 0 || i > 150 {
			t.Errorf("brief is said at %d of %q", i, x)
		}
	}
}

// TestToolBudget measures what the bus tools cost each request: their
// JSON as tools/list sends it (each program wraps them a little more;
// docs/AGENTS.md has the numbers). A conversation that starts on its own
// pays for team (one small tool) rather than every team tool, and the
// browser is one tool for everyone.
func TestToolBudget(t *testing.T) {
	size := func(ts []Tool) int { b, _ := json.Marshal(ts); return len(b) }
	solo, team := size(ToolsOf(SetSolo, false)), size(ToolsOf(SetTeam, false))
	soloOwn, teamOwn := size(ToolsOf(SetSolo, true)), size(ToolsOf(SetTeam, true))
	tt, br := size([]Tool{teamTool}), size([]Tool{proxyTool})
	onlyTeam := team - (solo - tt) // the team tools a solo set leaves out
	t.Logf("solo %d B (own web %d), team %d B (own web %d); team tool %d B, the team tools it stands for %d B; browser %d B; instructions solo %d B, team %d B",
		solo, soloOwn, team, teamOwn, tt, onlyTeam, br, len(SoloInstructions), len(Instructions))
	for _, c := range []struct {
		name     string
		got, max int
	}{
		{"team tool", tt, 600},
		{"browser tool", br, 450},
		{"solo set", solo, 5300},
		{"team set", team, 9000},
		{"solo instructions", len(SoloInstructions), 310},
	} {
		if c.got > c.max {
			t.Errorf("%s is %d bytes, budget %d", c.name, c.got, c.max)
		}
	}
	if tt*6 > onlyTeam {
		t.Errorf("team tool %d B is not much smaller than the tools it stands for, %d B", tt, onlyTeam)
	}
}
