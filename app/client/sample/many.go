package sample

import (
	"fmt"
	"os"
	"strconv"
	"time"

	"paddock/app/client"
)

// mockMany sizes the sample workspace to PADDOCK_MOCK_AGENTS agents: 0 is
// an empty workspace, fewer than the sample keeps its first teams, more
// grows it —
// several projects, each with a few teams (a lead, workers, sub-agents) in
// varied states, vendors and machines — to try the board with a crowd.
func mockMany(s *mockState, now time.Time) {
	v, ok := os.LookupEnv("PADDOCK_MOCK_AGENTS")
	n, err := strconv.Atoi(v)
	if !ok || err != nil || n < 0 || n == len(s.ws.Agents) {
		return
	}
	if n < len(s.ws.Agents) {
		mockFew(s, n)
		return
	}
	w := &s.ws
	type prog struct{ id, name, icon, model, modelIcon string }
	progs := []prog{
		{"claude", "Claude Code", "claudecode", "claude-sonnet-5-5", "claude"},
		{"codex", "Codex", "codex", "gpt-6.2-sol", "openai"},
		{"antigravity", "Antigravity CLI", "antigravity", "gemini-3.1-pro", "gemini"},
		{"opencode", "OpenCode", "opencode", "glm-5.3", "zhipu"},
		{"kimi", "Kimi CLI", "kimi", "kimi-k3", "kimi"},
		{"qwen", "Qwen Code", "qwen", "qwen3-coder:30b", "qwen"},
	}
	devices := []string{w.Hub.Name, "build-server", "gpu-workstation"}
	statuses := []client.Status{client.StatusRunning, client.StatusRunning, client.StatusRunning, client.StatusDone, client.StatusWaiting, client.StatusIdle, client.StatusError, client.StatusQueued}
	verbs := []string{"Refactoring", "Testing", "Reviewing", "Documenting", "Profiling", "Migrating", "Fixing", "Designing"}
	things := []string{"the billing API", "search indexing", "the settings page", "auth middleware", "the CLI parser", "image uploads", "the cache layer", "CI scripts"}
	ago := func(d time.Duration) time.Time { return now.Add(-d).UTC().Truncate(time.Second) }

	added := 0
	for p := 0; len(w.Agents) < n; p++ {
		pid := fmt.Sprintf("bulk%d", p)
		w.Projects = append(w.Projects, client.Project{ID: pid, Name: fmt.Sprintf("service-%02d", p+1), Path: "~/Projects/service-" + strconv.Itoa(p+1), Branch: "main"})
		for t := 0; t < 3 && len(w.Agents) < n; t++ {
			k := p*3 + t
			tid := fmt.Sprintf("t-bulk%d", k)
			st := statuses[k%len(statuses)]
			if st == client.StatusWaiting || st == client.StatusError {
				st = client.StatusRunning
			}
			lead := fmt.Sprintf("a-bulk%d-lead", k)
			w.Tasks = append(w.Tasks, client.Task{ID: tid, ProjectID: pid, Title: verbs[k%len(verbs)] + " " + things[(k/2)%len(things)], Status: st,
				Branch: "paddock/bulk-" + strconv.Itoa(k), Template: "lead-workers", Lead: lead, Progress: float64(k%10) / 10, Created: ago(time.Duration(k+5) * time.Minute), Updated: ago(time.Minute)})
			mk := func(id, parent, name string, role client.Role, i int) {
				pr := progs[(k+i)%len(progs)]
				as := statuses[(k*7+i*3)%len(statuses)]
				if st == client.StatusDone {
					as = client.StatusDone
				}
				a := client.Agent{ID: id, TaskID: tid, ParentID: parent, Name: name, Role: role, Program: pr.id, ProgramName: pr.name, Icon: pr.icon,
					Model: pr.model, ModelIcon: pr.modelIcon, Device: devices[(k+i)%len(devices)], Status: as,
					Activity: manyActivity(verbs[(k+i)%len(verbs)], things[(k+i)%len(things)]), Branch: fmt.Sprintf("paddock/bulk-%d/%d", k, i),
					Turns: 1 + (k+i)%9, TokensIn: int64(20_000 + 3_000*((k*i)%40)), TokensOut: int64(2_000 + 300*i), CostUSD: float64((k+i)%13) * 0.37,
					Started: ago(time.Duration(10+i) * time.Minute), Updated: ago(time.Minute)}
				if (k+i)%17 == 5 {
					a.Mode, a.ModeUntil = "bypass", now.Add(25*time.Minute).UTC().Truncate(time.Second)
				}
				w.Agents = append(w.Agents, a)
				added++
			}
			mk(lead, "", "主控", client.RoleLead, 0)
			workers := 2 + k%4
			for i := 1; i <= workers && len(w.Agents) < n; i++ {
				wid := fmt.Sprintf("a-bulk%d-w%d", k, i)
				role := client.RoleWorker
				if i == workers && k%3 == 0 {
					role = client.RoleReviewer
				}
				mk(wid, lead, bulkRoles[(k+i)%len(bulkRoles)], role, i)
				for j := 0; j < (k+i)%4 && len(w.Agents) < n; j++ {
					mk(fmt.Sprintf("%s-s%d", wid, j), wid, []string{"代码搜索", "规划", "跑测试", "代码检查"}[j], client.RoleSubagent, i*10+j)
				}
			}
		}
	}
	for _, a := range w.Agents[len(w.Agents)-added:] {
		s.sessions[a.ID] = s.buildSession(a, now, "")
	}
}

