package nodes

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"paddock/internal/nodes/sshtest"
)

// A host that takes only a password: the password is used once to
// install the Hub's key, then the key alone gets in.
func TestPasswordInstallsHubKey(t *testing.T) {
	userKey, priv := sshtest.NewKey()
	_ = userKey // not authorized on the server
	srv, err := sshtest.Start("")
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	home := t.TempDir()
	srv.Env = []string{"HOME=" + home}
	srv.Password = "hunter2"
	srv.AuthorizedKeys = filepath.Join(home, ".ssh", "authorized_keys")
	dir := sshSetup(t, "box", srv, priv)
	trust := ssh.FingerprintSHA256(srv.HostKey.PublicKey())
	ctx := context.Background()

	h := &Hub{opts: HubOptions{Home: t.TempDir()}}
	key, err := h.sshKey()
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := h.sshKey(); again != key {
		t.Fatal("sshKey must be stable")
	}

	var ae *AuthError
	if _, err := dialSSH(ctx, dir, "box", trust, sshCreds{Key: key}); !errors.As(err, &ae) || ae.Tried {
		t.Fatalf("keys only: want AuthError asking for a password, got %v", err)
	}
	if _, err := dialSSH(ctx, dir, "box", "", sshCreds{Key: key, Password: "nope"}); !errors.As(err, &ae) || !ae.Tried {
		t.Fatalf("wrong password: want refused AuthError, got %v", err)
	}
	c, err := dialSSH(ctx, dir, "box", "", sshCreds{Key: key, Password: "hunter2"})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 { // installing twice adds one line
		if err := installKey(c, key.PublicKey()); err != nil {
			t.Fatal(err)
		}
	}
	c.Close()
	b, _ := os.ReadFile(srv.AuthorizedKeys)
	if n := strings.Count(string(b), "paddock-hub"); n != 1 {
		t.Fatalf("authorized_keys has %d Paddock keys:\n%s", n, b)
	}
	c, err = dialSSH(ctx, dir, "box", "", sshCreds{Key: key})
	if err != nil {
		t.Fatalf("key alone after install: %v", err)
	}
	c.Close()

	// A new Hub value reads the same key back from disk.
	h2 := &Hub{opts: h.opts}
	k2, err := h2.sshKey()
	if err != nil || string(k2.PublicKey().Marshal()) != string(key.PublicKey().Marshal()) {
		t.Fatalf("reload: %v", err)
	}
}
