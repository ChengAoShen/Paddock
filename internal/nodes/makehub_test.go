package nodes

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"paddock/internal/nodes/sshtest"
)

const fakeCLIEnv = "PADDOCK_TEST_FAKE_CLI"

// fakeCLI is this test binary standing in for the `paddock` CLI on a
// machine made the Hub (PADDOCK_TEST_FAKE_CLI=<gateway>,<agentd>,<hub>
// ports): gateway and hub listen on their ports, agentd --detach starts
// a listener in the background and returns once it serves, pair --json
// prints an offer. PADDOCK_TEST_FAKE_FAIL=hub makes the hub fail.
func fakeCLI() bool {
	ports := os.Getenv(fakeCLIEnv)
	if ports == "" || len(os.Args) < 2 {
		return false
	}
	var g, a, h int
	fmt.Sscanf(ports, "%d,%d,%d", &g, &a, &h)
	serve := func(ports ...int) {
		for _, port := range ports {
			ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			go func() {
				for {
					c, err := ln.Accept()
					if err != nil {
						return
					}
					c.Close()
				}
			}()
		}
		time.Sleep(30 * time.Second) // outlives the test
	}
	old := os.Getenv("PADDOCK_TEST_FAKE_OLD") == "1" // a CLI before `hub --all`
	switch os.Args[1] {
	case "gateway":
		serve(g)
	case "hub":
		rest := strings.Join(os.Args[2:], " ")
		if rest == "--help" {
			if old {
				fmt.Println("serve paired phones and laptops (LAN + relay)")
			} else {
				fmt.Println("serve paired phones and laptops (LAN + relay); --all runs the whole Hub")
			}
			return true
		}
		if os.Getenv("PADDOCK_TEST_FAKE_FAIL") == "hub" {
			fmt.Fprintln(os.Stderr, "hub: listen :3537: address already in use")
			os.Exit(1)
		}
		if rest == "--all" {
			if old {
				fmt.Fprintln(os.Stderr, "flag provided but not defined: -all")
				os.Exit(2)
			}
			serve(g, a, h)
		}
		serve(h)
	case "agentd-serve":
		serve(a)
	case "agentd":
		if len(os.Args) < 3 || os.Args[2] != "--detach" {
			os.Exit(2)
		}
		cmd := exec.Command(os.Args[0], "agentd-serve")
		if err := cmd.Start(); err != nil {
			os.Exit(1)
		}
		for i := 0; i < 100; i++ {
			if c, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", a)); err == nil {
				c.Close()
				fmt.Println("agentd running in the background")
				os.Exit(0)
			}
			time.Sleep(50 * time.Millisecond)
		}
		os.Exit(1)
	case "pair":
		args := strings.Join(os.Args[2:], " ")
		if !strings.Contains(args, "--json") || !strings.Contains(args, "--perm full") {
			os.Exit(2)
		}
		name := os.Args[len(os.Args)-1]
		fmt.Printf(`{"url":"paddock://pair?o=fake-%s","offer":"o1","expires":0}`+"\n", strings.ReplaceAll(name, " ", "_"))
	default:
		os.Exit(2)
	}
	return true
}

func freePort(t *testing.T) int {
	_, p, _ := net.SplitHostPort(freeAddr(t))
	var n int
	fmt.Sscan(p, &n)
	return n
}

// makeHubEnv is an SSH host (in process) with this test binary as its
// CLI, and a Hub that reaches it as "box".
func makeHubEnv(t *testing.T, fail string) (*Hub, *sshtest.Server) {
	return makeHubEnvOf(t, fail, false)
}