// mockFew keeps the sample's first n agents, whole subtrees first (a
// lead before its workers before their sub-agents), and drops what
// refers to the rest.
func mockFew(s *mockState, n int) {
	w := &s.ws
	keep := map[string]bool{}
	tasks := map[string]bool{}
	for _, t := range w.Tasks {
		for _, a := range w.Agents {
			if len(keep) >= n {
				break
			}
			if a.TaskID == t.ID && (a.ParentID == "" || keep[a.ParentID]) {
				keep[a.ID], tasks[t.ID] = true, true
			}
		}
	}
	filter := func(n int, ok func(int) bool) []int {
		var out []int
		for i := 0; i < n; i++ {
			if ok(i) {
				out = append(out, i)
			}
		}
		return out
	}
	var agents []client.Agent
	for _, i := range filter(len(w.Agents), func(i int) bool { return keep[w.Agents[i].ID] }) {
		agents = append(agents, w.Agents[i])
	}
	var ts []client.Task
	for _, i := range filter(len(w.Tasks), func(i int) bool { return tasks[w.Tasks[i].ID] }) {
		ts = append(ts, w.Tasks[i])
	}
	var aps []client.Approval
	for _, i := range filter(len(w.Approvals), func(i int) bool { return keep[w.Approvals[i].SessionID] }) {
		aps = append(aps, w.Approvals[i])
	}
	var ms []client.TeamMessage
	for _, i := range filter(len(w.Messages), func(i int) bool { return tasks[w.Messages[i].TaskID] }) {
		ms = append(ms, w.Messages[i])
	}
	var ds []client.Deliverable
	for _, i := range filter(len(w.Deliverables), func(i int) bool { return keep[w.Deliverables[i].SessionID] }) {
		ds = append(ds, w.Deliverables[i])
	}
	var wf []client.WorkflowInfo
	for _, i := range filter(len(w.Workflows), func(i int) bool { return tasks[w.Workflows[i].TaskID] }) {
		wf = append(wf, w.Workflows[i])
	}
	w.Agents, w.Tasks, w.Approvals, w.Messages, w.Deliverables, w.Workflows = agents, ts, aps, ms, ds, wf
	if w.Agents == nil {
		w.Agents, w.Tasks, w.Approvals, w.Messages, w.Deliverables = []client.Agent{}, []client.Task{}, []client.Approval{}, []client.TeamMessage{}, []client.Deliverable{}
	}
}

// bulkRoles are the generated workers' role names (docs/archive/CONCEPTS-愿景-2026-11.md §3).
var bulkRoles = []string{"后端", "前端", "测试", "数据库", "接口", "文档", "性能", "迁移", "登录页", "设置页", "代码审查", "部署"}

// manyActivity says what a crowd agent is doing, in the sample's language.
func manyActivity(verb, thing string) string {
	if client.Lang() == "zh" {
		return client.Zh(verb) + "：" + client.Zh(thing)
	}
	return verb + " " + thing
}
