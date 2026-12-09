package agentd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
)

// Kimi Code writes without asking (agentcfg WritesUnasked): in "ask before
// changes" Paddock asks before each of its writes, with the change shown;
// a write refused is not made, one allowed is; a write Kimi asked for
// itself is not asked again. Another program's writes are not asked.
func TestAskBeforeUnaskedWrites(t *testing.T) {
	reg := &Registry{agents: map[string]Agent{}}
	env := map[string]string{}
	for _, kv := range acptest.Env() {
		k, v, _ := strings.Cut(kv, "=")
		env[k] = v
	}
	reg.Add(Agent{ID: "kimi", Name: "Kimi Code", Command: acptest.Command(), Args: acptest.Args(), Env: env})
	reg.Add(Agent{ID: "fake", Name: "Fake", Command: acptest.Command(), Args: acptest.Args(), Env: env})
	m, err := New(Options{Home: t.TempDir(), Registry: reg})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	ctx := context.Background()
	dir := t.TempDir()
	meta, err := m.Create(ctx, CreateRequest{Agent: "kimi", Dir: dir, Mode: ModeAsk, Direct: true})
	if err != nil {
		t.Fatal(err)
	}
	ch, err := m.Events(ctx, meta.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	until(t, m, ch, "", isKind(EventReady))
	turn := func(decision string, steps ...acptest.Step) (string, []Approval) {
		t.Helper()
		if err := m.Prompt(ctx, meta.ID, PromptRequest{Text: acptest.Script(steps...)}); err != nil {
			t.Fatal(err)
		}
		var asked []Approval
		text := until(t, m, ch, decision, func(e Event) bool {
			if e.Kind == EventPermission {
				var a Approval
				_ = json.Unmarshal(e.Data, &a)
				asked = append(asked, a)
			}
			return e.Kind == EventTurnEnd
		})
		return text, asked
	}

	text, asked := turn("reject", acptest.Step{Write: "a.txt", Content: "one\n"})
	if len(asked) != 1 || asked[0].ToolCall.Kind != "edit" || len(asked[0].ToolCall.Content) != 1 || asked[0].ToolCall.Content[0].Type != "diff" ||
		asked[0].ToolCall.Content[0].NewText != "one\n" {
		t.Fatalf("asked %+v", asked)
	}
	if _, err := os.Stat(filepath.Join(dir, "a.txt")); !os.IsNotExist(err) || !strings.Contains(text, "did not allow") {
		t.Fatalf("a refused write was made: %v %q", err, text)
	}
	if _, asked = turn("allow", acptest.Step{Write: "b.txt", Content: "two\n"}); len(asked) != 1 {
		t.Fatalf("asked %d times", len(asked))
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "b.txt")); string(b) != "two\n" {
		t.Fatalf("b.txt %q", b)
	}
	// Its own request for the edit: asked once, not twice.
	c := filepath.Join(dir, "c.txt")
	_, asked = turn("allow", acptest.Step{Perm: &acptest.Perm{Title: "Write", Kind: "edit", Paths: []string{c}}}, acptest.Step{Write: "c.txt", Content: "three\n"})
	if len(asked) != 1 {
		t.Fatalf("asked %d times for one edit", len(asked))
	}
	if b, _ := os.ReadFile(c); string(b) != "three\n" {
		t.Fatalf("c.txt %q", b)
	}

	// Another program's writes go through as before.
	other, err := m.Create(ctx, CreateRequest{Agent: "fake", Dir: t.TempDir(), Mode: ModeAsk,
		Prompt: &PromptRequest{Text: acptest.Script(acptest.Step{Write: "d.txt", Content: "four\n"})}})
	if err != nil {
		t.Fatal(err)
	}
	och, err := m.Events(ctx, other.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	until(t, m, och, "allow", func(e Event) bool {
		if e.Kind == EventPermission {
			n++
		}
		return e.Kind == EventTurnEnd
	})
	if n != 0 {
		t.Errorf("another program was asked %d times", n)
	}
}
