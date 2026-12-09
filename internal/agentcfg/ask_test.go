package agentcfg

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The programs that changed files without asking are made to ask in
// Paddock's conversations only: Kimi by Paddock asking before its writes
// (nothing in its config: WritesUnasked), Pi by an extension its settings
// name (removed again by a restore), OpenCode by its session's
// environment.
func TestAskBeforeChanges(t *testing.T) {
	tg := Target{Model: "fake/gemini-2.5-pro", Base: base, Key: "paddock", Gateway: true}

	e := sandbox(t)
	kc := filepath.Join(e.Home, ".kimi-code", "config.toml")
	mine := "[[permission.ask]]\ntool = \"Bash\"\n"
	write(t, kc, mine)
	k := Find("kimi")
	if !k.WritesUnasked {
		t.Fatal("kimi: Paddock does not ask before its writes")
	}
	if _, err := Use(e, k, tg, false); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, kc)
	if strings.Contains(got, `"Write"`) || strings.Contains(got, `"Edit"`) || !strings.Contains(got, "[[permission.ask]]\ntool = \"Bash\"") {
		t.Fatalf("kimi:\n%s", got)
	}
	if _, err := Restore(e, k, false, false); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, kc); got != mine {
		t.Fatalf("kimi restored:\n%s", got)
	}

	p := Find("pi")
	if _, err := Use(e, p, tg, false); err != nil {
		t.Fatal(err)
	}
	ext := filepath.Join(e.Paddock, "agents", "pi", "paddock-ask.js")
	if js := readFile(t, ext); !strings.Contains(js, "PADDOCK_SESSION") || !strings.Contains(js, "ui.confirm") {
		t.Fatalf("pi extension:\n%s", js)
	}
	if s := readFile(t, p.Files(e).Config); !strings.Contains(s, "paddock-ask.js") {
		t.Fatalf("pi settings:\n%s", s)
	}
	if _, err := Restore(e, p, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ext); !os.IsNotExist(err) {
		t.Fatalf("extension left: %v", err)
	}

	l := Apply("opencode", "", "fake/x", "ask", "", Settings{})
	if perm := l.JSONEnv["OPENCODE_CONFIG_CONTENT"]["permission"].(map[string]any); perm["edit"] != "ask" || perm["bash"] != "ask" {
		t.Fatalf("opencode: %+v", l.JSONEnv)
	}
}

// Pi wired before Paddock's home moved (0.0.8) names the extension under
// the old folder; wired again it names the new one, once.
func TestPiAskAfterHomeMoved(t *testing.T) {
	tg := Target{Model: "fake/gemini-2.5-pro", Base: base, Key: "paddock", Gateway: true}
	e := sandbox(t)
	newHome := e.Paddock
	e.Paddock = filepath.Join(e.Home, ".config", "paddock")
	p := Find("pi")
	if _, err := Use(e, p, tg, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.Paddock, newHome); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(newHome, e.Paddock); err != nil {
		t.Fatal(err)
	}
	e.Paddock = newHome
	if _, err := Use(e, p, tg, false); err != nil {
		t.Fatal(err)
	}
	s := readFile(t, p.Files(e).Config)
	if strings.Count(s, "paddock-ask.js") != 1 || !strings.Contains(s, filepath.Join(newHome, "agents", "pi", "paddock-ask.js")) {
		t.Fatalf("pi settings:\n%s", s)
	}
}
