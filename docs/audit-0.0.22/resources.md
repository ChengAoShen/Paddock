# Audit 7: resource use across Paddock (2026-12-15, branch paddock/resaudit-0022 on 6099012b)

This audit covers CPU, wakeups, processes, background work, the phone, remote computers and the browser tool.
Memory of the app and Hub belongs to `mem-0022`, disk and app size to `disk-0022`, relay traffic and polling to `relay2-0022`.
Where a finding is in their area, it is marked and only the numbers are given.

## 0. How it was measured

- Machine: Mac mini (Mac18,5), 12 cores, 16 GB. It was under heavy memory pressure during the whole audit (about 230 MB free, 4.7 GB in the compressor).
  RSS numbers are therefore low and jumpy. The **footprint** column (top's MEM, what Activity Monitor shows) is the better memory number.
- Builds: 0.0.22 is the lead `6099012b`. For comparison, 0.0.21 was built from the tag `v0.0.21` into the scratchpad.
- Live app: the installed `/Applications/Paddock.app` (0.0.21, pid 73313, hosts the live Hub in-process) was only observed with `ps`, `top`, `nettop` and `vmmap --summary`. No signals, no profiler.
- Dev Hub: `paddock hub --all` with its own `PADDOCK_HOME`, ports 28535–28538, relay off, mDNS off. Dev app: `go tool mygo dev` with `PADDOCK_AGENTD` and `PADDOCK_PPROF` set, window hidden and shown through System Events.
- Real data without risk: a copy of the live database and `sessions/` (taken with `sqlite3 -readonly .backup`), served by a dev Hub with `HOME` set to an empty folder and `PATH=/usr/bin:/bin`. No account, no agent program and no relay was reachable from it.
- Sessions: the repo's fake ACP agent (`internal/acp/acptest/fakeacp`). "Streaming" means `tools 1500 100`: about 10 tool calls a second, each with output and a line of text.
- Real agent processes: one Claude Code and one Codex conversation were started on the dev Hub **with no prompt** (no model call, no allowance used), measured, then stopped.
- Phone: the iOS simulator "Paddock iPhone" with "Paddock Dev.app", paired to the dev Hub over loopback. Simulator CPU is the Mac's CPU, so treat phone CPU as relative (phone versus desktop on the same work).
- Tools, committed under `tools/measure/`:
  - `procrate.sh [-t] SECONDS PID...`: CPU %, idle wakeups/s, context switches/s, RSS and footprint over an interval; `-t` adds every child process.
  - `netrate.sh SECONDS PID...`: bytes per connection over an interval (nettop delta mode).
  - `fakesessions.sh AGENTD N` and `fakesessions.sh AGENTD stream ID`: idle fake sessions, or one working session.
  - `nodejoin`: joins a node home to a dev Hub without starting a node agentd on the default ports 3535/3536.
- top's wakeup counter (IDLEW) was noisy between runs: the same idle state read 0, 2, 26 or 58 per second. Treat wakeups as rough. Go-level wakeups were also counted from an execution trace (`/debug/pprof/trace`).

## 1. CPU and wakeups when idle

### 1.1 Measured

| State | Process | CPU % | Wakeups/s | Ctx switches/s | RSS MB | Footprint |
|---|---|---|---|---|---|---|
| **Live 0.0.21, window closed (0 windows), no agent running** | Paddock.app (app + Hub) | **23 – 56** (four samples: 56, 42, 28.5, 23) | 0 – 33 | 2,500 – 3,400 | 78 – 95 | 88 – 93 MB (peak 464 MB, 47 MB swapped out) |
| Live 0.0.21, lifetime average | same | **47** (349 CPU-minutes in 12 h 19 min) | 20 | 3,250 | | |
| 0.0.21 from the tag, copy of live data, app in front | agentd | **14.4 – 15.1** | | 3,200 – 3,800 | 53 – 56 | 38 – 40 MB |
| | app | 3.7 – 3.8 | | 1,500 | 108 – 119 | 52 MB |
| 0.0.21 from the tag, same data, **app closed** | agentd | 0.18 | | 48 | 38 | 40 MB |
| 0.0.22, same copy of live data, app in front | Hub (`hub --all`) | 0.33 – 0.40 | 0 – 0.6 | 98 – 108 | 46 – 50 | 31 MB |
| | app | 0.20 – 0.23 | 2 – 26 | 272 – 293 | 117 – 135 | 53 MB |
| 0.0.22, same data, app hidden | Hub | 0.43 | 0 | 98 | 34 | 31 MB |
| | app | 0.18 | 0 | 228 | 39 | 52 MB |
| 0.0.22, same data, no app | Hub | 0.58 | 0.1 | 174 | 43 | 30 MB |
| 0.0.22, empty dev data, first minute after start | Hub | 0.50 | 10.6 | 100 | 42 | 18 MB |
| 0.0.22, empty dev data, idle | Hub | 0.32 | 0.9 | 64 | 41 | 19 MB |
| | app in front (on the Devices page) | 0.28 | 33.6 | 281 | 116 | 48 MB |
| | app hidden | 0.33 | 58.6 | 288 | 117 | 49 MB |
| 5 idle sessions (fake agent), app in front | Hub | 0.20 | 1.3 | 64 | 36 | 19 MB |
| | app | 0.22 | 28 | 291 | 54 | 48 MB |
| | each fake agent | 0.00 | 0 | 0 | 12 | 4.9 MB |
| 1 session streaming, app on another page | Hub | 0.95 | 4.2 | 319 | 40 | 21 MB |
| | app | 0.30 | 40 | 294 | 53 | 48 MB |
| 1 session streaming, conversation open in the app | Hub | 1.25 – 1.32 | 0 | 366 – 420 | 38 – 48 | 30 MB |
| | app | 0.70 – 0.76 | 0 | 674 – 846 | 48 – 56 | 51 MB |

Traffic between the app and its own Hub (loopback), same copy of live data:

| Build | Window | App reads from its Hub |
|---|---|---|
| live 0.0.21 | closed | about **1.3 MB/min** (four new connections a minute, 74 – 908 KB each) |
| 0.0.22 | in front | 163 – 166 KB/min |

**What this shows.** The live 0.0.21 app spends a quarter to half of a core with its window closed. The cost is the app's workspace watcher: in 0.0.21 every idle read counted as a change (node heartbeats, clocks and load numbers were hashed), so the watcher stayed at 3 s and each read rebuilt the whole workspace on the Hub and redrew the app.
With the app closed the same 0.0.21 agentd idles at 0.18 %. 0.0.22 has the fix (`082c26c9`, "stable workspace watch hash", `app/client/live.go`) and idles at 0.2 – 0.6 % per process on the same data.

Go-level wakeups in the 0.0.22 dev app at idle (10 s execution trace, trace machinery left out): about 6 goroutine wakeups a second. 3.4/s of them are mygo's dev-mode state watcher, which a release build does not have. The rest are the 3 s ticker in `hubhost.go`, timers and the runtime.
While a conversation streams, `client.(*Live).followItems` wakes about 5.6 times a second, and the main thread builds frames.

A sample of the hidden app (`sample`, 10 s) shows the main thread asleep in the run loop: **no frames are built or drawn while the window is hidden on macOS.** The remaining wakeups are Go's scheduler and timers.

### 1.2 Periodic timers in the Hub

The full inventory, about 40 periodic loops, is in the scratchpad (`resaudit/hub-timers.md`). These run on an idle Hub with nothing to do:

| Loop | file:line | Interval | Each tick | Runs when nothing changes | Proposal |
|---|---|---|---|---|---|
| Needs-You watcher | `internal/hubserve/hubserve.go:513` | 3 s | new loopback TCP dial + `GET /v1/attention`, which builds the whole queue from 5+ sqlite reads | yes, always (≈1,200 loopback requests/h) | event-driven from agentd/team (approval, stop, message); call `team.Hub.Attention()` in-process; 30 s safety net |
| Pool-sharing switch | `internal/hubserve/poollend.go:60` | 2 s | reads and parses a settings file the Hub itself writes | yes | kick channel from `SetOn`; no timer |
| Device registry watch | `internal/remote/server.go:838` | 2 s | stats the registry; parses when changed | yes | make every registry write kick (the kick channel exists); 30 s net |
| Team bus sweep | `internal/team/hub.go:238` | 2 s | `SELECT DISTINCT recipient FROM inbox WHERE read_at=''` | yes | nudge on message insert and turn end; 30 s net |
| Secretary brief loop | `internal/team/secretary/brief.go:237` | 10 s | builds goal items and the attention list **before** it checks whether the Secretary is on (`brief.go:260`) | yes, even when the Secretary is off | return before any work when off; park the loop until it is turned on |
| Planner runner | `internal/planner/runner.go:77` | 30 s | sqlite deadlines + loopback `GET /paddock/pool/summary` | yes | one timer for the earliest planned start; skip the pool snapshot when nothing is due |
| Vendor usage poll | `internal/gateway/persist.go:343` | 5 min per account | one HTTPS call per account; Claude may start Claude Code to renew an expired login (`internal/providers/claude.go:365`) | yes (12 calls/h/account) | 5 min only while a client shows quotas or a session runs; 30 min otherwise; never start Claude Code from an idle poll |
| Warm-up tick | `internal/gateway/persist.go:344` | 1 min | returns at once with no warm-up set | yes (cheap) | one timer for the next warm-up time |
| Reclaim sweep | `internal/team/reclaim.go:459` | 1 min | all teams and sessions from sqlite | yes | skip when no agent process is alive |
| Worktree converge | `internal/checkout/housekeep.go:213` | 5 min | per worktree: git and ps checks (auto-clean is on by default) | yes | skip when no worktree session changed; 15 min |
| Relay ping / token renewal | `internal/relay/relay.go:70`, `internal/pairing/token.go:41` | 40 s / ≈12 min | WebSocket ping; a new TLS connection per renewal (≈5/h) | yes, relay on | relay2's area |
| mDNS responder | `internal/relay/mdns.go:163` | no timer | parses every multicast packet on the LAN; answers its service, instance **and host name** with a multicast answer each time | live: 68 KB/min in, **24 KB/min out** | see finding 10 |

Total for an idle Hub: about 100 Go timer wakeups a minute and about 6 sqlite queries a second, for work whose input the same process produces. One in-process "something changed" signal would take this to about 5 wakeups a minute.

### 1.3 Periodic timers and animation in the app

The full inventory is in the scratchpad (`resaudit/app-timers.md`). The answers:

- **The UI does not redraw when nothing changes.** mygo builds a frame only for input, data changes and animated elements on screen.
- **Hidden or covered window (macOS):** no frame is built or painted (confirmed by `sample`). On Windows and Linux only a minimised window stops; a covered one keeps animating (`mygo internal/windows/surface.go:454`, `internal/linux/surface.go:570`).
- **Off-screen spinners** stop: they are painter-driven and not painted when scrolled away.
- **Blinking caret:** mygo's own, every 530 ms, and each blink is a full view build (`mygo ui/textarea.go:617`). It stops 30 s after the caret last moved.
- **"3 min ago" times have no timer.** They update only when something else redraws.
- **Per-second builds** exist only while a turn runs (`app/nui/pages/session/worknow.go:64,217`, `thinking.go:45`) and while a pairing code is shown (`app/nui/pairphone.go:169`).

| Loop | file:line | Interval | Runs when nothing changes | Runs hidden | Proposal |
|---|---|---|---|---|---|
| Workspace watcher, local source | `app/client/live.go:300-304` | 3 s → 60 s, full read at least every 5 min | yes | **yes: the local source ignores background** | use the away limits (30 s → 5 min) for the local source too |
| Tray refresh | `app/tray.go:61` | 3 s, forever | yes | yes | call it from `data.onChange` |
| Hub host settings check | `app/hubhost.go:51` | 3 s, forever | yes (reads the settings file) | yes | settings changes already poke; select on `cur.Done()` |
| This-computer-as-node watch | `app/thisnode.go:236` | 1 s, forever (when joined) | yes | yes | a state-change channel from `nodes.Local` |
| Pairing code countdown | `app/nui/pairphone.go:169-182` | 1 s full build while a code is unexpired; a new code (Hub request) each time one expires (`pairphone.go:207-209`) | yes: a Devices page left open builds every second and asks for a code every 10 min, forever | goroutine keeps calling Update | tick only while the block is built; no auto-renew, keep Refresh |
| Browser page | `app/nui/pages/library/browser/browser.go:49,266` | 3 s while the page is built | yes | stops | ETag or version per tab; 10–15 s; decode at 480 px |
| Working pulse | `app/nui/widgets.go:637` | 30 fps repaint while a turn runs | – | macOS stops; Win/Linux covered keeps going | 10–12 fps, or step it like the spinner; honour Reduce Motion |
| Graph glow, waiting ring, flow dots | `app/nui/pages/board/graph/nodes.go:128,144`, `edges.go:188` | 30 fps while something runs | – | as above | 10–15 fps |
| Elapsed time while a turn runs | `app/nui/pages/session/worknow.go:64` | 1 s full build | – | held | `Painter.After(1s)` on the label only |
| Phone memory limit | `app/memlimit.go:67` | 5 s, forever (phone only) | yes | yes | stop on `Power.OnSuspend`, or 30 s |

## 2. The agent programs' own processes

### 2.1 Processes per conversation (from code; Claude and Codex also measured)

| Program | Launch | Processes per conversation | Stays alive between turns |
|---|---|---|---|
| Claude Code | `paddock acp-native claude` → `claude -p` (stream-json) → `paddock mcp-bus` | 3 | yes |
| Codex | `paddock acp-native codex` → `codex app-server` → `paddock mcp-bus` | 3 (one app-server per conversation; nothing is shared) | yes |
| OpenCode, Goose, Copilot, Antigravity, Kimi, Gemini, Cursor, Qwen, … | the program's own ACP mode → `paddock mcp-bus` | 2 | yes |
| Pi | `npx -y pi-acp` over `pi` → `paddock mcp-bus` | about 4 (estimate) | yes |
| Codewhale | `codewhale serve --acp` (no MCP server) | 1 | yes |
| Any of them, once it uses the browser | + `paddock mcp-browser` + npx/node Playwright MCP | +2 to 3 | yes |
| A non-Claude program on a Claude subscription model | + one `claude -p` inside the Hub's bridge (`internal/claudebridge`) | +1 (kept 55 min idle, then suspended) | 55 min |

### 2.2 Measured at idle (0.0.22 drivers, no prompt sent)

| Process | RSS MB | Footprint | CPU % | Notes |
|---|---|---|---|---|
| `paddock acp-native claude` | 17.0 | 10 MB | 0.00 | |
| `claude -p` | 137.8 | 48 MB (swapped; ≈320 MB on a machine with free memory, per `internal/claudebridge/maxruns.go`) | 0.04 | keeps about 10 HTTPS connections to api.anthropic.com open while idle |
| `paddock mcp-bus` (Claude) | 16.7 | 10 MB | 0.00 | polls the Hub every 10 s (`internal/mcpbus/client.go:117`) |
| `paddock acp-native codex` | 17.7 | 11 MB | 0.00 | |
| `codex app-server` | 140.9 | 85 MB | 0.02 | |
| `paddock mcp-bus` (Codex) | 15.8 | 10 MB | 0.00 | |
| **Total per Claude conversation** | **≈172** | **≈68 MB** | ≈0.04 | |
| **Total per Codex conversation** | **≈174** | **≈106 MB** | ≈0.02 | |
| Paddock's share (acp-native + mcp-bus) | ≈33 | ≈20 MB | 0 | two Go processes per conversation |

A stop (`POST /v1/sessions/{id}/stop`) removed all six processes within 5 s.

Seen on this machine: a dev agentd started 25 hours earlier (another copy, `~/.config/paddock-dev`) still keeps one idle Claude conversation alive through the old ACP adapter: `npm exec` + `node claude-agent-acp` + `claude` + `mcp-bus`, about 177 MB footprint, idle for 25 hours. Nothing in Paddock would ever stop it.

### 2.3 When Paddock stops them

- Team members that are not the lead and not opened by the person: stopped after **30 min idle** (`internal/team/reclaim.go:41`), swept every minute (`reclaim.go:459`), at most 4 idle members kept alive Hub-wide. The guards (`keepAwake`) cover: not idle, open in a client, pending approval, unread inbox, waiting for a message, running background task or terminal, queued prompts.
- **Solo conversations, leads and conversations the person made: never stopped for idleness** (`reclaim.go:144`: `x.Team == ""` is not reclaimable; the sweep only visits teams).
- Hub stop or Quit: SIGTERM to each agent's process group, SIGKILL after 3 s (`internal/acp/client.go:205-233`). No reaper after a Hub crash or SIGKILL; children end on stdin EOF.
- Compared with Orca (`orca.md` §2): Paddock checks completed, not on screen, no input since and live sub-agents. It does not check "the program can resume" or "no delegations in flight". The big difference is scope: Orca hibernates any finished conversation, Paddock only team members.

### 2.4 Proposals

1. **Idle-stop solo conversations** after 30 min (or 60 min) for programs that can resume (Claude, Codex: `--resume` / thread resume), with the same `keepAwake` guards and the 1-minute grace for an open conversation. Saves ≈170 MB RSS and 3 processes per idle conversation. Cost: the next prompt waits 2–5 s for the restart; the prompt cache is cold after 5–60 min anyway.
2. **Add the two missing Orca checks** before any idle stop: the program can resume (`agentcfg` capability), and no delegated work still in flight from this member.
3. **Team reclaim 30 → 15 min**, and count idle solo processes toward a RAM-based Hub cap (like `maxRunsFor` in the bridge).
4. **One `mcp-bus` per Hub instead of per session** is not possible while mcp-bus is a stdio server identified by per-process env. It is possible as an HTTP MCP endpoint in the Hub with the session in a header: Claude's `--mcp-config` and Codex's `mcp_servers.*.url` both accept HTTP servers. Saves one process and ≈16 MB per conversation, and removes the 10 s poll.
5. **Fold `acp-native` into agentd** (run the Claude and Codex drivers in-process). Saves one more process and ≈17 MB per conversation. Risk: a driver crash takes agentd with it; keep it behind a panic guard.
6. **mcp-bus 10 s toolset poll** (`internal/mcpbus/client.go:117`): every solo session polls forever. Back off to 60 s, or let the Hub push `tools/list_changed`.
7. **Start-up reaper**: record agent process groups and kill stale ones when the Hub starts after a crash (check the start time so a reused pid is not hit).

## 3. With the window closed

| Thing | Keeps running | Measured or derived cost | Could sleep until needed? |
|---|---|---|---|
| App + Hub (live 0.0.21) | yes | **23–56 % CPU**, 88–93 MB footprint, 1.3 MB/min loopback reads | fixed in 0.0.22 (§1.1); the hidden 0.0.22 app still polls its local Hub at 3–60 s (finding 11) |
| Hub timers | yes | ≈100 wakeups/min, ≈6 sqlite queries/s, ≈1,300 loopback HTTP requests/h | yes: event-driven (§1.2) |
| Relay socket | yes, when relay on | 40 s pings, ≈5 reconnects/h for token renewal; live log shows extra disconnects every 1–2 h | relay2's area |
| LAN discovery (mDNS) | yes | live: 68 KB/min received and parsed, 24 KB/min multicast out (≈1.4 MB/h) | answer only Paddock's names, rate-limit (finding 10) |
| Node dial-in listener (:3538) | yes | passive, no cost; per connected node: polled every 3 s (§5) | poll only while watched |
| Browser tool (Chrome) | **yes, forever** | 5 processes, ≈107 MB footprint, 0.02 % CPU; the live one has run 17 h 45 min, longer than the app's own 12 h uptime | stop after idle (finding 5) |
| Extension bridge (:10333) | yes | live: 7.7 KB/min in, 6.3 KB/min out; extension pings every 20 s plus a 30 s alarm | one 30 s alarm is enough |
| Updater checks | no Hub-side timer; checks only when a client asks (cached 1 min, `internal/remote/update.go:152`) | – | – |
| Secretary loop | yes, even when off | 10 s, builds the attention list each time | return early when off |
| Plan and schedule timers | yes | planner 30 s with a loopback pool read; workflow scheduler only with a schedule rule | one timer for the next due time |
| Vendor usage polling | yes | 12 calls/h per account; can start Claude Code to renew a login | poll slowly when nobody looks |

## 4. Phone app (iOS simulator, indicative)

| Measure | Value |
|---|---|
| Memory footprint, idle on Overview | 52 MB |
| Memory footprint, a conversation streaming | 67–68 MB |
| CPU, idle on Overview / on Me | 0.08 % / 0.02 % (Mac CPU) |
| CPU, conversation open and streaming (10 tool calls/s) | **15.7 %** and 4,900 context switches/s (the desktop app on the same stream: 0.7 %) |
| Traffic, idle on Overview over LAN | **95 KB/min in** (≈5.7 MB/h) |
| Traffic, conversation streaming | **1.27 MB/min in**, 140 KB/min out |
| In the background, first minute | 0.17 % CPU, 238 KB in (the stream kept flowing until the watcher's timer fired) |
| In the background, after that | 0 % CPU, 0 bytes, connection closed (the simulator suspended the app) |
| Paired Hubs that are gone | the log shows 29–34 "whole read" attempts per 10 min, each waiting 5 s, while the old dev Hubs are unreachable |
| App bundle on the simulator | 48 MB (50 MB debug simulator binary); not the store size |
| Data container | 11 MB, almost all the system's Metal shader cache; Paddock's own files ≈100 KB (settings, hubs, logs) |
| Download size | not measured: needs an App Store build (`stores/ios`, CI `ios.yml`); `disk-0022` owns app size |

What the phone does in the background: push (APNs/FCM) is the only intended path, and there are no background tasks. But the workspace watcher stops only when its current wait ends (up to 60 s direct, 2 min relay), and the relay link, its 10 s resend ticker and the 5 s memory-limit ticker are not stopped on background (`app/phone.go:78-82` uses `OnDidResignActive`; mygo's `Power.OnSuspend` is unused). iOS suspends the app soon; Android may keep it running.

Battery-relevant timers in the foreground: all five tab windows rebuilt on every data change (`app/phone.go:120-131`), the 30 fps working pulse, the 1 s elapsed-time build, and the watcher.

Images and caches: conversation pictures are capped at 96 MiB decoded (`app/nui/pages/session/files.go:65`), the same on the phone, where the Go memory limit floor is 64 MiB; the `nui.Load` cache has no byte limit; attachments have no disk cache, so every cold view downloads them again (memory items: `mem-0022`).

## 5. Remote computers

| Kind | Process | CPU % | RSS / footprint | What it polls or sends at idle |
|---|---|---|---|---|
| Node dialing in (`paddock agentd --node`, joined with `tools/measure/nodejoin`) | node | 0.12 | 26 MB / 13 MB | nothing of its own; the Hub polls it every 3 s with 4 requests (`internal/nodes/link.go:278`) plus a 15 s keepalive. Measured: **54 KB/min node → Hub, 12 KB/min Hub → node** (≈3.3 MB/h, ≈80 MB/day) with no session on the node; the node also relays each poll to its own API over loopback (49 KB/min) |
| | Hub side | 0.18 | – | – |
| Desktop app on a remote Hub (code) | app | – | – | workspace watcher 3 s → 60 s direct, 6 s → 2 min over the relay, 30 s → 5 min when hidden; a full read at least every 5 min; one SSE stream per conversation opened in the last 10 min; mux ping every 15 s (not over the relay); direct-route probe every 30 s → 5 min while on the relay (relay2's area) |

## 6. Browser tool and extension

| Measure | Value |
|---|---|
| When Paddock starts Chrome | on an agent's first browser tool call or the Open button, never at Hub start (`internal/browser/mcp.go:160`) |
| Processes | 5 (main, 3 helpers, crashpad), started with `--no-startup-window`, profile `~/.paddock/browser/profile` |
| Memory | ≈107 MB footprint (76 + 13 + 11 + 7 MB) with no tab open |
| CPU at idle | 0.02 % |
| Stays running | **yes, forever.** It is detached into its own process group (`internal/browser/detach_unix.go:12`) and nothing calls `Browser.Quit` (`internal/browser/cdp.go:30`). The live one has outlived an app restart. |
| Profile on disk | 347 MB (disk-0022) |
| Extension service worker | WebSocket to `ws://127.0.0.1:10333/ext/ws`; ping every 20 s (`internal/browser/ext/background.js:364`) **and** a 30 s alarm that also pings (`background.js:487`), so the MV3 worker never sleeps; with the Hub down it reconnects every ≤10 s forever (`background.js:337-342`). Live traffic: 7.7 KB/min in, 6.3 KB/min out. |

## 7. Findings, ranked by saving

| # | Finding | Evidence (file:line) | Cost now | Proposed fix | Expected saving | Risk to smoothness | Area |
|---|---|---|---|---|---|---|---|
| 1 | The live 0.0.21 app burns a quarter to half of a core with its window closed: its watcher treated every idle read as a change | 0.0.21 `app/client/live.go` (fixed in 0.0.22 by `082c26c9`); reproduced with 0.0.21 on a copy of live data | 23–56 % CPU (avg 47 %), 3,000 ctx switches/s, 1.3 MB/min loopback reads | ship 0.0.22; keep `live_watch_test.go`; add a soak check (CPU of an idle app on a large data set) to the release checklist | ≈25–50 % of a core → 0.2–0.6 % (measured) | none | relay (polling); fixed |
| 2 | Solo conversations and leads are never stopped for idleness | `internal/team/reclaim.go:144` | ≈170 MB RSS (≈320 MB without memory pressure) and 3 processes per idle Claude/Codex conversation, for as long as the Hub runs (one seen alive 25 h) | idle-stop after 30–60 min for programs that can resume, with the existing guards and the two missing Orca checks | 170–320 MB per idle conversation | next prompt waits 2–5 s for the restart | new work |
| 3 | Paddock's Chrome is never stopped | `internal/browser/detach_unix.go:12`; no caller of `internal/browser/cdp.go:30` | 5 processes, ≈107 MB, for days; outlives the app | stop it after 20–30 min without a browser tool call (when Paddock launched it and the person has no window open in it); stop on Hub quit | ≈107 MB + 5 processes | next browser call waits 1–2 s; open tabs are lost (sign-ins stay in the profile) | new work |
| 4 | Phone redraws all five tab windows on every data change | `app/phone.go:120-131` | 15.7 % CPU while a conversation streams, 22× the desktop on the same stream | invalidate only the selected tab; `OnSelect` already redraws a tab when shown | most of the phone's streaming CPU (estimate 60–80 %) | a hidden tab is built when selected (one frame) | new work |
| 5 | Phone pulls a lot even when idle | phone watcher and streams (`app/client/live.go`, `live_session.go`) | 95 KB/min idle on Overview (5.7 MB/h); 1.27 MB/min while streaming | relay2 already works on bundles, 304s and merged wakes; measure again after | – | – | relay |
| 6 | Two Paddock helper processes per conversation (`acp-native`, `mcp-bus`), and mcp-bus polls every 10 s forever | `internal/team/hub.go:382-421`, `internal/mcpbus/client.go:117`, `internal/agentd/registry.go:268-276` | ≈33 MB RSS (≈20 MB footprint) and 2 processes per conversation; 0.1 req/s per solo session | HTTP MCP endpoint in the Hub for Claude/Codex; drivers in-process; back off the poll to 60 s | ≈33 MB and 2 processes per conversation | a driver panic must not take agentd down | new work (memory-adjacent) |
| 7 | Hub timers poll data the Hub itself produces | `internal/hubserve/hubserve.go:513`, `poollend.go:60`, `internal/remote/server.go:838`, `internal/team/hub.go:238`, `internal/team/secretary/brief.go:237,260`, `internal/planner/runner.go:77` | ≈100 wakeups/min, ≈6 sqlite queries/s, ≈1,300 loopback requests/h; 0.3–0.6 % CPU idle | one in-process change signal; Secretary returns early when off; 30–60 s safety nets | ≈95 % of idle Hub wakeups; idle CPU ≈0.4 % → ≈0.05 % (estimate) | an event missed until the safety net (≤60 s) | new work |
| 8 | The Hub polls every dial-in node every 3 s with 4 requests | `internal/nodes/link.go:278` (SSH nodes the same) | 54 KB/min node → Hub + 12 KB/min back (≈80 MB/day per idle node) | follow the node's event stream; poll every 30 s when no client watches the node | ≈90 % of idle node traffic | node status up to 30 s late when nobody looks | relay (polling) |
| 9 | Vendor usage is polled every 5 min per account even when nobody looks | `internal/gateway/persist.go:343`, `internal/providers/claude.go:365` | 12 HTTPS calls/h per account; can start Claude Code to renew a login | 5 min only while a client shows quotas or a session runs; 30 min otherwise; no Claude Code start from an idle poll | ≈80 % of the calls | quota numbers up to 30 min old until the page opens (it refreshes on open) | new work |
| 10 | mDNS responder answers the machine's host name and multicasts every answer, with no rate limit | `internal/relay/mdns.go:163-203` | live: 24 KB/min multicast out (≈1.4 MB/h) that wakes every phone and laptop on the LAN; 68 KB/min parsed in | answer only the service and instance names (mDNSResponder owns the host name); at most one multicast answer per second; known-answer suppression | most of the 24 KB/min | none | relay (LAN discovery) |
| 11 | The hidden desktop app keeps polling its own Hub at foreground speed | `app/client/live.go:300-304`; only Hide/Minimize call `SetForeground(false)` (`app/desktop.go:80`) | 3–60 s reads plus a full read every 5 min; 163 KB/min on real data | away limits (30 s → 5 min) for the local source too; also treat a closed window as away | ≈80 % of the hidden app's reads | first open after a long hide shows data up to one read old (it reads at once on show) | relay (polling) |
| 12 | Desktop timers that never stop, and a Devices page that renews its pairing code forever | `app/tray.go:61`, `app/hubhost.go:51`, `app/thisnode.go:236`, `app/nui/pairphone.go:169-182,207-209` | ≈1.7 timer wakeups/s; a full build every second and a Hub request every 10 min while a Devices page is left open | event-driven tray and host checks; tick only while the code is on screen; no auto-renew | ≈1.5 wakeups/s; 144 needless code requests/day | none | new work |
| 13 | 30 fps pulses and 1 s full builds while a turn runs | `app/nui/widgets.go:637`, `app/nui/pages/board/graph/nodes.go:128,144`, `edges.go:188`, `app/nui/pages/session/worknow.go:64,217`, `thinking.go:45` | small on macOS (desktop 0.7 % while streaming); continuous GPU work on Windows/Linux even when covered, and on the phone | 10–12 fps pulses; `Painter.After(1s)` for the elapsed label; honour Reduce Motion | ≈60 % of animation repaints | a 1.2 s pulse at 12 fps still looks smooth | new work |
| 14 | Deliverable images and browser shots re-downloaded and decoded at full size on every workspace change | `app/nui/deliverview/helpers.go:60`, `imageset.go:50`, `app/nui/pages/library/browser/browser.go:627` (keys without `keep:`, `app/nui/app.go:185`) | a full download and decode every ≈3 s while an image is shown and agents work | `nui.KeepPrefix` keys (the version is already in them); decode shots at 480 px | network and decode work for every shown image | none | memory |
| 15 | Phone background: streams stop late, relay link and timers stay on; gone Hubs are retried every ≈20 s | `app/phone.go:78-82`, `app/memlimit.go:67`, `internal/relay/device.go:142-152`; phone log | 238 KB and 0.17 % CPU in the first background minute; 29–34 timed-out reads per 10 min for dead Hubs | on `Power.OnSuspend`: close streams and the relay link, stop the memory timer; back off dead Hubs to minutes | the first background minute; dead-Hub retries | none | relay |
| 16 | Extension keeps its service worker awake twice over and reconnects every 10 s forever | `internal/browser/ext/background.js:364,487,337-342` | 7.7 KB/min in, 6.3 KB/min out; a Chrome extension process kept alive | keep only the 30 s alarm; back off reconnects to 1 min after a few failures | ≈half the pings | none | new work |
| 17 | Team reclaim waits 30 min | `internal/team/reclaim.go:41` | an idle member holds ≈170 MB for 30 min | 15 min | ≈170 MB × 15 min per finished member | more resumes for slow leads | new work |

## 8. Notes for the teammates

- **relay2-0022**: findings 1 (fixed), 5, 8, 10, 11, 15. Phone numbers to compare against after your changes: idle Overview 95 KB/min, streaming 1.27 MB/min, node link 54 + 12 KB/min.
- **mem-0022**: finding 14, the phone picture cache (96 MiB cap against a 64 MiB memory floor), the unbounded `nui.Load` cache. Footprints here: app 48–53 MB, Hub 19–35 MB, phone 52–68 MB, under heavy memory pressure.
- **disk-0022**: the browser profile (347 MB), the simulator bundle (48 MB; store size not measured).
- Leftover processes on this machine, not started by this audit and not touched: a dev agentd on 4536 (25 h, one idle Claude tree through the old ACP adapter) and a `./paddock gateway` on 4535 (24 h).
