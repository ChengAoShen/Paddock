package client

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Role names (docs/archive/CONCEPTS-愿景-2026-11.md §3): every agent, sub-agents included, has a
// name saying what it is responsible for (后端, 测试, 代码审查), never its
// vendor or an id. Where a name comes from, in order: the user, the lead's
// delegate call, generated from the task description, or a fallback of
// role + number. Names are unique within a tree ("·2" on a collision) and
// stable once set; only the user renames.

// Renamer is a source that lets the user rename an agent. agentd's PATCH
// on the agent ({name}) and its event come with the backend (docs/archive/PLAN-旧版.md);
// until then the live source has no Renamer.
type Renamer interface {
	Rename(ctx context.Context, id, name string) error
}

var _ Renamer = (*Mock)(nil)

// mockNames are the sample's role names: name, source, task description.
var mockNames = map[string][3]string{
	"a-lead":      {"主控", "fallback", "Add passkey sign-in next to the password form. Keep the password path working."},
	"a-explore":   {"探索代码", "auto", "Map the sign-in flow: routes, handlers and the session store."},
	"a-tests":     {"跑测试", "auto", "Run go test ./internal/auth/... and report failures."},
	"a-backend":   {"后端", "delegate", "Add BeginLogin/FinishLogin in internal/auth with discoverable credentials. Contract in docs/auth.md §4."},
	"a-frontend":  {"登录页", "delegate", "Passkey button on /signin using the challenge endpoint; fall back to password if the browser has no WebAuthn."},
	"a-review":    {"安全审查", "delegate", "Check replay protection and challenge expiry once Backend lands."},
	"a-pv-claude": {"定价页择优", "auto", "Pricing page: three variants, pick the best."},
	"a-pv-agy":    {"定价页 B", "delegate", "Make variant B of the pricing page: a comparison table first."},
	"a-pv-kimi":   {"定价页 C", "delegate", "Make variant C of the pricing page: plans as cards with an FAQ."},
	"a-flaky":     {"修复测试", "auto", "Fix the flaky quota polling test."},
	"a-ci":        {"迁移 CI", "auto", "Move CI to arm64 runners."},
	"a-lead-solo": {"单人对照", "user", "Do it without splitting: one agent, handlers and form together, then compare with the team's branch."},
}

// internalNames name sub-agents an agent starts itself (Claude Code's
// Task types, Codex sub-tasks) and the generic names a source may report.
var internalNames = map[string]string{
	"explore": "探索代码", "test runner": "跑测试", "lint": "代码检查", "docs": "文档", "plan": "规划",
	"general-purpose": "子任务", "code-reviewer": "代码审查", "reviewer": "审查", "security review": "安全审查",
	"backend": "后端", "frontend": "前端", "imported": "导入对话", "watch · pr #218": "盯 PR #218",
}

var genericName = regexp.MustCompile(`(?i)^(lead|worker \d+|reviewer|agent|)$`)

// roleNameOf derives a name for an agent that has none of its own.
func roleNameOf(a Agent, n int) (name, source string) {
	low := strings.ToLower(strings.TrimSpace(a.Name))
	if v, ok := internalNames[low]; ok {
		return v, "auto"
	}
	if m := regexp.MustCompile(`^round (\d+)$`).FindStringSubmatch(low); m != nil {
		return "第 " + m[1] + " 轮", "auto"
	}
	if strings.HasSuffix(low, "(fork)") || strings.HasSuffix(low, "(handoff)") {
		return "", "" // a copy: named after its origin below
	}
	if !genericName.MatchString(low) {
		src := "auto"
		if a.ParentID != "" && a.Origin == "" && a.Role != RoleSubagent {
			src = "delegate"
		}
		return a.Name, src
	}
	switch {
	case a.ParentID == "" && a.Origin == "":
		return "主控", "fallback"
	case a.Role == RoleReviewer:
		return "审查", "fallback"
	}
	return fmt.Sprintf("工作 Agent %d", n), "fallback"
}

// nameAgentsLocked names the agents that have no name source yet; names
// once set are left alone.
func (m *Mock) nameAgentsLocked() {
	ws := &m.st.ws
	up := func(a Agent) string { return nonEmpty(a.ParentID, a.Origin) }
	byID := map[string]*Agent{}
	for i := range ws.Agents {
		byID[ws.Agents[i].ID] = &ws.Agents[i]
	}
	rootOf := func(a *Agent) string {
		for i := 0; i < 64 && up(*a) != ""; i++ {
			p := byID[up(*a)]
			if p == nil {
				break
			}
			a = p
		}
		return a.ID
	}
	taken := map[string]map[string]bool{} // tree root → names in it
	workers := map[string]int{}
	for i := range ws.Agents {
		a := &ws.Agents[i]
		if a.NameSource != "" {
			r := rootOf(a)
			if taken[r] == nil {
				taken[r] = map[string]bool{}
			}
			taken[r][a.Name] = true
		}
	}
	changed := false
	for i := range ws.Agents {
		a := &ws.Agents[i]
		if a.NameSource != "" {
			continue
		}
		r := rootOf(a)
		if taken[r] == nil {
			taken[r] = map[string]bool{}
		}
		name, src := "", ""
		if v, ok := mockNames[a.ID]; ok {
			name, src = v[0], v[1]
			a.TaskDesc = nonEmpty(a.TaskDesc, v[2])
		} else {
			if a.Role == RoleWorker || a.Role == RoleReviewer {
				workers[r]++
			}
			name, src = roleNameOf(*a, workers[r])
			if name == "" {
				base := "分叉"
				if o := byID[up(*a)]; o != nil && o.NameSource != "" {
					base = o.Name
				}
				name, src = base+" · 分叉", "auto"
			}
		}
		a.Name, a.NameSource = uniqueName(enRoleName(name), taken[r]), src
		taken[r][a.Name] = true
		if a.DelegatedBy == "" && a.ParentID != "" && a.Origin == "" {
			a.DelegatedBy = a.ParentID
		}
		if d := m.st.sessions[a.ID]; d != nil {
			if a.TaskDesc == "" {
				for _, it := range d.Items {
					if it.Kind == "user" && it.Text != "" {
						a.TaskDesc = firstLine(it.Text, 160)
						break
					}
				}
			}
			d.Agent.Name, d.Agent.NameSource, d.Agent.DelegatedBy, d.Agent.TaskDesc = a.Name, a.NameSource, a.DelegatedBy, a.TaskDesc
		}
		changed = true
	}
	if changed {
		m.syncSubNamesLocked()
	}
	m.splitsLocked() // the sample's splits (mock_split.go) mark their split edges
}

