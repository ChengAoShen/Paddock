package nodes

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"paddock/internal/agentd"
	"paddock/internal/nodes/sshtest"
)

// dockerHelper runs this test binary's helper modes inside the container:
// SSHTEST_SERVE serves the test SSH server (it stands in for sshd),
// SSHTEST_GET fetches a URL (from inside the node).
func dockerHelper() bool {
	if addr := os.Getenv("SSHTEST_SERVE"); addr != "" {
		key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(os.Getenv("SSHTEST_AUTH")))
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		srv, err := sshtest.Start(addr, key)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("HOSTKEY", ssh.FingerprintSHA256(srv.HostKey.PublicKey()))
		// SSHTEST_CONTROL names a file: while it exists the server drops
		// every connection and refuses new ones (a network failure).
		ctl := os.Getenv("SSHTEST_CONTROL")
		for dropped := false; ; time.Sleep(100 * time.Millisecond) {
			if ctl == "" {
				continue
			}
			_, err := os.Stat(ctl)
			switch {
			case err == nil && !dropped:
				srv.DropAll()
				dropped = true
			case err != nil && dropped:
				srv.Allow()
				dropped = false
			}
		}
	}
	if u := os.Getenv("SSHTEST_GET"); u != "" {
		res, err := http.Get(u)
		if err != nil {
			fmt.Println("ERR", err)
			os.Exit(1)
		}
		b, _ := io.ReadAll(res.Body)
		fmt.Println(res.StatusCode, string(b))
		return true
	}
	return false
}

// TestDockerLinuxNode adds a Linux container as an SSH node: the Hub
// detects linux/<arch>, cross-compiles paddock from source, uploads and
// starts it there, then runs a session on it. Set PADDOCK_DOCKER=1 (and
// PADDOCK_DOCKER_IMAGE to a local image with /bin/sh; default ubuntu:24.04).
func TestDockerLinuxNode(t *testing.T) {
	if os.Getenv("PADDOCK_DOCKER") == "" || testing.Short() {
		t.Skip("set PADDOCK_DOCKER=1 to run (needs docker)")
	}
	image := os.Getenv("PADDOCK_DOCKER_IMAGE")
	if image == "" {
		image = "ubuntu:24.04"
	}
	if exec.Command("docker", "image", "inspect", image).Run() != nil {
		t.Skipf("image %s is not available locally", image)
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
		"-e", "SSHTEST_SERVE=0.0.0.0:2222", "-e", "SSHTEST_AUTH="+auth, image, "/t/nodes.test", "-test.run=^$").CombinedOutput()
	if err != nil {
		t.Fatalf("docker run: %v\n%s", err, out)
	}
	ctr := strings.TrimSpace(string(out))
	defer exec.Command("docker", "rm", "-f", ctr).Run()
	var fp string
	waitFor(t, "ssh server in the container", func() bool {
		logs, _ := exec.Command("docker", "logs", ctr).CombinedOutput()
		if _, after, ok := strings.Cut(string(logs), "HOSTKEY "); ok {
			fp = strings.Fields(after)[0]
			return true
		}
		return false
	})
	pout, _ := exec.Command("docker", "port", ctr, "2222/tcp").Output()
	port := portStr(strings.TrimSpace(strings.Split(string(pout), "\n")[0]))
	dexec := func(args ...string) string {
		out, err := exec.Command("docker", append([]string{"exec", ctr}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker exec %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	agents, _ := json.Marshal([]map[string]any{{"id": "fake", "name": "Fake", "command": "/t/nodes.test", "args": []string{"-test.run=^$"},
		"env": map[string]string{"PADDOCK_FAKE_ACP_AGENT": "1"}}})
	os.WriteFile(filepath.Join(share, "agents.json"), agents, 0o644)
	dexec("sh", "-c", "mkdir -p /root/"+NodeDir+" /root/project && cp /t/agents.json /root/"+NodeDir+"/")

	hubHome, hubUser := filepath.Join(tmp, "hub"), filepath.Join(tmp, "hubuser")
	sshDir := filepath.Join(hubUser, ".ssh")
	os.MkdirAll(hubHome, 0o700)
	os.MkdirAll(sshDir, 0o700)
	blk, _ := ssh.MarshalPrivateKey(priv, "")
	os.WriteFile(filepath.Join(sshDir, "id_ed25519"), pem.EncodeToMemory(blk), 0o600)
	os.WriteFile(filepath.Join(sshDir, "config"), []byte("Host linuxbox\n  HostName 127.0.0.1\n  Port "+port+"\n  User root\n"), 0o600)
	gw := newGateway(t)
	os.WriteFile(filepath.Join(hubHome, "gateway.json"), []byte(fmt.Sprintf(`{"listen": %q}`, strings.TrimPrefix(gw.URL, "http://"))), 0o600)
	src, _ := filepath.Abs("../..")
	hubAPI := freeAddr(t)
	hub := exec.Command(bin, "agentd", "--listen", hubAPI)
	gocache, _ := exec.Command("go", "env", "GOMODCACHE", "GOCACHE", "GOPATH").Output()
	gv := strings.Fields(string(gocache))
	hub.Env = append(os.Environ(), "PADDOCK_HOME="+hubHome, "HOME="+hubUser, "SSH_AUTH_SOCK=", "XDG_CONFIG_HOME=", "PADDOCK_SRC="+src,
		"GOMODCACHE="+gv[0], "GOCACHE="+gv[1], "GOPATH="+gv[2])
	logf, _ := os.Create(filepath.Join(tmp, "hub.log"))
	hub.Stdout, hub.Stderr = logf, logf
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		hub.Process.Kill()
		hub.Wait()
		if t.Failed() {
			b, _ := os.ReadFile(filepath.Join(tmp, "hub.log"))
			t.Logf("hub log:\n%s", b)
		}
	}()
	r := agentd.NewRemote(hubAPI)
	waitFor(t, "hub agentd", func() bool { return r.Ping(context.Background()) })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	var st Status
	if err := r.Do(ctx, "POST", "/v1/nodes", AddRequest{Host: "linuxbox", Trust: fp}, &st); err != nil {
		t.Fatal(err)
	}
	if st.Status != StatusOnline || st.Info == nil || st.Info.OS != "linux" || st.Info.Arch != runtime.GOARCH {
		t.Fatalf("status %+v", st)
	}
	meta, err := r.Create(ctx, agentd.CreateRequest{Agent: "fake", Node: "linuxbox", Dir: "/root/project", Prompt: &agentd.PromptRequest{Text: "work"}})
	if err != nil {
		t.Fatal(err)
	}
	ch, _ := r.Events(ctx, meta.ID, 0)
	text := runTurn(t, ch, func(a agentd.Approval) { _ = r.Answer(ctx, a.ID, "allow") })
	if !strings.Contains(text, "permission: yes") {
		t.Fatalf("text %q", text)
	}
	if got := dexec("cat", "/root/project/hello.txt"); !strings.HasPrefix(got, "hi") {
		t.Fatalf("hello.txt %q", got)
	}
	if got := dexec("env", "-u", "SSHTEST_SERVE", "SSHTEST_GET=http://127.0.0.1:3535/v1/models", "/t/nodes.test", "-test.run=^$"); !strings.HasPrefix(got, "200") {
		t.Fatalf("gateway from the container: %s", got)
	}
	if !gw.saw("/v1/models linuxbox") {
		t.Fatalf("gateway did not see the node: %v", gw.seen)
	}
}
