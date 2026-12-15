package nodes

import (
	"context"
	"errors"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/nodes/sshtest"
)

// An idle node is not read every few seconds: the Hub follows its change
// stream, and reads its sessions and approvals after a change (its info
// every nodeQuietEvery).
func TestNodeQuiet(t *testing.T) {
	node := startNode(t)
	client, priv := sshtest.NewKey()
	srv, err := sshtest.Start("", client.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	dir := sshSetup(t, "Quiet-Box", srv, priv)
	hub := startHub(t, dir, node.port())
	ctx := context.Background()
	_, err = hub.h.AddSSHPassword(ctx, "Quiet-Box", "", "", "")
	var uh *UnknownHostError
	if !errors.As(err, &uh) {
		t.Fatalf("want unknown host first: %v", err)
	}
	if _, err := hub.h.AddSSHPassword(ctx, "Quiet-Box", "", uh.Fingerprint, ""); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "node online", func() bool {
		for _, mc := range hub.h.Machines() {
			if mc.Name == "quiet-box" && mc.Online {
				return true
			}
		}
		return false
	})
	time.Sleep(time.Second) // the first reads
	node.reqs.take()
	time.Sleep(6 * time.Second) // before: 2 reads × 3 requests
	idle := node.reqs.take()
	n := 0
	for k, c := range idle {
		if k != "GET /v1/changes" {
			n += c
		}
	}
	if n > 0 {
		t.Fatalf("an idle node was read %d times in 6 s: %v", n, idle)
	}
	node.m.Changed(agentd.ChangeMeta)
	waitFor(t, "the node's sessions read after its change", func() bool {
		return node.reqs.take()["GET /v1/sessions"] > 0
	})
}
