<div align="center">

**English** · [简体中文](README.zh-CN.md)

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="design/logo/final/paddock-mark-white.png">
  <img src="design/logo/final/paddock-mark-black.png" width="140" alt="Paddock">
</picture>

# Paddock

### You are the boss, not the supervisor.

We have plenty of horses (LLMs) and the harnesses to tame them. What's missing is a paddock.<br>
<sub>All Plan · All Agent · All Device</sub>

[![License](https://img.shields.io/badge/license-MIT-111111)](LICENSE)
![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)<br>
![macOS](https://img.shields.io/badge/macOS-000000?logo=apple&logoColor=white)
![Windows](https://img.shields.io/badge/Windows-0078D4?logo=windows&logoColor=white)
![Linux](https://img.shields.io/badge/Linux-FCC624?logo=linux&logoColor=black)
![iOS](https://img.shields.io/badge/iOS-000000?logo=apple&logoColor=white)
![Android](https://img.shields.io/badge/Android-3DDC84?logo=android&logoColor=white)

**[Website](https://paddock.ing)** &nbsp;·&nbsp; **[Download](https://github.com/ChengAoShen/Paddock/releases/latest)** &nbsp;·&nbsp; **[Concepts](docs/CONCEPTS.md)** (中文) &nbsp;·&nbsp; **[Roadmap](docs/PLAN.md)** (中文)

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.png">
  <img src="docs/images/board-light.png" width="900" alt="Paddock's team board: a graph of the agents in several projects, the approvals on the right, subscription quotas at the bottom">
</picture>

</div>

<br>

## Highlights

- **A new way to manage agents**: the graph shows who does what, the timeline shows how it went, the board shows where things stand, and approvals wait in one place. A conversation can split into parallel threads and merge back.
- **Workflows in one click**: a single agent, a lead with workers, best of N, build + review, loop until done, pipelines, schedules and triggers. Pick one and the team gets to work.
- **An agent network, and your phone**: your own computer, the office machine and a lab server join one network, set up over SSH in one click. From your phone, follow along, swipe to approve and keep a conversation going.
- **One quota pool**: Claude, ChatGPT, Gemini, Kimi, GLM, OpenCode Go and other subscriptions, plus local models, in one pool. When one account runs out, the next takes over, so every bit of quota gets used.
- **Native Go**: the most done with the least memory, and the interface updates itself.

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

### Devices

Agents on your own computer, the office machine and a lab server work together. Deploy over SSH in one click, with nothing to install on the server, or join with a pairing code; the lead can send a task to another machine.

### Phone

iOS and Android join your agent network: swipe right to allow and left to deny, follow progress and keep conversations going. A whole agent team in your pocket.

### Native Go

The backend, the gateway and the desktop and phone apps are written in Go: the most features with the least memory. The interface updates itself.

## Compared with similar projects

| | Paddock | [T3 Code](https://github.com/pingdotgg/t3code) | [Multica](https://github.com/multica-ai/multica) | [Paseo](https://github.com/getpaseo/paseo) | [Orca](https://github.com/stablyai/orca) | [Eta](https://github.com/0xfe-project/eta) |
|---|:-:|:-:|:-:|:-:|:-:|:-:|
| One quota pool for subscriptions and keys, switching accounts automatically | ✅ | — | — | — | Account switching | Partly |
| Cross-vendor agent teams (a lead hands out work) | ✅ | Handoff | ✅ | ✅ | ✅ | ✅ |
| Graph + timeline + board | ✅ | — | Board | — | — | Board |
| One-click workflows | ✅ | — | Partly | Partly | ✅ | Partly |
| Split and merge conversations | ✅ | — | — | — | — | — |
| Several devices (SSH deploy, pairing) | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| Phone control (iOS + Android) | ✅ | ✅ | iOS only | ✅ | ✅ | Sideload |
| License | MIT | MIT | Source-available | Apache-2.0 | MIT | MIT |

## License

[MIT](LICENSE)
