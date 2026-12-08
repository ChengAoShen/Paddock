<p align="center">
  <img src="docs/images/logo.png" alt="Paddock" width="128" height="128" />
</p>

<h1 align="center">Paddock</h1>

<p align="center">
  <strong>Be the boss, not the supervisor. Anyone can run a team of agents.</strong><br>
  Cross-vendor agent teams · Graph, timeline &amp; board · One-click workflows · One quota pool · Phone control · Native Go, zero Electron.
</p>

<p align="center">
  We have plenty of horses (LLMs) and the harnesses to tame them. What's missing is a paddock.<br>
  <sub>All Plan · All Agent · All Device</sub>
</p>

<p align="center">
  <a href="https://github.com/ChengAoShen/Paddock/releases/latest"><img src="https://img.shields.io/github/v/release/ChengAoShen/Paddock?style=flat-square&color=1f6feb&label=release" alt="Release"></a>
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux%20%7C%20Android-111111?style=flat-square" alt="Platforms">
  <a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/built%20with-Go%20%2B%20MyGo-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Built with Go and MyGo"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/ChengAoShen/Paddock?style=flat-square" alt="MIT License"></a>
</p>

<p align="center">
  English · <a href="README.zh-CN.md">简体中文</a> · <a href="https://paddock.ing">Website</a> · <a href="https://github.com/ChengAoShen/Paddock/releases/latest">Download</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.png">
    <img src="docs/images/board-light.png" width="900" alt="Paddock's team board: a graph of the agents in several projects, the approvals on the right, subscription quotas at the bottom">
  </picture>
</p>


<br>

## Highlights

- **A new way to manage agents**: the graph shows who does what, the timeline shows how it went, the board shows where things stand, and approvals wait in one place. A conversation can split into parallel threads and merge back.
- **Workflows in one click**: a single agent, a lead with workers, best of N, build + review, loop until done, pipelines, schedules and triggers. Pick one and the team gets to work.
- **An agent network, and your phone**: your own computer, the office machine and a lab server join one network, set up over SSH in one click. From your phone, follow along, swipe to approve and keep a conversation going.
- **One quota pool**: Claude, ChatGPT, Gemini, Kimi, GLM, OpenCode Go and other subscriptions, plus local models, in one pool. When one account runs out, the next takes over, so every bit of quota gets used.
- **Native Go**: the interface is drawn natively, no web view: the most done with the least memory.

## Quick start

**Install** (from [Releases](https://github.com/ChengAoShen/Paddock/releases/latest)):

- **macOS**: download the `.dmg` (Apple silicon and Intel), or `curl -fsSL https://github.com/ChengAoShen/Paddock/releases/latest/download/install.sh | sh`
- **Windows**: run `paddock-setup-…-amd64.exe` (or `arm64`), or in PowerShell `irm https://github.com/ChengAoShen/Paddock/releases/latest/download/install.ps1 | iex`
- **Linux**: the `.deb` / `.rpm`, or `curl -fsSL https://github.com/ChengAoShen/Paddock/releases/latest/download/install.sh | sh`
- **Android**: the `.apk`; iOS is on its way to TestFlight.

**First run**:

1. Open Paddock and choose **This computer**: it finds the agents you have installed (Claude Code, Codex, OpenCode…) under **Agent programs**, and installs or sets up the others in one click.
2. Add your subscriptions and API keys under **Subscriptions & quotas**; every agent can then use the pool.
3. **New team**: pick a project, a workflow and the agents, write the task, and start. Approvals come to the board's right panel.
4. On your phone, open **Devices › Pair a device** on the computer and scan the code.

**From source** (Go 1.27+): `cd app && go tool mygo dev`

## In detail

### Graph · Timeline · Board

One team, three views, switch any time:

- **Graph**: who leads, which workers and sub-agents it sent out, and what they told each other. Zoomed out you see status dots; zoomed in, what each agent is doing. Groups fold, and agents on other machines get their own color.
- **Timeline**: what each agent did and when, how long it waited for approval, and where it got stuck, laid out in time. Good for looking back over a long task.
- **Board**: columns by state (running, waiting for approval, failed, done), to manage agents like tickets.

The **approvals** list on the right queues every agent's requests. Allow or deny them in bulk per agent; dangerous operations are marked in red.

### Workflows in one click

Pick how they work together when you start a task, and Paddock sets the agents up:

| Workflow | What it does |
|---|---|
| Single agent | One agent finishes the task in its own worktree |
| Lead + workers | The lead splits the task, hands the parts to workers from different vendors in parallel, and gathers the results |
| Best of N | Several agents each build a version; compare and keep the best |
| Loop until done | Iterate until the tests pass or your condition is met |
| Build + review | One writes, one reviews, back and forth until the review passes |
| Pipeline | Stages hand over in turn: design → build → test → docs |
| Scheduled / triggered / watching | Start on a schedule, a git push or a GitHub event, or keep watching something |

Halfway through, a conversation can **split** into parallel threads, each with only the context it needs; when they are done they **merge back**, code and a summary together, into the original conversation.

### Agents from every vendor

Claude Code, Codex, Antigravity, DeepSeek Harness, OpenCode, Qwen Code, Kimi Code, Copilot CLI, Pi, Hermes, OpenClaw, Cursor CLI, Cline, Grok Build, Qoder, Goose and more. Each can point at the quota pool in one click, or use its own subscription directly.

### An agent network in your pocket

Agents on your own computer, the office machine and a lab server work together: deploy over SSH in one click, with nothing to install on the server, or join with a pairing code, and the lead can send a task to another machine. iOS and Android join the same network: swipe right to allow and left to deny, follow progress and keep conversations going.

### Native Go

The backend, the gateway and the desktop and phone apps are all written in Go, and the interface is drawn natively on the GPU, with no web view: the most features with the least memory.

## Compared with similar projects

| | Paddock | [T3 Code](https://github.com/pingdotgg/t3code) | [Multica](https://github.com/multica-ai/multica) | [Paseo](https://github.com/getpaseo/paseo) | [Orca](https://github.com/stablyai/orca) | [Eta](https://github.com/0xfe-project/eta) |
|---|:-:|:-:|:-:|:-:|:-:|:-:|
| One quota pool for subscriptions and keys, switching accounts automatically | ✅ | — | — | — | Account switching | Partly |
| Cross-vendor agent teams (a lead hands out work) | ✅ | Handoff | ✅ | ✅ | ✅ | ✅ |
| Graph + timeline + board | ✅ | — | Board | — | — | Board |
| One-click workflows | ✅ | — | Partly | Partly | ✅ | Partly |
| Split and merge conversations | ✅ | — | — | — | — | — |
| Phone control (iOS + Android) | ✅ | ✅ | iOS only | ✅ | ✅ | Sideload |
| License | MIT | MIT | Source-available | Apache-2.0 | MIT | MIT |

## Acknowledgements

Thanks to [magpie](https://github.com/yetone/magpie) (MIT): parts of how Paddock connects the different subscriptions are adapted from its code.

Thanks to the [LINUX DO](https://linux.do) community.

## License

[MIT](LICENSE)
