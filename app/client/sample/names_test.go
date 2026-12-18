package sample

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"paddock/app/client"
)

func TestEveryAgentHasARoleName(t *testing.T) {
	crowd := func() *Mock {
		t.Setenv("PADDOCK_MOCK_AGENTS", "150")
		return New(false)
	}
	for i, m := range []*Mock{New(false), crowd()} {
		w, _ := m.Workspace(context.Background())
		if i == 1 && len(w.Agents) < 150 {
			t.Fatalf("the crowd has %d agents", len(w.Agents))
		}
		raw := regexp.MustCompile(`(?i)^(lead|worker \d+|reviewer)$|claude|codex|opencode|kimi|antigravity|gemini|-[0-9a-f]{4}`)
		seen := map[string]map[string]bool{}
		for _, a := range w.Agents {
			if a.Name == "" || a.NameSource == "" {
				t.Fatalf("%s has no name (%q, %q)", a.ID, a.Name, a.NameSource)
			}
			if raw.MatchString(a.Name) {
				t.Errorf("%s: %q is not a role name", a.ID, a.Name)
			}
			r := a.ID
			if rs := subtreeRoots(w.Agents, a.ID); len(rs) > 0 {
				r = rs[len(rs)-1]
			}
			if seen[r] == nil {
				seen[r] = map[string]bool{}
			}
			if seen[r][a.Name] {
				t.Errorf("name %q twice in the tree of %s", a.Name, r)
			}
			seen[r][a.Name] = true
		}
	}
}

func TestNameSourcesAndHoverFields(t *testing.T) {
	m := New(false)
	b := agentOf(t, m, "a-backend")
	if b.Name != "后端" || b.NameSource != "delegate" || b.DelegatedBy != "a-lead" || b.TaskDesc == "" {
		t.Fatalf("backend: %+v", b)
	}
	if e := agentOf(t, m, "a-explore"); e.NameSource != "auto" {
		t.Errorf("internal sub-agent source %q", e.NameSource)
	}
	// A new team: the lead and its workers get fallbacks, unique in the tree.
	task, err := m.CreateTask(context.Background(), client.NewTask{Title: "x", Prompt: "Do x", Members: []client.Member{{Program: "claude"}, {Program: "codex"}, {Program: "codex"}}})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := m.Workspace(context.Background())
	var names []string
	for _, a := range w.Agents {
		if a.TaskID == task.ID {
			names = append(names, a.Name+"/"+a.NameSource)
		}
	}
	if strings.Join(names, ",") != "负责人/fallback,工作 Agent 1/fallback,工作 Agent 2/fallback" {
		t.Errorf("new team names: %v", names)
	}
	// A fork is named after its origin, not "(fork)".
	id, _ := m.Fork(context.Background(), "a-backend", client.ForkInput{})
	if f := agentOf(t, m, id); f.Name != "后端 · 分叉" {
		t.Errorf("fork name %q", f.Name)
	}
}

func TestRename(t *testing.T) {
	m := New(false)
	ctx := context.Background()
	ch := m.Changes(ctx)
	if err := m.Rename(ctx, "a-frontend", "  登录 页面 "); err != nil {
		t.Fatal(err)
	}
	if a := agentOf(t, m, "a-frontend"); a.Name != "登录 页面" || a.NameSource != "user" {
		t.Fatalf("after rename: %q %q", a.Name, a.NameSource)
	}
	select {
	case c := <-ch:
		if c.Kind != "workspace" {
			t.Errorf("first change %v", c)
		}
	default:
		t.Error("rename sent no change")
	}
	// A taken name in the tree gets "·2".
	if err := m.Rename(ctx, "a-review", "后端"); err != nil {
		t.Fatal(err)
	}
	if a := agentOf(t, m, "a-review"); a.Name != "后端·2" {
		t.Errorf("collision: %q", a.Name)
	}
	// The lead's folded card follows.
	d, _ := m.Session(ctx, "a-lead")
	for _, it := range d.Items {
		if it.Sub != nil && it.Sub.SessionID == "a-explore" && it.Sub.Name != "探索代码" {
			t.Errorf("sub card name %q", it.Sub.Name)
		}
	}
	for _, bad := range []string{"", "   ", strings.Repeat("长", 40)} {
		if err := m.Rename(ctx, "a-frontend", bad); err == nil {
			t.Errorf("rename to %q should fail", bad)
		}
	}
	if err := m.Rename(ctx, "nope", "x"); err == nil {
		t.Error("unknown agent should fail")
	}
}
