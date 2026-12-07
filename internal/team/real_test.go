package team

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/store"
)

// TestRealClaudeLeadCodexWorker drives real agents: a Claude Code lead
// (claude-agent-acp, haiku) delegates a trivial task to Codex over the
// team bus. It needs both signed in and npx; run it with
//
//	PADDOCK_REAL_TEAM=1 go test -run TestRealClaudeLeadCodexWorker -v ./internal/team/
func TestRealClaudeLeadCodexWorker(t *testing.T) {
	if os.Getenv("PADDOCK_REAL_TEAM") == "" {
		t.Skip("set PADDOCK_REAL_TEAM=1 to run with real Claude Code and Codex")
	}
	repo := gitRepo(t)
	home := t.TempDir()
	m, err := agentd.New(agentd.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	h, err := Attach(m, Options{Home: home, MCPCommand: os.Args[0], MCPArgs: []string{"-test.run=^$"}, MCPEnv: []string{busEnv + "=1"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); h.Close() })
	ctx := context.Background()
	task := `This is a test of Paddock's team bus. Do NOT create any files yourself.
1. Call the paddock "delegate" tool with agent "codex", name "codex", and task: "Create a file named hello.txt containing exactly the text: hi from codex. Then call the paddock report tool with status done and a one-line summary."
2. Call the paddock "wait_for_message" tool (timeout_seconds 50) until you receive codex's report; call it again if it times out.
3. Call the paddock "send_message" tool with to "you" and text starting with "codex says:" followed by codex's report summary.
4. Call the paddock "report" tool with status "done".`
	ts, err := h.CreateTeam(ctx, CreateTeamRequest{Title: "real bus test", Description: task, Dir: repo, Template: TemplateLead,
		Lead: MemberSpec{Agent: "claude", Model: "haiku", Mode: "default"}, AutoApprove: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("team %s lead %s", ts.ID, ts.Lead)
	deadline := time.Now().Add(12 * time.Minute)
	seen := map[int64]bool{}
	for time.Now().Before(deadline) {
		msgs, _ := h.db.TeamMessages(ts.ID, 0)
		for _, msg := range msgs {
			if !seen[msg.ID] {
				seen[msg.ID] = true
				t.Logf("bus: %s -> %s [%s] %s", firstNonEmpty(msg.FromName, msg.From), h.nameOf(msg.To), msg.Kind, msg.Text)
			}
		}
		lead, _ := h.db.Session(ts.Lead)
		if lead.ReportStatus == "done" {
			break
		}
		if meta, err := m.Session(ts.Lead); err == nil && (meta.Status == agentd.StatusError || meta.Status == agentd.StatusExited) {
			t.Fatalf("lead %s: %s", meta.Status, meta.Error)
		}
		time.Sleep(2 * time.Second)
	}
	h.Flush()
	members, _ := h.members(ts.ID)
	var codex store.Session
	for _, x := range members {
		t.Logf("member %s %s/%s status=%s report=%s: %s", x.Name, x.Agent, x.Model, h.liveStatus(x), x.ReportStatus, x.ReportSummary)
		if x.Agent == "codex" {
			codex = x
		}
	}
	if codex.ID == "" {
		t.Fatal("the lead did not delegate to codex")
	}
	if b, err := os.ReadFile(filepath.Join(codex.Dir, "hello.txt")); err != nil || !strings.Contains(string(b), "hi from codex") {
		t.Errorf("codex's hello.txt: %q %v", b, err)
	}
	msgs, _ := h.db.TeamMessages(ts.ID, 0)
	var fromCodex, toYou bool
	for _, msg := range msgs {
		if msg.From == codex.ID && msg.Kind == "report" {
			fromCodex = true
		}
		if msg.From == ts.Lead && msg.To == store.ToHuman && strings.Contains(strings.ToLower(msg.Text), "codex says") {
			toYou = true
		}
	}
	if !fromCodex {
		t.Error("no report from codex on the bus")
	}
	if !toYou {
		t.Error("the lead did not relay codex's report to you")
	}
	tree, _ := h.TeamTree(ts.ID)
	for _, n := range tree {
		t.Logf("tree: %s (%s) children=%d", n.Name, n.Agent, len(n.Children))
	}
}

// TestRealGatewayTools runs generate_image, vision and ask through a
// running gateway with a ChatGPT/Codex login:
//
//	PADDOCK_REAL_GATEWAY=http://127.0.0.1:3535 go test -run TestRealGatewayTools -v ./internal/team/
func TestRealGatewayTools(t *testing.T) {
	gw := os.Getenv("PADDOCK_REAL_GATEWAY")
	if gw == "" {
		t.Skip("set PADDOCK_REAL_GATEWAY to a running gateway")
	}
	dir := t.TempDir()
	home := t.TempDir()
	m, err := agentd.New(agentd.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	h, err := Attach(m, Options{Home: home, MCPCommand: "true", Gateway: gw})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.Close(); h.Close() })
	me := store.Session{ID: "real", Kind: store.KindAgent, Dir: dir, Agent: "test"}
	ctx := context.Background()
	t.Logf("models: cheap=%s ask=%s vision=%s image=%s", h.model("cheap"), h.model("ask"), h.model("vision"), h.model("image"))
	r, err := h.generateImage(ctx, me, "a small flat icon of a paddock fence, minimal", "1024x1024", "fence.png")
	if err != nil || r.IsError {
		t.Fatalf("generate_image: %v %s", err, r.Joined())
	}
	t.Logf("generate_image: %s", r.Joined())
	r, _ = h.vision(ctx, me, "fence.png", "In five words, what does this image show?")
	t.Logf("vision: %s", r.Joined())
	if r.IsError {
		t.Error("vision failed")
	}
	r, _ = h.ask(ctx, me, "go", "In one sentence: what does `go vet` do?", "")
	t.Logf("ask: %s", r.Joined())
	if r.IsError {
		t.Error("ask failed")
	}
	sum, err := h.summarize(ctx, me, []store.Message{
		{Role: "user", Content: []store.Block{{Type: "text", Text: "Add a /health endpoint to server.go"}}},
		{Role: "assistant", Agent: "claude", Content: []store.Block{{Type: "text", Text: "Added GET /health returning 200 in server.go; tests not written yet."}}},
	})
	if err != nil {
		t.Errorf("summary: %v", err)
	}
	t.Logf("summary: %s", sum)
}
