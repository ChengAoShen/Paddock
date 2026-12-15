package nodes

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
	"paddock/internal/nodes/sshtest"
)

// TestE2E runs real processes: a Hub (`paddock agentd`) that reaches a
// "node" over SSH (a test SSH server on loopback whose commands run with
// their own HOME), uploads and starts `paddock agentd --node` there, runs
// a fake ACP agent session on the node from the Hub, answers its
// permission request on the Hub, and checks the reverse tunnel to the
// Hub's gateway and team bus. `go test -short` skips it.
func TestE2E(t *testing.T) {
	if testing.Short() {
		t.Skip("builds paddock and runs real processes")
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "paddock")
	build := exec.Command("go", "build", "-o", bin, "paddock/cmd/paddock")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	hubHome, hubUser, nodeUser := filepath.Join(tmp, "hub"), filepath.Join(tmp, "hubuser"), filepath.Join(tmp, "nodeuser")
	for _, d := range []string{hubHome, hubUser, filepath.Join(nodeUser, NodeDir)} {
		os.MkdirAll(d, 0o700)
	}

	// The node machine: an SSH server whose commands get HOME=nodeUser.
	client, priv := sshtest.NewKey()
	srv, err := sshtest.Start("", client.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	srv.Env = []string{"HOME=" + nodeUser, "PADDOCK_HOME=", "XDG_CONFIG_HOME="}
	// The node's agents: the fake ACP agent (this test binary).
	fake := []map[string]any{{"id": "fake", "name": "Fake", "command": acptest.Command(), "args": acptest.Args(),
		"env": map[string]string{strings.Split(acptest.Env()[0], "=")[0]: "1"}}}
	b, _ := json.Marshal(fake)
	os.WriteFile(filepath.Join(nodeUser, NodeDir, "agents.json"), b, 0o600)

	// The Hub user's ssh setup and the Hub's gateway (a stand-in).
	sshDir := filepath.Join(hubUser, ".ssh")
	os.MkdirAll(sshDir, 0o700)
	blk, _ := ssh.MarshalPrivateKey(priv, "")
	os.WriteFile(filepath.Join(sshDir, "id_ed25519"), pem.EncodeToMemory(blk), 0o600)
	os.WriteFile(filepath.Join(sshDir, "config"), []byte(fmt.Sprintf("Host testnode\n  HostName 127.0.0.1\n  Port %d\n  User tester\n", srv.Port())), 0o600)
	gw := newGateway(t)
	os.WriteFile(filepath.Join(hubHome, "gateway.json"), []byte(fmt.Sprintf(`{"listen": %q}`, strings.TrimPrefix(gw.URL, "http://"))), 0o600)

	hubAPI, nodeAPI, nodeGW := freeAddr(t), freeAddr(t), freeAddr(t)
	env := append(os.Environ(), "PADDOCK_HOME="+hubHome, "HOME="+hubUser, "SSH_AUTH_SOCK=", "XDG_CONFIG_HOME=",
		"PADDOCK_NODE_PORT="+portStr(nodeAPI), "PADDOCK_NODE_GATEWAY_PORT="+portStr(nodeGW))
	var hubLog bytes.Buffer
	hub := exec.Command(bin, "hub", "start", "--only", "agents", "--listen", hubAPI)
	hub.Env, hub.Stdout, hub.Stderr = env, &hubLog, &hubLog
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	r := agentd.NewRemote(hubAPI)
	defer func() {
		_ = r.Do(context.Background(), "DELETE", "/v1/nodes/testnode?stop=1", nil, nil)
		hub.Process.Kill()
		hub.Wait()
		// In case the node's agentd outlived the removal.
		if b, err := os.ReadFile(filepath.Join(nodeUser, NodeDir, "agentd.log")); err == nil && t.Failed() {
			t.Logf("node log:\n%s", b)
		}
		if t.Failed() {
			t.Logf("hub log:\n%s", hubLog.String())
		}
	}()
	waitFor(t, "hub agentd", func() bool { return r.Ping(context.Background()) })

	cli := func(args ...string) string {
		cmd := exec.Command(bin, append(args, "--api", hubAPI)...)
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("paddock %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	fp := ssh.FingerprintSHA256(srv.HostKey.PublicKey())
	if out := cli("devices", "machines", "add", "ssh", "testnode", "--trust", fp); !strings.Contains(out, "added testnode") || !strings.Contains(out, "online") {
		t.Fatalf("add: %s", out)
	}
	var node Status
	if err := r.Do(context.Background(), "GET", "/v1/nodes/testnode", nil, &node); err != nil || node.Info == nil {
		t.Fatalf("node status %+v %v", node, err)
	}
	defer func() {
		if node.Info != nil && node.Info.PID > 0 {
			if p, err := os.FindProcess(node.Info.PID); err == nil {
				time.Sleep(200 * time.Millisecond)
				p.Kill()
			}
		}
	}()
	if _, err := os.Stat(filepath.Join(nodeUser, NodeDir, "bin", "paddock-"+node.Info.Version)); err != nil {
		t.Fatalf("agentd not uploaded to the node: %v", err)
	}
	if out := cli("devices", "machines", "list"); !strings.Contains(out, "testnode") || !strings.Contains(out, "online") || !strings.Contains(out, "fake") {
		t.Fatalf("list: %s", out)
	}

	// A session on the node, driven from the Hub's API.
	ctx := context.Background()
	work := filepath.Join(nodeUser, "project")
	os.MkdirAll(work, 0o755)
	meta, err := r.Create(ctx, agentd.CreateRequest{Agent: "fake", Node: "testnode", Dir: work, Prompt: &agentd.PromptRequest{Text: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(meta.ID, "testnode_") {
		t.Fatalf("meta %+v", meta)
	}
	ch, err := r.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	text := runTurn(t, ch, func(a agentd.Approval) {
		var list []agentd.Approval
		_ = r.Do(ctx, "GET", "/v1/approvals", nil, &list)
		if len(list) != 1 || list[0].ID != a.ID {
			t.Errorf("approvals on the hub: %+v", list)
		}
		if err := r.Answer(ctx, a.ID, "allow"); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(text, "permission: yes") {
		t.Fatalf("text %q", text)
	}
	if _, err := os.Stat(filepath.Join(work, "hello.txt")); err != nil {
		t.Fatal("the agent did not write on the node")
	}

	// The node's agents reach the Hub's gateway at their own loopback.
	res, err := http.Get("http://" + nodeGW + "/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if !gw.saw("/v1/models testnode") {
		t.Fatalf("gateway did not get the request through the reverse tunnel: %v", gw.seen)
	}

	// The team bus from the node (the real `paddock mcp-bus` there, through
	// the tunnel to the Hub's agentd).
	script := acptest.Script(acptest.Step{Tool: "send_message", Args: json.RawMessage(`{"to":"you","text":"hi from testnode"}`)})
	if err := r.Prompt(ctx, meta.ID, agentd.PromptRequest{Text: script}); err != nil {
		t.Fatal(err)
	}
	if text := runTurn(t, ch, func(agentd.Approval) {}); strings.Contains(text, "error") {
		t.Fatalf("bus call: %s", text)
	}
	waitFor(t, "bus message on the hub", func() bool {
		var in []struct {
			From string `json:"from"`
			Text string `json:"text"`
		}
		_ = r.Do(ctx, "GET", "/v1/inbox", nil, &in)
		for _, m := range in {
			if m.From == meta.ID && m.Text == "hi from testnode" {
				return true
			}
		}
		return false
	})
	if out := cli("node", "logs", "testnode", "-n", "50"); !strings.Contains(out, "node agentd listening") {
		t.Fatalf("logs: %s", out)
	}
}

func freeAddr(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func portStr(addr string) string { _, p, _ := net.SplitHostPort(addr); return p }
