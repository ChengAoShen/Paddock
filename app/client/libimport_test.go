package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"paddock/internal/agentcfg"
	"paddock/internal/library"
)

// A plan as agentd sends it carries values; the cleaned one does not.
func TestCleanPlanDropsValues(t *testing.T) {
	w := WirePlan{DryRun: true, MCP: []WireMCP{
		{Name: "gh", Action: "add", Server: WireServer{Command: "npx", Args: []string{"-y", "@modelcontextprotocol/server-github", "--token", "ghp_realRealReal123456"},
			Env: map[string]string{"GITHUB_TOKEN": "ghp_realRealReal123456", "LOG": "debug"}},
			Runs: "npx -y @modelcontextprotocol/server-github --token ghp_realRealReal123456", Secrets: []string{"env GITHUB_TOKEN is written in the clear"}},
		{Name: "pg", Action: "conflict", Server: WireServer{Command: "uvx", Args: []string{"postgres-mcp", "postgresql://app:hunter2@db.example.com/app", "--api-key=sk-live-abcdefghijkl"}},
			Current: &WireServer{Env: map[string]string{"X": "hunter2"}}, Network: []string{"postgresql://app:hunter2@db.example.com/app"}},
		{Name: "r", Action: "add", Server: WireServer{URL: "https://mcp.example.com/mcp?api_key=s3cr3t-query", Transport: "sse", Headers: map[string]string{"Authorization": "Bearer tok-in-header-999"}},
			Network: []string{"https://mcp.example.com/mcp?api_key=s3cr3t-query"}},
	}, Skills: []ImportSkill{{Name: "s", Findings: []ImportFinding{{Kind: "credentials", Text: "export API_TOKEN=sk-live-abcdefghijkl"}}}}}
	p := CleanPlan(w)
	noLeak(t, p)
	gh, pg, r := p.MCP[0], p.MCP[1], p.MCP[2]
	if !slices.Equal(gh.Env, []string{"GITHUB_TOKEN", "LOG"}) || gh.Transport != "stdio" || !strings.HasPrefix(gh.Runs, "npx -y @modelcontextprotocol/server-github --token") {
		t.Errorf("gh: %+v", gh)
	}
	if !pg.Current || pg.Action != "conflict" {
		t.Errorf("pg: %+v", pg)
	}
	if r.Transport != "sse" || !slices.Equal(r.Headers, []string{"Authorization"}) || !strings.HasPrefix(r.URL, "https://mcp.example.com/mcp?api_key=") {
		t.Errorf("r: %+v", r)
	}
}

// Live against agentd's real Library API: preview, import the picked
// names, sync.
func TestLiveLibraryAPI(t *testing.T) {
	home := t.TempDir()
	env := agentcfg.Env{GOOS: "linux", Home: home, Paddock: filepath.Join(home, ".config", "paddock"), Getenv: func(string) string { return "" },
		LookPath: func(string) (string, error) { return "", os.ErrNotExist }}
	mux := http.NewServeMux()
	library.Routes(func() agentcfg.Env { return env })(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	l := NewLive(LiveOptions{Gateway: srv.URL, Agentd: srv.URL})
	ctx := context.Background()

	src := ImportSource{Kind: "text", Text: `{"mcpServers": {
		"github": {"command": "paddock-test-no-such-server", "args": ["-y", "@modelcontextprotocol/server-github"], "env": {"GITHUB_PERSONAL_ACCESS_TOKEN": "ghp_realRealReal123456"}},
		"docs": {"url": "http://127.0.0.1:1/mcp", "headers": {"Authorization": "Bearer tok-in-header-999"}}
	}}`} // agentd starts github's command and probes docs: neither is there
	p, err := l.PreviewImport(ctx, src, ImportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	noLeak(t, p)
	if !p.DryRun || len(p.MCP) != 2 {
		t.Fatalf("preview: %+v", p)
	}
	var gh ImportMCP
	for _, it := range p.MCP {
		if it.Name == "github" {
			gh = it
		}
	}
	if gh.Action != ActionAdd || gh.Transport != "stdio" || len(gh.Secrets) == 0 || !slices.Contains(gh.Env, "GITHUB_PERSONAL_ACCESS_TOKEN") {
		t.Errorf("github: %+v", gh)
	}

	got, err := l.ImportLibrary(ctx, src, ImportOptions{Only: []string{"github"}, EnvRefs: true})
	if err != nil {
		t.Fatal(err)
	}
	noLeak(t, got)
	if got.DryRun || len(got.MCP) != 1 || got.MCP[0].Name != "github" {
		t.Fatalf("import: %+v", got)
	}
	again, _ := l.PreviewImport(ctx, src, ImportOptions{Only: []string{"github"}, EnvRefs: true})
	if len(again.MCP) != 1 || again.MCP[0].Action != ActionUnchanged {
		t.Errorf("after import: %+v", again)
	}
	if _, err := l.SyncLibrary(ctx, true, nil); err != nil {
		t.Errorf("sync: %v", err)
	}
	if locs, err := l.ImportSources(ctx, ""); err != nil || len(locs.MCP) == 0 {
		t.Errorf("sources: %+v %v", locs, err)
	}
	if _, err := l.PreviewImport(ctx, ImportSource{Kind: "text", Text: "not json"}, ImportOptions{}); err == nil {
		t.Error("bad config: no error")
	}
}

// secrets that must never reach the pages.
var leaks = []string{"ghp_realRealReal123456", "hunter2", "sk-live-abcdefghijkl", "tok-in-header-999", "s3cr3t-query", "BSAsampleSampleSample", "ghp_sampleSample"}

func noLeak(t *testing.T, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	for _, s := range leaks {
		if strings.Contains(string(b), s) {
			t.Errorf("leaks %q: %s", s, b)
		}
	}
}