// makeHubEnvOf is makeHubEnv with a CLI older than `hub --all` (old).
func makeHubEnvOf(t *testing.T, fail string, old bool) (*Hub, *sshtest.Server) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the test SSH server runs /bin/sh")
	}
	client, priv := sshtest.NewKey()
	srv, err := sshtest.Start("", client.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	oldPorts, oldWait := hubPorts, hubStartWait
	hubPorts.Gateway, hubPorts.Agentd, hubPorts.Hub = freePort(t), freePort(t), freePort(t)
	hubStartWait = 3 * time.Second
	t.Cleanup(func() { hubPorts, hubStartWait = oldPorts, oldWait })
	srv.Env = []string{"HOME=" + t.TempDir(), fmt.Sprintf("%s=%d,%d,%d", fakeCLIEnv, hubPorts.Gateway, hubPorts.Agentd, hubPorts.Hub),
		"PADDOCK_TEST_FAKE_FAIL=" + fail, fmt.Sprintf("PADDOCK_TEST_FAKE_OLD=%d", map[bool]int{false: 0, true: 1}[old])}
	exe, _ := os.Executable()
	h := &Hub{opts: HubOptions{Home: t.TempDir(), SSHDir: sshSetup(t, "box", srv, priv),
		Binary: func(goos, goarch string, progress func(string)) (string, error) {
			progress("Getting Paddock for " + goos + "/" + goarch + "…")
			return exe, nil
		}}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return h, srv
}

// makeHub posts to /v1/nodes/make-hub and returns the status, the steps
// heard and the last line.
func makeHub(t *testing.T, h *Hub, req MakeHubRequest) (int, []HubStep, map[string]any) {
	t.Helper()
	mux := http.NewServeMux()
	h.routes(mux)
	b, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/nodes/make-hub", bytes.NewReader(b)))
	var steps []HubStep
	var last map[string]any
	sc := bufio.NewScanner(rec.Body)
	for sc.Scan() {
		var m map[string]any
		json.Unmarshal(sc.Bytes(), &m)
		if m["done"] == true || rec.Code != 200 {
			last = m
			continue
		}
		var s HubStep
		json.Unmarshal(sc.Bytes(), &s)
		steps = append(steps, s)
	}
	return rec.Code, steps, last
}

func TestMakeHubOverSSH(t *testing.T) {
	for _, old := range []bool{false, true} {
		t.Run(map[bool]string{false: "one process", true: "older CLI"}[old], func(t *testing.T) { testMakeHubOverSSH(t, old) })
	}
}

func testMakeHubOverSSH(t *testing.T, old bool) {
	h, srv := makeHubEnvOf(t, "", old)
	// an unknown host key is asked about first, as when adding a node
	code, _, last := makeHub(t, h, MakeHubRequest{Host: "box", Name: "Studio Mac"})
	if code != http.StatusConflict || last["fingerprint"] == "" {
		t.Fatalf("unknown host: %d %v", code, last)
	}
	fp := last["fingerprint"].(string)
	code, steps, last := makeHub(t, h, MakeHubRequest{Host: "box", Trust: fp, Name: "Studio Mac"})
	if code != 200 || last["error"] != nil {
		t.Fatalf("%d %v; steps %+v", code, last, steps)
	}
	if last["link"] != "paddock://pair?o=fake-Studio_Mac" {
		t.Fatalf("link %v", last["link"])
	}
	var seq []string
	for _, s := range steps {
		seq = append(seq, s.Step+":"+s.State)
	}
	want := "upload:running upload:running upload:done start:running start:done pair:running pair:done"
	if strings.Join(seq, " ") != want {
		t.Fatalf("steps %q, want %q", seq, want)
	}
	if !strings.HasPrefix(steps[1].Detail, "Getting Paddock for ") {
		t.Fatalf("no progress: %+v", steps[1])
	}
	// again: the services that serve are left alone
	if code, _, last := makeHub(t, h, MakeHubRequest{Host: "box", Name: "Studio Mac"}); code != 200 || last["link"] == nil {
		t.Fatalf("again: %d %v", code, last)
	}
	_ = srv
}

func TestMakeHubFailedStepSays(t *testing.T) {
	h, _ := makeHubEnv(t, "hub")
	code, _, last := makeHub(t, h, MakeHubRequest{Host: "box"})
	fp, _ := last["fingerprint"].(string)
	if code != http.StatusConflict {
		t.Fatalf("%d %v", code, last)
	}
	start := time.Now()
	code, steps, last := makeHub(t, h, MakeHubRequest{Host: "box", Trust: fp})
	if code != 200 {
		t.Fatalf("%d %v", code, last)
	}
	ls := steps[len(steps)-1]
	if ls.Step != "start" || ls.State != "failed" || !strings.Contains(ls.Error, "the Hub did not start") || !strings.Contains(ls.Error, "address already in use") {
		t.Fatalf("last step %+v", ls)
	}
	if e, _ := last["error"].(string); e != ls.Error || last["link"] != nil {
		t.Fatalf("last %v", last)
	}
	if time.Since(start) > 40*time.Second {
		t.Fatalf("took %v", time.Since(start))
	}
}
