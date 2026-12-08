package client

import (
	"os"
	"time"
)

// mockMachines (PADDOCK_MOCK_MACHINES=1) spreads the sample across three
// machines, for the board's machine view: this Mac (the Hub), a Linux GPU
// server running an experiment team's training and evaluation, and a
// laptop that went offline with an agent on it.
func mockMachines(s *mockState, now time.Time) {
	if os.Getenv("PADDOCK_MOCK_MACHINES") != "1" {
		return
	}
	w := &s.ws
	ago := func(d time.Duration) time.Time { return now.Add(-d).UTC().Truncate(time.Second) }
	const mac, gpu, laptop = "Studio Mac", "gpu-server", "MacBook Pro"

	var keep []Device
	for _, d := range w.Devices {
		switch d.Kind {
		case "hub":
			d.Mem, d.Load = 0.58, 0.46
			keep = append(keep, d)
		case "phone", "desktop":
			keep = append(keep, d)
		}
	}
	w.Devices = append(keep,
		Device{ID: "node:gpu-server", Name: gpu, Kind: "ssh", OS: "Ubuntu 24.04", Online: true, Agentd: "0.3.0", Release: "0.0.5", Load: 0.82, Mem: 0.71, Latency: 38,
			Address: "gpu.tail1234.ts.net", LastSeen: ago(3 * time.Second), Programs: []string{"codex", "opencode", "claude"},
			Installs: []DeviceProgram{{ID: "claude", Name: "Claude Code", Installed: true, Version: "2.0.43"}, {ID: "codex", Name: "Codex", Installed: true, Version: "0.63.0"},
				{ID: "opencode", Name: "OpenCode", Installed: true, Version: "1.0.98"}, {ID: "kimi", Name: "Kimi CLI"}, {ID: "qwen", Name: "Qwen Code"}}},
		Device{ID: "node:macbook", Name: laptop, Kind: "node", OS: "macOS 27.2", Online: false, Agentd: "0.3.0", Release: "0.0.5", Address: "relay",
			LastSeen: ago(12 * time.Minute), Status: "connecting"})
	// The sample's other machines' agents move to the GPU server.
	for i := range w.Agents {
		if d := w.Agents[i].Device; d != "" && d != mac {
			w.Agents[i].Device = gpu
		}
	}

	const tid = "t-ranking"
	w.Tasks = append(w.Tasks, Task{ID: tid, ProjectID: "paddock", Title: "Ranking model experiment", Status: StatusRunning, Branch: "paddock/ranking",
		Template: "lead-workers", Lead: "a-rk-lead", Progress: 0.4, Created: ago(50 * time.Minute), Updated: ago(time.Minute)})
	add := func(a Agent) {
		a.TaskID = tid
		if a.Started.IsZero() {
			a.Started = ago(45 * time.Minute)
		}
		a.Updated = ago(time.Minute)
		w.Agents = append(w.Agents, a)
		s.sessions[a.ID] = s.buildSession(a, now, "")
	}
	add(Agent{ID: "a-rk-lead", Name: "主控", Role: RoleLead, Program: "claude", ProgramName: "Claude Code", Icon: "claudecode", Model: "claude-opus-5-5", ModelIcon: "claude",
		Device: mac, Status: StatusRunning, Activity: "Reading the round 2 metrics", Turns: 7, TokensIn: 182_000, TokensOut: 14_000, CostUSD: 2.31})
	add(Agent{ID: "a-rk-train", ParentID: "a-rk-lead", Name: "训练实验", Role: RoleWorker, Program: "codex", ProgramName: "Codex", Icon: "codex", Model: "gpt-6.2-sol", ModelIcon: "openai",
		Device: gpu, Status: StatusRunning, Activity: "Epoch 3/8 · loss 0.214", Turns: 12, TokensIn: 96_000, TokensOut: 8_000, CostUSD: 1.12})
	add(Agent{ID: "a-rk-data", ParentID: "a-rk-train", Name: "数据清洗", Role: RoleSubagent, Program: "codex", ProgramName: "Codex", Icon: "codex", Model: "gpt-6-luna", ModelIcon: "openai",
		Device: gpu, Status: StatusDone, Activity: "Dropped 1,204 duplicate rows", Turns: 3, TokensIn: 21_000, TokensOut: 1_500, CostUSD: 0.08})
	add(Agent{ID: "a-rk-eval", ParentID: "a-rk-lead", Name: "评测", Role: RoleWorker, Program: "opencode", ProgramName: "OpenCode", Icon: "opencode", Model: "glm-5.3", ModelIcon: "zhipu",
		Device: gpu, Status: StatusRunning, Activity: "Scoring checkpoint 2 on the held-out set", Turns: 5, TokensIn: 44_000, TokensOut: 3_200, CostUSD: 0.21})
	add(Agent{ID: "a-rk-plot", ParentID: "a-rk-lead", Name: "画图", Role: RoleWorker, Program: "claude", ProgramName: "Claude Code", Icon: "claudecode", Model: "claude-sonnet-5-5", ModelIcon: "claude",
		Device: mac, Status: StatusIdle, Activity: "Waiting for round 3 metrics", Turns: 2, TokensIn: 18_000, TokensOut: 2_100, CostUSD: 0.19})
	add(Agent{ID: "a-rk-report", ParentID: "a-rk-lead", Name: "写报告", Role: RoleWorker, Program: "kimi", ProgramName: "Kimi CLI", Icon: "kimi", Model: "kimi-k3", ModelIcon: "kimi",
		Device: laptop, Offline: true, Status: StatusRunning, Activity: "Drafting the results section", Turns: 4, TokensIn: 30_000, TokensOut: 4_800, CostUSD: 0.34})
	w.Messages = append(w.Messages,
		TeamMessage{ID: "m-rk-1", TaskID: tid, From: "a-rk-lead", To: "a-rk-train", Text: "Run round 3 with the cleaned data, lr 3e-4.", Time: ago(20 * time.Minute)},
		TeamMessage{ID: "m-rk-2", TaskID: tid, From: "a-rk-eval", To: "a-rk-plot", Text: "Checkpoint 2: NDCG@10 0.412 (+0.031). CSV in shared/metrics.csv.", Time: ago(4 * time.Minute)},
		TeamMessage{ID: "m-rk-3", TaskID: tid, From: "a-rk-train", To: "a-rk-lead", Text: "Epoch 3 done, loss 0.214. Checkpoint saved.", Time: ago(90 * time.Second)})
}
