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
	"time"
)

// An agent on its own is offered only the tools that need no teammate;
// once agentd says it is in a team the server tells the client to list
// again and offers them all.
func TestSoloThenTeam(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Tool string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b.Tool != ToolsetCall {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(Text(SetSolo))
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
	for _, want := range []string{"present", "request_mode", "generate_image", "vision", "web_search", "web_fetch"} {
		if !got[want] {
			t.Errorf("solo: %s missing", want)
		}
	}
	for name := range teamOnly {
		if got[name] {
			t.Errorf("solo: %s offered", name)
		}
	}
	if len(c.Tools) != len(ToolsOf(SetSolo, false)) {
		t.Errorf("solo tools %d", len(c.Tools))
	}

	// The watch, in process (the server above asks every 10 s).
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var mu sync.Mutex
	set, cur := SetSolo, SetSolo
	changed := make(chan struct{}, 1)
	go watchSet(func() string { mu.Lock(); defer mu.Unlock(); return set }, 20*time.Millisecond, func(s string) {
		mu.Lock()
		cur = s
		mu.Unlock()
		changed <- struct{}{}
	})
	tools := func() []Tool { mu.Lock(); defer mu.Unlock(); return ToolsOf(cur, false) }
	go func() {
		_ = ServeDynamic(context.Background(), inR, outW, "paddock", "t", tools,
			func(context.Context, string, json.RawMessage) (Result, error) { return Text("ok"), nil }, changed)
	}()
	out := bufio.NewReader(outR)
	read := func() rpcMsg {
		line, err := out.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var m rpcMsg
		_ = json.Unmarshal(line, &m)
		return m
	}
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`)
	if m := read(); !strings.Contains(string(m.Result), `"listChanged":true`) || !strings.Contains(string(m.Result), "present shows") {
		t.Errorf("initialize: %s", m.Result)
	}
	mu.Lock()
	set = SetTeam
	mu.Unlock()
	if m := read(); m.Method != "notifications/tools/list_changed" {
		t.Fatalf("no list_changed: %+v", m)
	}
	fmt.Fprintln(inW, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	var tl struct{ Tools []Tool }
	_ = json.Unmarshal(read().Result, &tl)
	if len(tl.Tools) != len(ToolsOf(SetTeam, false)) {
		t.Errorf("team tools %d, want %d", len(tl.Tools), len(ToolsOf(SetTeam, false)))
	}
	inW.Close()
}
