package nodes

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"paddock/internal/nodes/sshtest"
)

// testHost is an in-process SSH server whose commands run with HOME set
// to a directory of their own, and a client connected to it.
func testHost(t *testing.T) (*ssh.Client, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the test SSH server runs /bin/sh")
	}
	key, _ := sshtest.NewKey()
	srv, err := sshtest.Start("", key.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	home := t.TempDir()
	srv.Env = []string{"HOME=" + home}
	c, err := ssh.Dial("tcp", srv.Addr, &ssh.ClientConfig{User: "tester", Auth: []ssh.AuthMethod{ssh.PublicKeys(key)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c, home
}

// A CLI the system kills as it starts (as macOS does a binary whose
// signature it refuses) is told as that, not as `cd: Process exited with
// status 137`.
func TestStartKilledIsReadable(t *testing.T) {
	c, home := testHost(t)
	p := platform{OS: "darwin", Arch: "arm64"}
	if err := upload(c, p, "v1", []byte("#!/bin/sh\nkill -9 $$\n")); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, NodeDir, "bin", "paddock-v1")
	if _, err := os.Stat(bin); err != nil {
		t.Fatal("not uploaded:", err)
	}
	if runtime.GOOS == "darwin" {
		// a copy there already loses its quarantine too
		if out, err := exec.Command("xattr", "-w", "com.apple.quarantine", "0081;00000000;Safari;", bin).CombinedOutput(); err != nil {
			t.Fatalf("xattr: %v %s", err, out)
		}
		if err := upload(c, p, "v1", nil); err != nil {
			t.Fatal(err)
		}
		if out, _ := exec.Command("xattr", bin).Output(); strings.Contains(string(out), "quarantine") {
			t.Fatalf("still quarantined: %s", out)
		}
	}
	err := start(c, p, "v1", 1, 2)
	want := "The agent service was stopped by the system as it started (signal KILL). On a Mac this usually means its signature was refused."
	if err == nil || err.Error() != want {
		t.Fatalf("got %v\nwant %s", err, want)
	}

	// on Linux, without the Mac's reason; another failure names the step
	if err := start(c, platform{OS: "linux", Arch: "arm64"}, "v1", 1, 2); err == nil || strings.Contains(err.Error(), "Mac") || !strings.Contains(err.Error(), "signal KILL") {
		t.Fatalf("linux: %v", err)
	}
	if err := upload(c, p, "v2", []byte("#!/bin/sh\necho no such flag >&2\nexit 2\n")); err != nil {
		t.Fatal(err)
	}
	if err := start(c, p, "v2", 1, 2); err == nil || !strings.HasPrefix(err.Error(), "start the agent service: ") || !strings.Contains(err.Error(), "no such flag") {
		t.Fatalf("failed start: %v", err)
	}
}
