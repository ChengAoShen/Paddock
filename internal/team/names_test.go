package team

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/store"
)

func TestRoleName(t *testing.T) {
	e := newEnv(t)
	for in, want := range map[string]string{
		"后端": "后端", " 代码审查。": "代码审查", "\"测试\"": "测试", "Backend": "Backend", "数据库 迁移": "数据库 迁移",
		"Claude": "", "claude-code": "", "GPT助手": "", "gpt-5": "", "Codex 2": "", "fake": "", "Fake Two": "",
		"38de14341059": "", "work-station_38de14341059": "", "you": "", "": "", strings.Repeat("长", 30): "",
	} {
		got, ok := e.h.roleName(in)
		if ok != (want != "") || got != want {
			t.Errorf("roleName(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	taken := map[string]bool{"后端": true, "后端·2": true, "工作 agent 1": true}
	if got := uniqueIn(taken, "后端"); got != "后端·3" {
		t.Errorf("uniqueIn = %q", got)
	}
	if got := fallbackName(taken, "zh"); got != "工作 Agent 2" {
		t.Errorf("fallbackName = %q", got)
	}
	if got := fallbackName(map[string]bool{"worker 1": true}, "en"); got != "Worker 2" {
		t.Errorf("fallbackName en = %q", got)
	}
	for in, want := range map[subagentInfo]string{
		{Type: "Explore", Description: "Find the handler"}:                "Explore",
		{Type: "general-purpose", Description: "Find the handler"}:        "Find the handler",
		{Type: "general-purpose", Description: "Task", Placeholder: true}: "",
		{Type: "subagent", Description: strings.Repeat("x", 30)}:          strings.Repeat("x", 24) + "…",
		{Type: "code-reviewer", Description: "Review the auth change"}:    "code-reviewer",
	} {
		if got := subagentName(in); got != want {
			t.Errorf("subagentName(%+v) = %q, want %q", in, got, want)
		}
	}
}

// Delegated teammates get role names: the delegate's name (unique with
// ·2), a vendor name refused for a fallback that the generated name then
// replaces, sub-agents named from their type; the person renames (and a
// late generated name does not override them).
func TestAgentNames(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	release := make(chan struct{})
	old := generateName
	generateName = func(ctx context.Context, h *Hub, task string) (string, error) {
		switch {
		case strings.Contains(task, "写测试"):
			return "测试\n", nil
		case strings.Contains(task, "SLOW"):
			select {
			case <-release:
			case <-ctx.Done():
			}
			return "文档", nil
		}
		return "Claude 助手", nil // refused
	}
	t.Cleanup(func() { generateName = old })

	done := acptest.Step{Tool: "report", Args: args(map[string]string{"status": "done", "summary": "ok"})}
	backend := "实现后端接口\n" + acptest.Script(
		acptest.Step{Subagent: "Explore the code", Result: "found it"},
		acptest.Step{Subagent: "Explore the tests", Result: "found them"},
		done)
	quick := acptest.Script(done)
	lead := acptest.Script(
		acptest.Step{Tool: "delegate", Args: args(map[string]string{"task": backend, "agent": "fake", "name": "后端"})},
		acptest.Step{Tool: "delegate", Args: args(map[string]string{"task": "再做一个后端\n" + quick, "agent": "fake", "name": "后端"})},
		acptest.Step{Tool: "delegate", Args: args(map[string]string{"task": "为登录页写测试\n" + quick, "agent": "fake", "name": "Claude"})},
		acptest.Step{Tool: "delegate", Args: args(map[string]string{"task": "SLOW 写文档\n" + quick, "agent": "fake2"})},
		acptest.Step{Tool: "delegate", Args: args(map[string]string{"task": "看看\n" + quick, "agent": "fake2", "role": "worker"})},
		done,
	)
	var ts TeamStatus
	e.post(t, "/v1/teams", CreateTeamRequest{Title: "Names", Description: lead, Dir: repo, Template: TemplateSingle,
		Lead: MemberSpec{Agent: "fake"}, AutoApprove: true}, &ts)
	byTask := func(prefix string) store.Session {
		all, _ := e.h.db.TeamSessions(ts.ID)
		for _, x := range all {
			if strings.HasPrefix(x.TaskText, prefix) {
				return x
			}
		}
		return store.Session{}
	}
	waitFor(t, "five workers", 30e9, func() bool { return byTask("看看").ID != "" })

	b1, b2 := byTask("实现后端"), byTask("再做一个")
	if b1.Name != "后端" || b1.NameSource != store.NameDelegate || b1.DelegatedBy != ts.Lead || !strings.Contains(b1.TaskText, "实现后端接口") {
		t.Fatalf("first backend %+v", b1)
	}
	if b2.Name != "后端·2" || b2.NameSource != store.NameDelegate {
		t.Fatalf("second backend %+v", b2)
	}
	// "Claude" is refused: a fallback, then the generated 测试.
	waitFor(t, "generated name", 10e9, func() bool { x := byTask("为登录页"); return x.Name == "测试" && x.NameSource == store.NameAuto })
	// The title, made with the fallback name, follows: in agentd and in
	// the store (which takes it from agentd's).
	tests := byTask("为登录页")
	if meta, _ := e.m.Session(tests.ID); !strings.HasPrefix(meta.Title, "测试: 为登录页写测试") || !strings.HasPrefix(tests.Title, "测试: ") {
		t.Fatalf("title after the generated name: agentd %q, store %q", meta.Title, tests.Title)
	}
	// The generated name is refused (a vendor): the fallback stays.
	waitFor(t, "fallback", 10e9, func() bool { return byTask("看看").Name != "" })
	if x := byTask("看看"); !(strings.HasPrefix(x.Name, "工作 Agent ") || strings.HasPrefix(x.Name, "Worker ")) || x.NameSource != store.NameFallback {
		t.Fatalf("fallback %+v", x)
	}
	// The person renames the one still waiting for its generated name;
	// the late name does not replace theirs.
	slow := byTask("SLOW")
	if slow.NameSource != store.NameFallback {
		t.Fatalf("slow %+v", slow)
	}
	var renamed store.Session
	e.patch(t, "/v1/sessions/"+slow.ID, map[string]string{"name": "文档"}, &renamed)
	if renamed.Name != "文档" || renamed.NameSource != store.NameUser {
		t.Fatalf("renamed %+v", renamed)
	}
	close(release)
	e.h.bg.Wait()
	if x := byTask("SLOW"); x.Name != "文档" || x.NameSource != store.NameUser {
		t.Fatalf("after late name %+v", x)
	}
	// Renaming to a taken name numbers it; empty is refused.
	e.patch(t, "/v1/sessions/"+b2.ID, map[string]string{"name": "文档"}, &renamed)
	if renamed.Name != "文档·2" {
		t.Fatalf("taken rename %+v", renamed)
	}
	if code := e.patchStatus(t, "/v1/sessions/"+b2.ID, map[string]string{"name": "  "}); code != http.StatusBadRequest {
		t.Fatalf("empty rename: %d", code)
	}

	// Sub-agents are named from their type, unique in the tree.
	waitFor(t, "sub-agents", 20e9, func() bool {
		kids, _ := e.h.db.Children(b1.ID)
		return len(kids) == 2
	})
	kids, _ := e.h.db.Children(b1.ID)
	names := map[string]string{}
	for _, k := range kids {
		names[k.Name] = k.NameSource
		if k.DelegatedBy != b1.ID || k.TaskText == "" {
			t.Errorf("sub-agent %+v", k)
		}
	}
	if names["Explore"] != store.NameSubagent || names["Explore·2"] != store.NameSubagent {
		t.Fatalf("sub-agent names %v", names)
	}

	// The API shows them; the team's events announce renames.
	var tree []*Node
	e.get(t, "/v1/teams/"+ts.ID+"/tree", &tree)
	found := false
	var walk func(ns []*Node)
	walk = func(ns []*Node) {
		for _, n := range ns {
			if n.Session == b1.ID && n.Name == "后端" && n.NameSource == store.NameDelegate && n.DelegatedBy == ts.Lead && n.Task != "" {
				found = true
			}
			walk(n.Children)
		}
	}
	walk(tree)
	if !found {
		b, _ := json.Marshal(tree)
		t.Fatalf("tree lacks names: %s", b)
	}
	evs, _ := e.h.db.TeamEvents(ts.ID, 0)
	var auto, user int
	for _, ev := range evs {
		if ev.Kind != "renamed" {
			continue
		}
		var d map[string]string
		_ = json.Unmarshal(ev.Data, &d)
		switch d["name_source"] {
		case store.NameAuto:
			auto++
		case store.NameUser:
			user++
		}
	}
	if auto != 1 || user != 2 {
		t.Fatalf("renamed events: auto %d user %d", auto, user)
	}
}

func (e *env) patchStatus(t *testing.T, path string, body any) int {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPatch, e.api.URL+path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func (e *env) patch(t *testing.T, path string, body, v any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPatch, e.api.URL+path, strings.NewReader(string(b)))
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	rb, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("PATCH %s: %d %s", path, res.StatusCode, rb)
	}
	if v != nil {
		if err := json.Unmarshal(rb, v); err != nil {
			t.Fatalf("PATCH %s: %v: %s", path, err, rb)
		}
	}
}
