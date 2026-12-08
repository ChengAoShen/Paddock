<div align="center">

<img src="docs/images/logo.png" width="128" alt="Paddock">

# Paddock

### Be the boss, not the supervisor.

We have plenty of horses (LLMs) and the harnesses to tame them. What's missing is a paddock.<br>
<sub>All Plan · All Agent · All Device</sub>

<a href="https://github.com/ChengAoShen/Paddock/releases/latest"><img src="https://img.shields.io/github/v/release/ChengAoShen/Paddock?style=flat-square&color=1f6feb&label=release" alt="Release"></a>
<img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux%20%7C%20Android-111111?style=flat-square" alt="Platforms">
<a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/built%20with-Go%20%2B%20MyGo-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Built with Go and MyGo"></a>
<a href="LICENSE"><img src="https://img.shields.io/github/license/ChengAoShen/Paddock?style=flat-square" alt="MIT License"></a>

**[Website](https://paddock.ing)** &nbsp;·&nbsp; **[Download](https://github.com/ChengAoShen/Paddock/releases/latest)**

<sub>**English** · [简体中文](README.zh-CN.md)</sub>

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
- **Switch agents, keep going**: context moves over directly. Hand a conversation, with its images, tool results and file changes, to another vendor's agent (Claude Code to Codex to Qwen Code).
- **An agent network, and your phone**: your own computer, the office machine and a GPU server join one network, set up over SSH in one click. From your phone, follow along, swipe to approve and keep a conversation going.
- **One quota pool**: Claude, ChatGPT, Gemini, Kimi, GLM, OpenCode Go and other subscriptions, plus local models, in one pool. When one account runs out, the next takes over, so every bit of quota gets used.
- **Native Go**: the interface is drawn natively, no web view: the most done with the least memory.

## Quick start

**Install** (from [Releases](https://github.com/ChengAoShen/Paddock/releases/latest)):

- **macOS**: download the `.dmg` for Apple silicon or Intel, or `curl -fsSL https://github.com/ChengAoShen/Paddock/releases/latest/download/install.sh | sh`
- **Windows**: run `paddock-setup-…-amd64.exe` (or `arm64`); or take the portable `…-windows-amd64-portable.zip` and run `Paddock.exe`, nothing to install; or in PowerShell `irm https://github.com/ChengAoShen/Paddock/releases/latest/download/install.ps1 | iex`
- **Linux**: the `.deb` / `.rpm`, or `curl -fsSL https://github.com/ChengAoShen/Paddock/releases/latest/download/install.sh | sh`
- **Android**: the `.apk`; iOS is on its way to TestFlight.

**First run**:

1. Open Paddock and choose **Use this computer**: it finds the agents you have installed (Claude Code, Codex, OpenCode…) under **Agent programs**, and installs or sets up the others in one click.
2. Add your subscriptions and API keys under **Subscriptions & quotas**; every agent can then use the pool.
3. **New team**: pick a project, a workflow and the agents, write the task, and start. Approvals come to the board's right panel.
4. On the computer open **Devices › Pair a device** and scan the code with the Paddock app on your phone. The desktop app itself serves paired phones (same network, or through the end-to-end encrypted relay when away) while it is open on **This computer**; no `paddock hub` needed.

**From source** (Go 1.27+): `cd app && go tool mygo dev`

### Your computers, one Hub

- **Hub**: the one computer that keeps the agents, conversations and subscriptions. With a single computer, that computer is the Hub.
- **Computers** you add (Devices › Add a computer, over SSH or with an invite code) run agents for the Hub; Paddock installs itself on them.
- **Devices** (phones, or a laptop that joined the network) pair with the Hub to follow along and approve; a joined computer can also run agents for it (Devices › Also run agents on this computer).

**A headless server as the Hub**, with the CLI from [Releases](https://github.com/ChengAoShen/Paddock/releases/latest) (`paddock-cli-<version>-<os>-<arch>`, listed in `SHA256SUMS`):

```sh
curl -fLo paddock https://github.com/ChengAoShen/Paddock/releases/download/v0.0.5/paddock-cli-0.0.5-linux-amd64
chmod +x paddock
./paddock gateway &          # the model gateway (keep it running: nohup, tmux, a service)
./paddock agentd --detach    # the agent service, in the background
./paddock hub &              # serves paired devices (local network + encrypted relay)
./paddock pair --perm full   # prints a pairing link: paste it in the app's onboarding (Join a network) or Devices › Join
```

Or let the app do it: **Devices**, a computer's menu › **Make this the Hub…** (or the button in **Add a computer**) puts Paddock on that machine over SSH, starts these services there, pairs this computer with it and offers **Switch to it now**. On Linux and macOS the services run until that machine restarts (start them again as above). Nothing moves: conversations and subscriptions on the old Hub stay there. To switch back, **Settings › Data › Source › This computer**, or this computer's card on the Devices page › **Use this computer as the Hub again**.

**A Windows computer as the Hub** (x64 or Arm64, with OpenSSH Server on; cmd.exe or PowerShell as its SSH shell) works the same way from the app. Paddock puts `paddock-<version>.exe` in `%USERPROFILE%\.paddock-node\bin`, writes a small launcher there (`hub-start.ps1`) and registers a per-user Scheduled Task named **Paddock Hub** (at logon, limited rights, no time limit; no administrator and no password needed) that starts the gateway, the agent service and the Hub hidden and starts one again if it exits. Windows OpenSSH ends everything a session started when it closes, which is why a task and not the session starts them. Limits and notes:

- The task runs while that user is logged on to Windows (at logon it starts again); it does not run while they are logged off or before they log on.
- The Hub accepts devices on the local network, which Windows Firewall blocks until allowed. If the SSH user is an administrator, Paddock adds a rule ("Paddock Hub", private and domain networks); otherwise it says so and you allow Paddock in Windows Security > Firewall > Allow an app, or devices use the relay.
- Logs are in `%USERPROFILE%\.paddock-node` (`hub-gateway.err.log`, `hub-agentd.err.log`, `hub.err.log`, and the `.log` files beside them).
- Running it again on the same computer stops the services and the task, updates the exe, makes the task again and gives a fresh pairing link.
- To remove it, in cmd.exe or PowerShell on that computer: `schtasks /End /TN "Paddock Hub"`, `schtasks /Delete /TN "Paddock Hub" /F`, and (as an administrator, if the firewall rule was added) `netsh advfirewall firewall delete rule name="Paddock Hub"`; then delete `%USERPROFILE%\.paddock-node` if you like.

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
