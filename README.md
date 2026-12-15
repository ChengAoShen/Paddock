<div align="center">

<img src="docs/images/logo.png" width="128" alt="Paddock">

# Paddock

### See what your agent team is doing at a glance.

**Read reports, not transcripts.** Be the boss, not the supervisor.

<sub>Claude Code · Codex · Kimi Code · OpenCode and more, in one team, on all your devices</sub>

<a href="https://github.com/ChengAoShen/Paddock/releases/latest"><img src="https://img.shields.io/github/v/release/ChengAoShen/Paddock?style=flat-square&color=1f6feb&label=release" alt="Release"></a>
<img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux%20%7C%20iOS%20%7C%20Android-111111?style=flat-square" alt="Platforms">
<a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/built%20with-Go%20%2B%20MyGo-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Built with Go and MyGo"></a>
<a href="LICENSE"><img src="https://img.shields.io/github/license/ChengAoShen/Paddock?style=flat-square" alt="MIT License"></a>

**[Website](https://paddock.ing)** &nbsp;·&nbsp; **[Docs](https://paddock.ing/docs/)** &nbsp;·&nbsp; **[Download](https://github.com/ChengAoShen/Paddock/releases/latest)** &nbsp;·&nbsp; **[X](https://x.com/Paddock_ADE)**

<sub>**English** · [简体中文](README.zh-CN.md)</sub>

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.png">
  <img src="docs/images/board-light.png" width="900" alt="Paddock's team board: a graph of the agents in several projects, the approvals on the right, subscription quotas at the bottom">
</picture>

</div>

<br>

## What it looks like

- **Three cards on the reports page.** One agent is done: its summary, the files it changed and a screenshot. One is stuck and asks you for a token. A reviewer found a problem and sent the work back to its author. You read three cards. You open no conversation.
- **Approve on your phone.** An agent needs a decision, your phone shows the card, and a tap lets it go on. Swipe right to allow, left to deny.
- **Claude Code and Codex in one team.** A lead hands work to agents of different vendors. A conversation, with its images, tool results and file changes, can move to another vendor's agent in one click.
- **Save a team as a template.** When a team works well, save it, start it again with one click, or share it. A shared template carries no keys and no bypass mode.

## Highlights

- **Reports first**: every agent ends a task with a short report: done, failed or stuck, three lines of summary, the files it changed, what it delivered. Accept it, send it back with a note, or open the conversation only when you want to.
- **See the whole team**: the graph shows who does what, the timeline how it went, the board where things stand. Approvals that are really yours wait in one place; the rest are handled by the agent that gave the task.
- **Many ways to work, one click to start**: a single agent, a lead with workers, best of N, pipelines, work toward a goal, and rules that start work by themselves.
- **Every vendor, one team**: Claude Code, Codex, Antigravity, Kimi Code, OpenCode and more, side by side. Each runs on its own subscription by default.
- **Machines and phone in one network**: agents on different machines work together. Follow progress and approve from your phone.
- **A Secretary Bot** (off until you turn it on): watches every team and reports only what needs you.
- **Accounts picked for you**: with several accounts for one vendor, Paddock picks the best one for each new conversation and switches when one runs out. A model from another vendor can borrow its account.
- **Popular skills and MCP servers, one click**: a built-in catalog, installed to every agent program you use.
- **Native Go**: the interface is drawn natively, no web view, with a small memory footprint.

## Quick start

**Install** (from [paddock.ing](https://paddock.ing), or [GitHub Releases](https://github.com/ChengAoShen/Paddock/releases/latest)):

| System | Download | Or from a terminal |
|---|---|---|
| **macOS** | `.dmg` for Apple silicon or Intel | `curl -fsSL https://dl.paddock.ing/latest/install.sh \| sh` |
| **Windows** | `paddock-setup-…-amd64.exe` (or `arm64`), or the portable `.zip`: unzip and run `Paddock.exe` | `irm https://dl.paddock.ing/latest/install.ps1 \| iex` (PowerShell) |
| **Linux** | `.deb` or `.rpm` | `curl -fsSL https://dl.paddock.ing/latest/install.sh \| sh` |
| **Android** | `.apk` | |
| **iOS** | [App Store](https://apps.apple.com/app/id6844312808) | |

**First run**:

1. Open Paddock and choose **Use this machine**. It finds the agents you have installed and sets up the others in one click.
2. Add your subscriptions under **Subscriptions**.
3. **New team**: pick a project and the agents, write the task, start.
4. **Devices › Pair a device**, and scan the code with the Paddock app on your phone.

**From source** (Go 1.27+): `cd app && go tool mygo dev`

### Your machines, one Hub

- **Hub**: the machine that keeps the agents, conversations and subscriptions. With one machine, that is the Hub.
- **Machines** you add (Devices › Add a machine) run agents for the Hub.
- **Devices** (phones, another laptop) pair with the Hub to follow along and approve.

A server without a screen can be the Hub too, and the app can set one up over SSH (macOS, Linux, Windows): see [docs/HUB.md](docs/HUB.md).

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
| Work toward a goal | One agent keeps at it until the goal is met; a check command can decide when it is |
| Pipeline | Stages hand over in turn: design → build → test → docs |
| Automatic rule | Start at a time, on a push, a pull request or a failed CI run, when files change, or when an agent finishes |

Any team can have its work **reviewed** when done: another agent (by default one on another vendor's model) reviews it and sends it back until it passes, for at most N rounds.

Halfway through, a conversation can **split** into parallel threads, each with only the context it needs; when they are done they **merge back**, code and a summary together, into the original conversation.

### Agents from every vendor

Claude Code, Codex, Antigravity, DeepSeek Harness, OpenCode, Qwen Code, Kimi Code, Copilot CLI, Pi, Hermes, OpenClaw, Cursor CLI, Cline, Grok Build, Qoder, Goose and more. Each can point at the quota pool in one click, or use its own subscription directly.

### Where requests go

**Routing & groups** shows the last five minutes, hour or day as a flow: which agent asked, for which model or group, which model answered and which account paid. A group is one name for several models (`group/coding`, `group/cheap`…); the pool picks the one that fits and moves on when an account runs out.

<img src="docs/images/routing-light.png" width="900" alt="Routing & groups: requests flow from the agents through the groups to the models and the accounts that served them">

### Extensions: skills and MCP servers

**Extensions** lists popular skills and MCP servers from GitHub by category (Popular, New this week, coding, web, documents, design…). Each shows its source repository, author, stars and licence, and what installing does, before you install. A skill installs in one click; an MCP server opens its detail first. Paddock links to the authors' repositories and installs from a pinned commit, to every agent program you use, and can update or remove it everywhere.

<img src="docs/images/extensions-light.png" width="900" alt="Extensions: rows of popular skills with their repositories, stars and an Install button">

### An agent network in your pocket

Agents on your own machine, the office machine and a lab server work together: deploy over SSH in one click, with nothing to install on the server, or join with a pairing code, and the lead can send a task to another machine. iOS and Android join the same network: swipe right to allow and left to deny, follow progress and keep conversations going.

### Native Go

The backend, the gateway and the desktop and phone apps are all written in Go, and the interface is drawn natively on the GPU, with no web view: the most features with the least memory.

Privacy: Paddock sends no telemetry. Two switches, both off by default, mask secrets before a prompt reaches a vendor (**Settings › Network & privacy**) and share your pool with your other machines on the local network (**Devices**) ([details](https://paddock.ing/docs/privacy/)).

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
