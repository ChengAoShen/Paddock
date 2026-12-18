package claude

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paddock/internal/acp"
)

// When the client can't answer a rule check (an error, a timeout), the
// call is refused only if a reject rule could reach the session, as the
// launch or the client's last answer said; otherwise it goes on.
func TestRuleCheckFailureRefusesOnlyWhenARuleCouldReach(t *testing.T) {
	fail := true
	ar, cw := io.Pipe()
	cr, aw := io.Pipe()
	t.Cleanup(func() { ar.Close(); cw.Close(); cr.Close(); aw.Close() })
	peer := acp.NewConn(cr, cw, acp.Handlers{Request: func(ctx context.Context, method string, params json.RawMessage) (any, error) {
		if fail {
			return nil, errors.New("agentd is away")
		}
		return acp.RuleCheckResponse{Reach: true}, nil
	}})
	_ = peer
	a := &agent{conn: acp.NewConn(ar, aw, acp.Handlers{})}
	s := &session{a: a, id: "s1"}
	in := json.RawMessage(`{"command":"ls"}`)
	if no, _ := s.ruleCheck(context.Background(), "t1", "Bash", in); no {
		t.Fatal("refused with no rule known to reach")
	}
	s.rulesReach.Store(true) // as the launch says (rulesReach)
	if no, msg := s.ruleCheck(context.Background(), "t2", "Bash", in); !no || msg != ruleCheckFailed {
		t.Fatalf("not refused: %v %q", no, msg)
	}
	fail = false
	s.rulesReach.Store(false)
	if no, _ := s.ruleCheck(context.Background(), "t3", "Bash", in); no || !s.rulesReach.Load() {
		t.Fatal("the client's answer that a rule could reach was not kept")
	}
	fail = true
	if no, _ := s.ruleCheck(context.Background(), "t4", "Bash", in); !no {
		t.Fatal("not refused after the client said a rule could reach")
	}
}

// Settings given as a file that can't be read are kept as given, not
// dropped for a hook file without them.
func TestPrintArgsKeepUnreadSettings(t *testing.T) {
	dir := t.TempDir()
	args := []string{"-p", "--settings", filepath.Join(dir, "missing.json")}
	if got := printArgs(args, dir, "http://127.0.0.1:1/h"); !slices.Equal(got, args) {
		t.Fatalf("args %q", got)
	}
	f := filepath.Join(dir, "mine.json")
	_ = os.WriteFile(f, []byte(`{"model":"x"}`), 0o600)
	got := printArgs([]string{"-p", "--settings", f}, dir, "http://127.0.0.1:1/h")
	if len(got) != 3 || got[2] == f {
		t.Fatalf("readable settings not merged: %q", got)
	}
	b, _ := os.ReadFile(got[2])
	if !strings.Contains(string(b), `"model"`) || !strings.Contains(string(b), "PreToolUse") {
		t.Fatalf("merged %s", b)
	}
}