// syncSubNamesLocked keeps the folded sub-agent cards' names in step.
func (m *Mock) syncSubNamesLocked() {
	for _, d := range m.st.sessions {
		for j := range d.Items {
			if s := d.Items[j].Sub; s != nil {
				if a := m.agentLocked(s.SessionID); a != nil {
					s.Name = a.Name
				}
			}
		}
	}
}

// uniqueName appends "·2", "·3"… while name is taken.
func uniqueName(name string, taken map[string]bool) string {
	if !taken[name] {
		return name
	}
	for n := 2; ; n++ {
		if c := fmt.Sprintf("%s·%d", name, n); !taken[c] {
			return c
		}
	}
}

// maxNameRunes bounds a role name (the board shows 12 CJK or 20 Latin
// characters; a little more is kept for the hover card).
const maxNameRunes = 32

func (m *Mock) Rename(ctx context.Context, id, name string) error {
	name = strings.Join(strings.Fields(name), " ")
	if name == "" {
		return errors.New("a name cannot be empty")
	}
	if utf8.RuneCountInString(name) > maxNameRunes {
		return fmt.Errorf("a name is at most %d characters", maxNameRunes)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nameAgentsLocked()
	a := m.agentLocked(id)
	if a == nil {
		if d := m.st.sessions[id]; d != nil { // archived
			d.Agent.Name, d.Agent.NameSource = name, "user"
			m.notify(Change{Kind: "workspace"})
			return nil
		}
		return fmt.Errorf("no agent %s", id)
	}
	if a.Name == name {
		a.NameSource = "user"
		return nil
	}
	root := id
	for _, r := range subtreeRoots(m.st.ws.Agents, id) {
		root = r
	}
	taken := map[string]bool{}
	for _, o := range m.st.ws.Agents {
		if o.ID != id && slices.Contains(subtreeIDs(m.st.ws.Agents, root), o.ID) {
			taken[o.Name] = true
		}
	}
	a.Name, a.NameSource = uniqueName(name, taken), "user"
	if d := m.st.sessions[id]; d != nil {
		d.Agent.Name, d.Agent.NameSource = a.Name, a.NameSource
	}
	m.syncSubNamesLocked()
	m.notify(Change{Kind: "workspace"})
	m.notify(Change{Kind: "session", SessionID: id})
	return nil
}

// subtreeRoots lists id's ancestors, nearest first; the last is its root.
func subtreeRoots(agents []Agent, id string) []string {
	byID := map[string]Agent{}
	for _, a := range agents {
		byID[a.ID] = a
	}
	var out []string
	a, ok := byID[id]
	for i := 0; ok && i < 64 && nonEmpty(a.ParentID, a.Origin) != ""; i++ {
		a, ok = byID[nonEmpty(a.ParentID, a.Origin)]
		if ok {
			out = append(out, a.ID)
		}
	}
	return out
}

// enRoles are the sample's role names in English, for pages in English.
var enRoles = map[string]string{
	"主控": "Coordinator", "探索代码": "Explore", "跑测试": "Test runner", "后端": "Backend", "前端": "Frontend", "登录页": "Sign-in page",
	"安全审查": "Security review", "定价页择优": "Pricing pick", "定价页 B": "Pricing B", "定价页 C": "Pricing C", "修复测试": "Fix the test",
	"迁移 CI": "Move CI", "单人对照": "Solo baseline", "代码检查": "Lint", "文档": "Docs", "规划": "Plan", "子任务": "Subtask",
	"代码审查": "Code review", "审查": "Review", "导入对话": "Imported", "盯 PR #218": "Watch PR #218", "测试": "Tests",
	"数据库": "Database", "接口": "API", "性能": "Performance", "迁移": "Migration", "设置页": "Settings page", "部署": "Deploy",
}

var roundName = regexp.MustCompile(`^第 (\d+) 轮$`)

// EnglishRoles puts the sample's role names in English; the app sets it
// for pages in English (the names are Chinese otherwise, as in the docs).
var EnglishRoles bool

// enRoleName gives a sample role name in English when EnglishRoles is set.
func enRoleName(name string) string {
	if !EnglishRoles || Language == "zh" {
		return name
	}
	if v, ok := enRoles[name]; ok {
		return v
	}
	if m := roundName.FindStringSubmatch(name); m != nil {
		return "Round " + m[1]
	}
	if base, ok := strings.CutSuffix(name, " · 分叉"); ok {
		return enRoleName(base) + " · fork"
	}
	return name
}
