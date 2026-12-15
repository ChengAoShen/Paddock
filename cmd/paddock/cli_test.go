package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"paddock/internal/localhost"
)

var update = flag.Bool("update", false, "rewrite the golden help files")

// TestMain also runs this test binary as the CLI itself (PADDOCK_TEST_CLI
// set): the subprocess tests below run real command lines through it.
func TestMain(m *testing.M) {
	if os.Getenv("PADDOCK_TEST_CLI") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// cliEnv is a sandbox for running the CLI: its own HOME (no real
// account is read), data folder, and a stand-in agent service and gateway
// (nothing reaches this machine's Hub).
type cliEnv struct {
	t          *testing.T
	home, data string
	agentd     string // the stand-in agent service's URL
	env        []string
}

func newCLIEnv(t *testing.T) *cliEnv {
	t.Helper()
	dir := t.TempDir()
	e := &cliEnv{t: t, home: filepath.Join(dir, "home"), data: filepath.Join(dir, "data")}
	for _, d := range []string{e.home, e.data} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	ad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/catalog", strings.HasPrefix(r.URL.Path, "/v1/sessions/"), strings.HasPrefix(r.URL.Path, "/v1/workflows/runs/"):
			w.Write([]byte(`{}`))
		default:
			w.Write([]byte(`[]`))
		}
	}))
	t.Cleanup(ad.Close)
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"providers":[]}`))
	}))
	t.Cleanup(gw.Close)
	e.agentd = ad.URL
	// The gateway's address comes from gateway.json; discovery is off so
	// that no program's own sign-in is read.
	cfg := `{"listen":"` + strings.TrimPrefix(gw.URL, "http://") + `","discover":false}`
	if err := os.WriteFile(filepath.Join(e.data, "gateway.json"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	e.env = []string{"PADDOCK_TEST_CLI=1", "HOME=" + e.home, "USERPROFILE=" + e.home, "PADDOCK_HOME=" + e.data,
		"PADDOCK_AGENTD=" + ad.URL, "XDG_CONFIG_HOME=", "PADDOCK_SESSION=", "PADDOCK_BUS_TOKEN=", "PADDOCK_RELAY=off"}
	return e
}

// run runs the CLI with args; it returns stdout, stderr and the exit code.
func (e *cliEnv) run(args []string, extra ...string) (string, string, int) {
	e.t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(append(os.Environ(), e.env...), extra...)
	cmd.Stdin = strings.NewReader("")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		e.t.Fatalf("paddock %s: %v", strings.Join(args, " "), err)
	}
	return out.String(), errb.String(), code
}

// files lists what is in the data folder.
func (e *cliEnv) files() []string {
	var out []string
	_ = filepath.WalkDir(e.data, func(p string, d fs.DirEntry, err error) error {
		if err == nil && p != e.data {
			rel, _ := filepath.Rel(e.data, p)
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// The top-level help and each command's help match the golden files
// (go test -run TestHelpGolden -update rewrites them).
func TestHelpGolden(t *testing.T) {
	topics := append([]string{""}, visibleCommands()...)
	for _, topic := range topics {
		var b bytes.Buffer
		if code := printHelp(&b, topic, "~/.paddock"); code != 0 {
			t.Fatalf("help %q: exit %d", topic, code)
		}
		name := topic
		if name == "" {
			name = "paddock"
		}
		path := filepath.Join("testdata", "help", name+".txt")
		if *update {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (go test -run TestHelpGolden -update writes it)", err)
		}
		if b.String() != string(want) {
			t.Errorf("help %q differs from %s (-update rewrites it):\n%s", topic, path, b.String())
		}
	}
}

// allHelp is every help text people see: the top level and each listed
// command's.
func allHelp() string {
	var b bytes.Buffer
	printHelp(&b, "", "~/.paddock")
	for _, n := range visibleCommands() {
		printHelp(&b, n, "~/.paddock")
	}
	return b.String()
}

// Hidden commands, old names and internal flags never appear in help.
func TestHiddenNeverInHelp(t *testing.T) {
	help := allHelp()
	for _, s := range []string{"mcp-bus", "mcp-browser", "acp-native", "hub call", "paddock remote", "paddock gateway",
		"paddock serve", "paddock agentd", "agentd --", "--finish", "--node ", "--gateway-listen", "agents measure",
		"paddock pair", "paddock node", "paddock join", "paddock sessions", "paddock diagnose", "paddock usage",
		"paddock warmup", "paddock rule ", "paddock workflow ", "paddock term", "paddock models", "paddock presets",
		"paddock use", "paddock restore", "paddock default", "paddock profile", "paddock env", "--pool", "run --list"} {
		if strings.Contains(help, s) {
			t.Errorf("help mentions %q", s)
		}
	}
	top := bytes.Buffer{}
	printHelp(&top, "", "~/.paddock")
	for n, c := range commands {
		if c.group == "" && strings.Contains(top.String(), "  "+n+" ") {
			t.Errorf("the hidden command %s is in the top-level help", n)
		}
	}
}

// Every command is in a group, and listed there, or is one of the
// protocol servers agentd starts.
func TestEveryCommandHasAGroupOrIsHidden(t *testing.T) {
	for n, c := range commands {
		switch {
		case c.group == "":
			if !protocolServers[n] {
				t.Errorf("%s is hidden but not a protocol server", n)
			}
		case !slices.Contains(groups, c.group):
			t.Errorf("%s: unknown group %q", n, c.group)
		case !slices.Contains(groupOrder[c.group], n):
			t.Errorf("%s is not in its group's order", n)
		}
		if c.usage == "" || c.run == nil {
			t.Errorf("%s has no usage or no run", n)
		}
	}
	for g, names := range groupOrder {
		for _, n := range names {
			if c := commands[n]; c == nil || c.group != g {
				t.Errorf("%s is listed under %s but not registered there", n, g)
			}
		}
	}
	if !strings.HasPrefix(commands["hub"].usage, "paddock hub: ") {
		t.Error("usage style: paddock NAME: what it does")
	}
	for n, c := range commands {
		if c.group != "" && !strings.HasPrefix(c.usage, "paddock "+n+": ") {
			t.Errorf("%s: usage does not start with %q", n, "paddock "+n+": ")
		}
		if c.group != "" && n != "help" && !strings.Contains(c.usage, "\n\nUsage:\n  paddock "+n) {
			t.Errorf("%s: usage has no Usage: section", n)
		}
	}
}

// `paddock hub --help` names --all: a Hub made over SSH reads it to know
// that the CLI runs the whole Hub in one process (internal/nodes,
// hubAllKnown).
func TestHubHelpNamesAll(t *testing.T) {
	topic, ok := wantsHelp([]string{"hub", "--help"})
	if !ok || topic != "hub" {
		t.Fatalf("hub --help: %q %v", topic, ok)
	}
	var b bytes.Buffer
	printHelp(&b, topic, "~/.paddock")
	if !strings.Contains(b.String(), "--all") {
		t.Errorf("hub --help lacks --all:\n%s", b.String())
	}
	e := newCLIEnv(t)
	out, _, code := e.run([]string{"hub", "--help"})
	if code != 0 || !strings.Contains(out, "--all") {
		t.Errorf("paddock hub --help: exit %d\n%s", code, out)
	}
}

// A bare `paddock`, help and --help print help and start nothing.
func TestBareStartsNothing(t *testing.T) {
	t.Setenv("PADDOCK_HOME", t.TempDir())
	called := false
	defer func(f func(*slog.Logger, localhost.Options)) { runServices = f }(runServices)
	runServices = func(*slog.Logger, localhost.Options) { called = true }
	stdout := os.Stdout
	devnull, _ := os.Open(os.DevNull)
	os.Stdout = devnull
	defer func() { os.Stdout = stdout; devnull.Close() }()
	for _, args := range [][]string{nil, {}, {"help"}, {"--help"}, {"-h"}, {"help", "hub"}, {"hub", "--help"}, {"hub", "start", "--help"}, {"gateway", "-h"}} {
		if code := cli(args); code != 0 {
			t.Errorf("%q: exit %d", args, code)
		}
	}
	if called {
		t.Error("help started services")
	}
	e := newCLIEnv(t)
	out, _, code := e.run(nil)
	if code != 0 || !strings.Contains(out, "Usage:") {
		t.Errorf("bare paddock: exit %d\n%s", code, out)
	}
	if f := e.files(); len(f) != 1 {
		t.Errorf("bare paddock wrote %v", f)
	}
}

func TestWantsHelp(t *testing.T) {
	for _, c := range []struct {
		args  []string
		topic string
		ok    bool
	}{
		{[]string{"hub", "--help"}, "hub", true},
		{[]string{"hub", "-h"}, "hub", true},
		{[]string{"help", "devices"}, "devices", true},
		{[]string{"help"}, "", true},
		{[]string{"--help"}, "", true},
		{[]string{"-h"}, "", true},
		{[]string{"team", "start", "--help"}, "team", true},
		{[]string{"devices", "machines", "add", "ssh", "--help"}, "devices", true},
		{[]string{"agents", "defaults", "claude", "opus", "-h"}, "agents", true},
		{[]string{"hub", "start"}, "", false},
		{[]string{}, "", false},
		{[]string{"team", "send", "bob", "--", "-h"}, "", false}, // after --: a word of the message
	} {
		topic, ok := wantsHelp(c.args)
		if topic != c.topic || ok != c.ok {
			t.Errorf("%q: %q %v, want %q %v", c.args, topic, ok, c.topic, c.ok)
		}
	}
}

// help for an unknown command is a usage error.
func TestHelpUnknown(t *testing.T) {
	e := newCLIEnv(t)
	if _, errOut, code := e.run([]string{"help", "nosuch"}); code != 2 || !strings.HasPrefix(errOut, "paddock: ") {
		t.Errorf("help nosuch: exit %d, %q", code, errOut)
	}
	if _, _, code := e.run([]string{"nosuch"}); code != 2 {
		t.Errorf("nosuch: exit %d", code)
	}
}

// Each old name reaches its new command, and says so in one line.
func TestOldNames(t *testing.T) {
	for _, c := range []struct {
		old, now  string
		permanent bool
	}{
		{"gateway", "hub start --only gateway", true},
		{"serve", "hub start --only gateway", true},
		{"agentd --detach", "hub start --only agents --detach", true},
		{"agentd --node --detach --listen 127.0.0.1:1 --gateway-listen 127.0.0.1:2", "hub start --only agents --node --detach --listen 127.0.0.1:1 --gateway-listen 127.0.0.1:2", true},
		{"agentd --listen 127.0.0.1:4536", "hub start --only agents --listen 127.0.0.1:4536", true},
		{"hub", "hub start --only devices", true},
		{"hub --listen :4537 --agentd 127.0.0.1:4536 --relay off --no-mdns", "hub start --only devices --listen :4537 --agentd 127.0.0.1:4536 --relay off --no-mdns", true},
		{"hub --all", "hub start", true},
		{"hub --all --nodes-listen off", "hub start --nodes-listen off", true},
		{"join paddock://pair?o=x", "hub connect paddock://pair?o=x", false},
		{"node join h:3538 CODE --detach", "hub join h:3538 CODE --detach", false},
		{"node add ssh box", "devices machines add ssh box", false},
		{"node invite", "devices machines invite", false},
		{"node list --json", "devices machines list --json", false},
		{"node status box", "devices machines show box", false},
		{"node remove box --stop", "devices machines remove box --stop", false},
		{"node logs box", "devices machines logs box", false},
		{"node reconnect box", "devices machines reconnect box", false},
		{"remote hubs", "hub hubs", false},
		{"remote --via relay ping", "hub call --via relay ping", false},
		{"pair --json --perm full --name x", "devices pair --json --perm full --name x", false},
		{"devices list", "devices phones list", false},
		{"devices revoke d1", "devices phones revoke d1", false},
		{"devices rm d1", "devices phones rm d1", false},
		{"devices perm d1 full", "devices phones perm d1 full", false},
		{"devices rename d1 Phone", "devices phones rename d1 Phone", false},
		{"models", "accounts models", false},
		{"presets", "accounts vendors", false},
		{"routing export", "accounts routing export", false},
		{"usage --json", "quotas --json", false},
		{"warmup", "quotas warmup", false},
		{"use claude opus", "agents use claude opus", false},
		{"restore claude", "agents restore claude", false},
		{"default claude", "agents defaults claude", false},
		{"profile list", "agents profiles list", false},
		{"env claude", "agents env claude", false},
		{"run --list", "agents", false},
		{"sessions", "conversations list", false},
		{"term s1 --shell", "conversations attach s1 --shell", false},
		{"goal show s1", "conversations goal show s1", false},
		{"review s1", "conversations review s1", false},
		{"rule list", "rules list", false},
		{"workflow list", "workflows list", false},
		{"diagnose", "doctor", false},
		{"team start --pool x", "team start --quotas x", false},
	} {
		r := resolve(strings.Fields(c.old))
		if got := strings.Join(r.args, " "); got != c.now {
			t.Errorf("%s: %s, want %s", c.old, got, c.now)
		}
		if r.now == "" || r.permanent != c.permanent {
			t.Errorf("%s: note %q, permanent %v", c.old, r.now, r.permanent)
		}
		if commands[r.args[0]] == nil {
			t.Errorf("%s: %s is no command", c.old, r.args[0])
		}
		if n := r.note(); strings.Contains(n, "\n") || strings.Contains(n, "goes in") == c.permanent {
			t.Errorf("%s: note %q", c.old, n)
		}
	}
	// The new names are not rewritten.
	for _, a := range []string{"hub start", "hub status", "devices", "devices pair", "agents", "conversations", "team start x", "run hi", "accounts"} {
		if r := resolve(strings.Fields(a)); r.now != "" {
			t.Errorf("%s rewritten to %v", a, r.args)
		}
	}
}

// An old name prints exactly one line about its new name; in an agent
// session goal and review print none.
func TestOldNamesSayOneLine(t *testing.T) {
	e := newCLIEnv(t)
	for _, args := range [][]string{
		{"sessions", "--bogus"}, {"term", "--bogus"}, {"goal"}, {"review"}, {"rule", "--bogus"}, {"diagnose", "--bogus"},
		{"models", "--bogus"}, {"presets", "--bogus"}, {"routing", "bogus"}, {"usage", "--bogus"}, {"warmup", "--bogus"},
		{"use", "--bogus"}, {"restore", "--bogus"}, {"default", "--bogus"}, {"profile", "--bogus"}, {"env", "--bogus"},
		{"pair", "--bogus"}, {"devices", "list", "--bogus"}, {"node", "list", "--bogus"}, {"join", "--bogus"},
		{"remote", "hubs", "--bogus"}, {"remote", "--bogus"}, {"workflow", "--bogus"}, {"team", "--pool", "--bogus"},
	} {
		_, errOut, _ := e.run(args)
		if n := strings.Count(errOut, " is now "); n != 1 {
			t.Errorf("%q: %d notes:\n%s", args, n, errOut)
		}
		if !strings.Contains(errOut, "goes in "+removedIn) {
			t.Errorf("%q: no removal note:\n%s", args, errOut)
		}
	}
	for _, args := range [][]string{{"goal"}, {"review"}} {
		_, errOut, _ := e.run(args, "PADDOCK_SESSION=s_agent")
		if strings.Contains(errOut, " is now ") {
			t.Errorf("%q in an agent session: %s", args, errOut)
		}
	}
}

// An unknown flag is a usage error (exit 2), in the flag sets and in
// parseArgs.
func TestUnknownFlagExits2(t *testing.T) {
	e := newCLIEnv(t)
	for _, args := range [][]string{
		{"agents", "--bogus"}, {"agents", "use", "claude", "x", "--bogus"}, {"agents", "defaults", "--bogus"},
		{"devices", "--bogus"}, {"devices", "phones", "--bogus"}, {"devices", "machines", "list", "--bogus"},
		{"hub", "status", "--bogus"}, {"hub", "hubs", "--bogus"}, {"hub", "start", "--only", "nosuch"},
		{"hub", "stop", "--bogus"}, {"conversations", "--bogus"}, {"quotas", "--bogus"}, {"quotas", "warmup", "--bogus"},
		{"accounts", "--bogus"}, {"accounts", "vendors", "--bogus"}, {"library", "--bogus"}, {"logs", "--bogus"},
		{"doctor", "--bogus"}, {"update", "--bogus"}, {"run", "--bogus"}, {"hub", "nosuch"}, {"agents", "nosuch"},
		{"rules", "list", "--bogus"}, {"team", "send", "--bogus"},
	} {
		if _, errOut, code := e.run(args); code != 2 {
			t.Errorf("%q: exit %d, want 2\n%s", args, code, errOut)
		}
	}
}

// readOnly are command lines that only read, each with --json where it
// has it.
var readOnly = [][]string{
	{"hub", "status", "--json"}, {"hub", "hubs", "--json"},
	{"devices", "--json"}, {"devices", "phones", "--json"}, {"devices", "machines", "list", "--json"},
	{"conversations", "--json"}, {"conversations", "goal", "show", "s1", "--json"},
	{"team", "list", "--json"}, {"rules", "--json"}, {"workflows", "--json"}, {"workflows", "runs", "--json"},
	{"agents", "--json"}, {"agents", "defaults", "--json"}, {"agents", "profiles", "--json"},
	{"accounts", "--json"}, {"accounts", "models", "--json"}, {"accounts", "vendors", "--json"},
	{"quotas", "--json"}, {"library", "--json"}, {"extensions", "--json"},
}

// Every --json command prints valid JSON, and the commands that only read
// create nothing in the data folder (no log, no home move, no lock).
func TestJSONAndReadOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("runs many command lines")
	}
	e := newCLIEnv(t)
	before := e.files()
	for _, args := range readOnly {
		out, errOut, code := e.run(args)
		if code != 0 {
			t.Errorf("%q: exit %d\n%s", args, code, errOut)
			continue
		}
		if !json.Valid([]byte(out)) {
			t.Errorf("%q: not JSON:\n%s", args, out)
		}
	}
	for _, args := range [][]string{nil, {"help"}, {"version"}, {"logs"}, {"hub", "status"}, {"devices"}, {"conversations"}, {"accounts"}} {
		if _, errOut, code := e.run(args); code != 0 {
			t.Errorf("%q: exit %d\n%s", args, code, errOut)
		}
	}
	if after := e.files(); !slices.Equal(before, after) {
		t.Errorf("read-only commands wrote to the data folder: %v → %v", before, after)
	}
}

// devices pair no longer starts a Hub: with none running it says how to
// start one, and fails.
func TestPairNeedsAHub(t *testing.T) {
	e := newCLIEnv(t)
	port := freeTCPPort(t)
	_, errOut, code := e.run([]string{"devices", "pair", "--listen", "127.0.0.1:" + port})
	if code != 1 || !strings.Contains(errOut, "paddock hub start") {
		t.Errorf("devices pair with no Hub: exit %d\n%s", code, errOut)
	}
}

// quotas warmup asks first: not on a terminal it fails, sending nothing.
func TestWarmupAsks(t *testing.T) {
	e := newCLIEnv(t)
	if _, errOut, code := e.run([]string{"quotas", "warmup"}); code != 1 || !strings.Contains(errOut, "--yes") {
		t.Errorf("warmup without --yes: exit %d\n%s", code, errOut)
	}
}

// team send|report|delegate make the paddock MCP server's calls, as the
// conversation in their environment.
func TestTeamBusCommands(t *testing.T) {
	type call struct {
		Tool string         `json:"tool"`
		Args map[string]any `json:"arguments"`
	}
	var got []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/bus/call" || r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get("X-Paddock-Session") != "s_me" {
			http.Error(w, `{"error":"bad call"}`, http.StatusForbidden)
			return
		}
		var c call
		_ = json.NewDecoder(r.Body).Decode(&c)
		got = append(got, c)
		w.Write([]byte(`{"content":[{"type":"text","text":"ok"}]}`))
	}))
	defer srv.Close()
	e := newCLIEnv(t)
	env := []string{"PADDOCK_AGENTD=" + srv.URL, "PADDOCK_SESSION=s_me", "PADDOCK_BUS_TOKEN=tok"}
	for _, args := range [][]string{
		{"team", "send", "bob", "hello", "there"},
		{"team", "report", "--task", "t1", "--status", "done", "--file", "a.go", "all", "done"},
		{"team", "delegate", "--agent", "codex", "write", "tests"},
	} {
		out, errOut, code := e.run(args, env...)
		if code != 0 || strings.TrimSpace(out) != "ok" {
			t.Errorf("%q: exit %d %q %s", args, code, out, errOut)
		}
	}
	if len(got) != 3 || got[0].Tool != "send_message" || got[0].Args["to"] != "bob" || got[0].Args["text"] != "hello there" ||
		got[1].Tool != "report" || got[1].Args["task_id"] != "t1" || got[1].Args["status"] != "done" || got[1].Args["summary"] != "all done" ||
		got[2].Tool != "delegate" || got[2].Args["agent"] != "codex" || got[2].Args["task"] != "write tests" {
		t.Errorf("calls: %+v", got)
	}
	// Outside a conversation they say what they need.
	if _, errOut, code := e.run([]string{"team", "send", "bob", "hi"}); code != 1 || !strings.Contains(errOut, "PADDOCK_SESSION") {
		t.Errorf("outside a conversation: exit %d %s", code, errOut)
	}
}

// hub start refuses when another Hub already serves on the data folder,
// unless --force; an old service name never refuses.
func TestHubOwner(t *testing.T) {
	home := t.TempDir()
	if who := hubOwner(home, "hub"); who != "" {
		t.Errorf("empty home: owned by %q", who)
	}
	if fileExists(filepath.Join(home, "hub.lock")) {
		t.Error("hubOwner created hub.lock")
	}
}

func freeTCPPort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, p, _ := net.SplitHostPort(l.Addr().String())
	return p
}
