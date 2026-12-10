package agentd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Switching a session to bypass while its requests wait answers them: the
// person is not still asked what the new mode allows. What the guard
// flags keeps waiting.
func TestBypassAnswersWaitingRequests(t *testing.T) {
	e := newPolicyEnv(t)
	meta, ch := e.start(t, CreateRequest{Agent: "fake"})
	if meta.PermissionMode != ModeAsk && meta.PermissionMode != "" {
		t.Fatalf("start mode %+v", meta)
	}
	switched := false
	text, res := turn(t, e.m, ch, meta.ID, permStep(bashPerm("make all")), func(a Approval) *AnswerRequest {
		if !switched {
			switched = true
			go func() {
				if _, err := e.m.SetMode(context.Background(), meta.ID, ModeSetRequest{Mode: "bypass"}); err != nil {
					t.Error(err)
				}
			}()
		}
		return nil // left for the mode to answer
	})
	if !switched || !strings.Contains(text, "perm: yes") || len(res) != 1 || !res[0].Auto || res[0].By != "bypass" {
		t.Fatalf("waiting request after bypass: %q %+v", text, res)
	}
	if l := e.m.Approvals(); len(l) != 0 {
		t.Errorf("still pending: %+v", l)
	}

	// A dangerous request stays with the person when the mode changes.
	meta2, ch2 := e.start(t, CreateRequest{Agent: "fake"})
	home, _ := os.UserHomeDir()
	switched = false
	text, res = turn(t, e.m, ch2, meta2.ID, permStep(bashPerm("rm -rf "+filepath.Join(home, "Documents"))), func(a Approval) *AnswerRequest {
		if !switched {
			switched = true
			if _, err := e.m.SetMode(context.Background(), meta2.ID, ModeSetRequest{Mode: "bypass"}); err != nil {
				t.Fatal(err)
			}
			if l := e.m.Approvals(); len(l) != 1 || len(l[0].Danger) == 0 {
				t.Fatalf("the dangerous request did not keep waiting: %+v", l)
			}
		}
		return &AnswerRequest{Decision: "reject"}
	})
	if !strings.Contains(text, "perm: no") || len(res) != 1 || res[0].Auto {
		t.Fatalf("dangerous: %q %+v", text, res)
	}
}
