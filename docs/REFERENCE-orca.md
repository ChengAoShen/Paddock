# 审计 5：Orca 与 Paddock 对照，给全面整理用（2026-12-14）

对象：Orca `stablyai/orca` 1.4.214（浅克隆，只读，没有运行它的任何脚本），Paddock 工作树 `053d0bb18df7`（只读）。
上一份对照 `docs/REPORT-orca-0.0.20.md` 讲过工作目录的命名、分支、清理和初始化，本文不再重复，只在第 7 节补两点。
下文 Orca 的路径都相对于它的仓库根目录。`docs/site/content/docs/...` 是它的用户文档，`src/...` 是代码。

---

## 0. 先说结论

1. **Orca 的代码一点也不简单，简单的是它的产品模型。** 不算测试，`src/` 下约 360 万行 TS（`src/main` 190 万、`src/renderer` 160 万），另有 Rust 原生模块、Expo 手机 App、云端中继。Paddock 全部 Go 代码约 25 万行。所以对 Paddock 来说，“像 Orca 一样简单”说的是**概念少**，不是代码少。
2. Orca 用户面对的概念只有四个：**工作区（worktree）→ 里面的 Agent 会话（终端或聊天）→ 账号 → 通知/收件箱**。团队、协调、Bot、自动化都是可选的，而且大多默认隐藏或标着“实验”。
3. Orca 刻意**不做**的三件事，正好是 Paddock 现在最乱的三块：
   - **不转发模型流量**。每个 CLI 用自己的登录直连厂商；多账号就是多个登录目录，“Orca does not pool quota across accounts”（`docs/site/content/docs/agents/codex-hot-swap.mdx`）。
   - **自己没有一套权限引擎**。默认用每个程序自己的“全自动”参数，理由是“the worktree itself is the sandbox”（`docs/site/content/docs/model/agents-sessions.mdx`）。聊天界面里的 4 个模式直接映射成程序自己的模式。
   - **多 Agent 协调是可选的 CLI 加 skill**，不是常驻的团队对象。协调面板默认关闭（`experimentalOrchestrationPanel: false`，`src/shared/settings/default-experimental-settings.ts`）。
4. `docs/DESIGN-权限通讯额度-0.0.22.md` 的方向（默认直连、用程序自己的模式、多账号就是多个登录目录）**和 Orca 现在的做法一致**。Orca 已经把其中几处难点做完了，最值得直接照抄的是：**几个账号目录共用同一份对话记录（用链接，不复制）**、**换号顺序就是用户排好的顺序**、**plan 不算权限模式**。
5. Paddock 做得更多、而且有理由保留的：跨厂商额度池（作为高级选项）、多版本择优、顾问、带检查命令的目标、事件触发的规则，以及电脑和手机共用一套 Go 代码（Orca 要维护 Electron 和 React Native 两套）。

---

## 1. 整体架构（进程、主进程和界面、运行时、持久化）

### Orca
- **Electron 三件套**：`src/main`（主进程，`package.json` 的 `main: ./out/main/index.js`）、`src/preload`、`src/renderer`（React，状态在 `src/renderer/src/store`）。主进程和界面之间的通道在 `src/main/ipc`（约 930 个文件）。
- **终端守护进程**：`src/main/daemon`（`daemon-entry.ts`，以及 `src/main/daemon/AGENTS.md` 里的 socket 归属协议）和 Rust 写的 `native/orca-terminal-host`。PTY 和 Agent 进程归守护进程管，App 重启或升级时它们不断（`src/main/provider-relay/*`、`src/main/provider-process/*`）。
- **无界面服务器**：`src/main/orcad`（`main.ts`，对应 `orca serve`）。它和桌面 App 是同一个运行时，“server owns projects, worktrees, terminals, and agent processes; clients are the UI”（`docs/site/content/docs/ways-to-run.mdx`）。
- **CLI**：`src/cli`，即 `orca`。Agent 和协调者都通过它操作 Orca（见第 3 节）。
- **云端**：`cloud/apps/{relay,push,connector-wake,...}`，负责手机中继、推送，以及 Bot 接 Slack、Linear、GitHub。
- **持久化**：配置和窗口状态是 JSON 快照（`src/main/persistence/atomic-snapshot-writer.ts`、`loading-store/store.ts`）。协调数据放在 SQLite（`src/main/runtime/orchestration/db/orchestration-db.ts`）。对话记录**以程序自己写在磁盘上的为准**，Orca 去扫描（`src/main/native-chat/transcript-discovery`，以及 `docs/site/content/docs/agents/session-history.mdx`：“Orca reads each agent's own on-disk session store”）。结构化聊天另有一份日志，用来恢复和判断一条消息到底发出去没有（`src/main/native-chat/agent-session-journal`）。
- **功能开关**：新功能先放进“实验”，默认关；退役的功能直接不再给新用户（`default-experimental-settings.ts`；Agent 看板“no longer offered to new users”）。退役的命令保留名字，执行时不做任何事，只返回提示文字告诉 Agent 改用什么（`docs/site/content/docs/cli/orchestration.mdx` 的 “Legacy commands retired”）。

### Paddock
- 一个 Go 二进制里有网关（3535）、agentd（3536）、Hub/设备（3537）三个服务；App 是 MyGo，电脑和手机用同一套代码；中继是 Cloudflare Worker。分五层，有守卫测试（`docs/CODE.md`、`internal/layers_test.go`）。
- 持久化：SQLite（`internal/store`，`modernc.org/sqlite`）加 `~/.paddock` 下的文件。

### 采纳 / 不采纳
- **采纳：退役机制。** Paddock 的旧团队工具（`read_inbox`、`consult`）、旧的模式切换、旧路由入口，照 Orca 的做法处理：名字留着，调用时不做事，返回一行“改用 X”。不必一直维护两套行为。0.0.22 设计里写的“保留兼容”可以就按这个意思实现。
- **采纳：“实验”开关作为功能的停放处。** 还没站稳的功能（关系图上编辑团队、秘书 Bot 的中央调度、额度池、请求去向流向图）放到 设置 › 实验，默认关。代码不用删，但不出现在默认界面上，也不进默认的说明文档。（关系图编排已批准在 0.1.0 前上线，可以先放实验区再转正；这一条需要 owner 定。）
- **采纳：直连默认之后，无界面 Hub 只要一条命令。** 现在要起 `paddock gateway`、`paddock agentd --detach`、`paddock hub` 三个进程（`docs/HUB.md`）。直连成为默认后，网关只在额度池打开时才需要。建议改成一条 `paddock serve`，网关按需在同一进程里启动。Orca 就是一条 `orca serve`。
- **不采纳：Electron、Rust 守护进程、React Native 手机 App 这一整套。** Paddock 一套 Go 代码覆盖电脑和手机，维护成本低一个数量级，是 Paddock 的优势。
- **不采纳：以程序自己的对话记录为唯一来源。** Paddock 有交接、拆分、回退、审查卡片，这些是 Paddock 自己的数据，需要自己的库。不过“恢复会话”可以学 Orca：直接用程序自己的 resume，不在 Paddock 里重放。

---

## 2. Agent 模型：怎么启动、终端还是结构化、权限、用不用程序自己的模式

### Orca
- **两种界面，同一个会话**：每个程序可以选 “Chat | CLI”（`docs/site/content/docs/agents/native-chat.mdx`）。
  - 终端（CLI）：PTY 里跑原生 TUI。状态来自程序的 hook 和 OSC 7501 标题序列，hook 优先，OSC 7501 兜底（`src/main/agent-hooks/README.md`、`src/shared/program-status/presentation.ts`）。
  - 结构化聊天：Claude 走官方 Agent SDK（`src/main/claude/claude-agent-sdk-loader.ts` 加载 `@anthropic-ai/claude-agent-sdk`，以及 `claude-stream-json-connection.ts`）；Codex 走 app-server（`src/main/codex/app-server`、`src/main/codex/structured`）；其余约 20 个程序走 ACP，每个程序一个“方言”文件（`src/main/acp/acp-dialects/*-dialect.ts`）。
  - 两种界面之间可以互转：“Continue in terminal” 和 “Continue in chat” 都是用程序自己的 resume 复制一份新会话。
- **启动参数**：默认带上各程序的“全自动”参数：Claude `--dangerously-skip-permissions`，Codex `--dangerously-bypass-approvals-and-sandbox`，Gemini `--yolo`。理由是工作目录就是沙箱。可以在 设置 › Agents 里改每个程序的启动参数，也可以恢复默认（`docs/site/content/docs/model/agents-sessions.mdx`，`src/shared/agent-launch/permissions/tui-agent-permissions` 的 `YOLO_TUI_AGENT_ARGS`）。
- **权限模式就是程序自己的模式**，一共四个：`ask | accept-edits | auto | full-access`（`src/shared/agent-launch/permissions/agent-chat-permission-values.ts`）。另有一个 `own`，意思是不传参数，用程序自己设置里的默认模式。
  - Claude：ask→`default`，accept-edits→`acceptEdits`，auto→`auto`，full-access→`--dangerously-skip-permissions`（`src/main/claude/structured/launch/claude-structured-permission-options.ts`）。
  - Codex：映射到 `approvalPolicy` 和 `sandbox`（`src/main/codex/structured/turns/codex-structured-turn-permission.ts`）。
  - 全局设置只有三档：Manual、Auto、Yolo。
- **Plan 不是权限模式**：“Plan mode and permissions are separate”。`/plan` 是聊天上的一个状态标记，退出时回到原来的模式（`src/main/claude/structured/permissions/claude-plan-approval-mode.ts`：模式取 `launchIntent` 或 `firstRootInit`，plan 本身不算）。
- **审批**：程序提问时，在对话里显示问题卡片，同时发一条“需要你”提醒。Orca 没有自己的危险命令检查。Codex 的自动审查拒绝某个操作时，给一个“Approve once”。
- **子 Agent**：程序自己开的子 Agent 显示为父会话下面的子行，可以点进去看它的对话记录（`docs/site/content/docs/agents/claude-code.mdx`）。
- **休眠**：实验功能，默认关。条件很严：已完成、标签页不在屏幕上、之后没有输入、程序能 resume、没有未结束的派活、没有还活着的子 Agent。唤醒时用程序的 resume（`docs/site/content/docs/agents/hibernation.mdx`）。

### Paddock
- 只有结构化会话：Claude、Codex 走自己的驱动（`internal/native/claude`、`internal/native/codex`），其余走 ACP（`internal/acp`，程序目录在 `internal/agentcfg`）。终端只是 ⋯ 里的“打开终端”。
- 五个模式。现在 Claude Code 实际停在 default，Paddock 逐个工具代为放行（`agentd/modes.go` 的 `ModeMap`，`Native` 没开）；一个主控一天有 1260 次 `allow_once`（见 0.0.22 设计第二节）。Paddock 还有自己的危险命令检查（`agentd/guard.go`，735 行）和策略（`policy.go`，484 行）。权限相关代码约 3,400 行：`approvals*.go`、`modes.go`、`modeswitch.go`、`guard.go`、`policy.go`、`team/delegated_approval.go`。
- 空闲 30 分钟的成员默认停掉（`internal/team/reclaim.go`）。

### 采纳
1. **0.0.22 的“用程序自己的模式”照 Orca 实现，并把 plan 从模式里拿出来。** 模式只留四个：每步询问、自动允许编辑、自动、免审批。“只读规划”改成对话上的一个开关（Plan 标记），开关打开时程序进它自己的 plan，退出时回到原来的模式。这样 0.0.22 设计里的“plan 是临时状态”“派活人在 plan 时，复制它进 plan 之前的模式”两条规则就不需要专门写了。
2. **加一个“用程序自己的设置”（Orca 的 `own`）**：不传模式参数，让程序按自己 `settings.json` 里的 `defaultMode` 运行。这正好回答“Claude Code 自己的模式不能用”的抱怨。
3. **危险检查只在“自动”下作为兜底，其余模式不碰。** 这和 owner 定的“免审批就是免审批”一致。Orca 完全没有这一层；Paddock 留着它，是因为 Paddock 的程序比 Orca 多，有几个程序自己不会问（Pi、Kimi）。但它的范围应该缩到“程序自己不会问的那几个”加“自动”。`guard.go` 和 `policy.go` 可以合并。
4. **新建对话的默认模式**：Orca 默认 full-access，理由是工作目录就是沙箱。Paddock 的队友本来就在各自的工作目录里，可以照做：**队友默认“自动”**（有程序自己的安全审查），主人自己开的对话按设置。这能消掉大部分审批流量。这一条需要 owner 定。
5. **休眠的条件照 Orca 补齐**：没有未结束的派活、没有还活着的子 Agent、程序能 resume，才休眠。Paddock 现在按“空闲 30 分钟、没有待办”判断，可以补上后两条。

### 不采纳
- **终端优先、PTY 加 OSC 状态识别。** Paddock 是结构化优先，状态从 ACP 事件来，比解析终端可靠。Orca 走终端，是因为它从终端 IDE 起家。
- **默认全部 YOLO**：主人自己开的对话不必跟。Paddock 的用户里有不写代码的（交付物、文档），“工作目录就是沙箱”对他们不一定成立。

---

## 3. 多 Agent 协调（协调者、派活、Agent 之间的消息）

### Orca
- **没有“团队”这个对象。** 任何 Agent 加载 `orchestration` skill（`skills/orchestration/SKILL.md`，75 行，只是个入口，实际指南用 `orca skills get orchestration` 按版本取）就成了协调者。工人是嵌套在它下面的子工作区。
- **通讯方式是 shell 命令，不是 MCP**：`orca orchestration task-create / worker-start / send / ask / check / worker-done`（`docs/site/content/docs/cli/orchestration.mdx`）。
  - 数据模型：Run（命名空间和收件箱）、Task（可以有依赖，组成 DAG）、Dispatch（一次派活尝试）、Message、Decision gate。
  - 代码：`src/main/runtime/orchestration/{coordinator,mailbox,db,crew,workers}`；派活在 `coordinator/dispatch/coordinator-task-dispatch.ts`，给工人的说明在 `workers/launch/worker-dispatch-preamble`。
- **唤醒，而不是等待**：“After starting workers, end your turn. Orca wakes the coordinator when a worker reports, asks, or stops.” 消息送达的逻辑只有一处：`turn-delivery/send-agent-turn.ts`。空闲就作为下一轮交给它，忙就排队，或者插进当前这一轮。
- **工人的约定**（`orchestration.mdx` 的 “Worker contract”）：
  - `worker_done` 只发一次，带 `taskId` 和 `dispatchId`，这样过时的重试不会把错的任务标成完成；
  - outcome 只有 succeeded 和 failed。“finished work is succeeded even when results are bad”。
- **工人的审批**：权限提问作为一条 escalation 消息发给协调者，同时主人看到“允许/拒绝”。协调者默认**只能拒绝**并说明原因。设置里打开“Let coordinators approve worker permission prompts”后才能允许。谁先答算谁的（`src/main/runtime/orchestration/workers/turn-stops/*`）。
- **分组地址**：`@all`、`@idle`、`@claude`、`@codex`、`@worktree:<id>`，范围限定在本 Run 内。
- 嵌套深度默认 4。
- 多版本择优只是一篇教程（“Race three agents”，`docs/site/content/docs/recipes/parallel-agents.mdx`）：开三个工作区，比较 diff，删掉落选的。不是一个功能。
- **Bot**（`src/main/bots`，`docs/site/content/docs/bots/*`）：一个文件夹，里面是身份、记忆、自动化，用你自己的 Claude Code 或 Codex 跑；改代码的活交给工人；需要人的事放在“Needs you”。Bot 默认打开。

### Paddock
- 团队对象有四种形状：单个、主控加工作 Agent、多版本、执行者加顾问（`internal/team/teams.go`）。
- 团队工具走 MCP，12 个（`internal/mcpbus/tools.go`）；秘书另有 18 个。0.0.22 计划把主要说明精简到 delegate、send_message、report 三个。
- 队友的审批先给派活人 60 秒，派活人不处理再给主人（0.0.22 设计第二节第 6 条）。
- 不支持 MCP 或 MCP 有问题的程序（Pi、Hermes、Codewhale）**没有团队工具**（`docs/AGENTS.md` 兼容表）。

### 采纳
1. **加一个 CLI 后备：`paddock team send|report|delegate`。** 和 MCP 工具做同样的事，给 MCP 用不了的程序（Pi、Hermes、Codewhale）。这样兼容表里“团队工具：不能”的几行能变成“能”。MCP 仍是主路，CLI 只写在这几个程序的说明里。
2. **工人审批改成 Orca 的方式：同时给主人和派活人，谁先答算谁的；派活人默认只能拒绝。** 去掉 60 秒计时：计时既难解释，又让主人多等一分钟。派活人能不能“允许”，做成一个设置。0.0.22 设计第二节第 6 条按这个改。
3. **派活带编号，report 带回编号**（相当于 Orca 的 `dispatchId`）。同一个队友被派了两次活时，晚到的旧汇报不能把新任务标成完成。改 `delegate` 返回值、`report` 参数，`team/bus.go` 按编号对上。
4. **report 的语义照 Orca 写死**：`done` 表示做完了，结果不好也算 `done`，在正文里写清问题；`failed` 只表示做不下去（没权限、没环境）。写进 `mcpbus/tools.go` 的说明。
5. **`wait_for_message` 从说明里拿掉**，改成“派完就结束这一轮，回复会自动送到”。Paddock 已经会自动送达（`team/bus.go:290`），而让 Agent 阻塞等待，会白白占着一轮和额度。
6. **团队的四种形状，在概念上收成“一个 Agent，加上它派出去的人”。** “多版本”和“顾问”变成动作：“让 N 个 Agent 各做一版”“给它加个顾问”，不再是创建团队时必选的形状。代码可以不动，改的是新建菜单和 CONCEPTS.md 的写法。需要 owner 定。

### 不采纳
- **Run、Task DAG、Decision gate 这一整套。** Orca 自己都把面板关了，命令也退役过一轮（`run`、`coordinator-start` 已经不做任何事）。Paddock 的“主控派活、成员汇报”已经够用。
- **只靠 shell 命令通讯。** shell 命令在“每步询问”下每次都要批，MCP 工具可以单独放行。所以 CLI 只做后备。
- **Bot 默认打开。** owner 定过秘书 Bot 默认关、要有订阅才能开（`SPEC-界面.md` §8），理由是它持续耗额度，这条理由成立。不过可以学 Orca 的**实现方式**：秘书就是一个普通对话，加上一个角色和一套工具。现在 `team/secretary*.go` 约 2,300 行，其中 `propose_plan*` 六个工具可以收成一个带 `action` 参数的工具。

---

## 4. 账号、订阅、额度（转不转发模型流量）

### Orca
- **不转发。** 每个程序用自己的登录直连厂商。Orca 只尊重用户自己设的 `ANTHROPIC_BASE_URL`（`src/main/claude/structured/startup/claude-external-auth.ts`），自己不起网关。
- **多账号就是多个登录目录**：
  - Claude：`<数据目录>/claude-profiles/<id>/home`，用 `CLAUDE_CONFIG_DIR` 启动（`src/main/claude-accounts/profiles/claude-profile-homes.ts`、`structured/launch/claude-launch-destination-home.ts`）。
  - Codex：每个账号一个 `CODEX_HOME`（`src/main/codex-accounts/managed-homes/*`）。
  - Antigravity：只有一份登录，切换的是这一份（`docs/site/content/docs/agents/antigravity-accounts.mdx`）。
- **对话记录在几个账号目录之间共用，用链接，不复制**：
  - Claude：把每个账号目录里的 `projects`、`session-env`、`file-history`、`shell-snapshots`、`todos`、`paste-cache`、`tasks`、`plans`、`transcripts` 链接到 `~/.claude` 的同名目录；`history.jsonl` 合并（`src/main/claude-accounts/profiles/setup/claude-profile-history.ts` 的 `CLAUDE_PROFILE_HISTORY_DIRS`，`claude-profile-sharing.ts`，`claude-profile-prompt-history.ts`）。所以换号后 `--resume` 直接能接上。MCP 的登录也共用。
  - Codex：链接 `sessions`、`archived_sessions`、`history.jsonl`，默认打开（`src/main/codex-accounts/runtime-home/routing/codex-history-sharing.ts`）。`~/.codex/config.toml` 同步进每个账号目录（`managed-homes/codex-config-mirror.ts`）。
- **“System default”就是列表里的一行**：代表 `~/.claude` 或 `~/.codex` 里你自己的登录。Orca 不改它，也不问要不要导入。
- **自动换号**（`src/main/providers/accounts/automatic-account-switch.ts`、`next-account-resolution.ts`）：
  - 只在“确认额度用完”时换，等这一轮结束后，用下一个账号重启并 resume；
  - 选哪个：“First later saved signed-in account in order that can open history and is not cooling down”，也就是**用户排好的顺序**，跳过冷却中的；
  - 对话里显示“正在自动换号”。
- **用量**：用程序自己的登录令牌查厂商的用量接口（Claude 是 `api/oauth/usage`，窗口在前台时约 15 分钟一次），查不到就读 Claude Code 状态栏里报告的数据（`src/main/rate-limits/providers/claude/*`，`docs/site/content/docs/agents/usage-tracking.mdx`）。
  - 显示在**状态栏的一个小组件**上，点开是各厂商的列表，最紧的排最前；超过 80% 变成警告色。
  - 额度重置后，被打断的对话默认自动继续（`native-chat.mdx`）。

### Paddock
- 有网关（`internal/gateway` 约 1.09 万行）、Claude 桥（`claudebridge` 约 8,400 行）、格式转换（`translate` 约 3,400 行）、额度池（`pool`）和厂商（`providers` 约 5,800 行），合计约 3 万行，在转发和跨厂商借用上。
- 现在默认走额度池，“程序自己的登录”和“额度池账号”是两份列表。
- 0.0.22 设计已改为：默认直连，自家的模型直连，别家的模型经网关，账号只有一份，换号时“把对话记录复制到下一个账号的目录”，换号顺序按 `pool/cost.go` 的用量排序。

### 采纳（直接改进 0.0.22 设计第一节）
1. **换号时不复制对话记录，改成一开始就让所有账号目录共用记录目录**（照 Orca 上面列的那几个目录做链接）。
   - 好处：resume 永远能接上；没有“复制到一半”的状态；也不会有两份记录分叉。
   - 设计里“要先验证：对话记录放在登录目录里，要复制过去”这一条可以换成“建账号目录时链接共用目录”。
   - Windows 上用硬链接或目录联接。Orca 在 `claude-profile-prompt-history.ts` 里专门处理过 Windows。
2. **换号顺序先用“用户排的顺序，跳过冷却中的”。** 按用量排序作为以后的增强。前者用户看得懂、也好测；后者要先有每个账号可靠的用量读数。设计里“先换哪个号：按各家的用量……复用 cost.go 的排序”可以降成第二步。
3. **程序默认位置里的登录不弹窗询问，直接作为列表里的一行“本机登录（系统默认）”。** 设计里“第一次打开时问一次要不要加进列表”可以删掉，少一个弹窗、少一个状态。
4. **用量读法照 Orca**：用程序自己的令牌查厂商用量接口，读不到就用状态栏数据。直连之后 Paddock 不再经手请求，网关里的计数对直连对话已经没有意义，必须换数据来源。（`docs/REPORT-用量-magpie-0.0.21.md` 可能已经写过同样的结论，实现时对一下。）
5. **额度显示收成“一个状态 chip 加一个浮层”**，而不是“额度”“路由”两个整页再加一个“请求去向”小组件。直连之后，“请求去向”和“路由”只对经网关的对话有意义，应该跟着额度池一起进“高级”。设计里的“模型与账号”一页保留，用来管理账号；日常看额度用 chip。
6. **额度恢复后自动继续，默认打开**：Paddock 的目标已经会“等待”（`agentd/allowance.go`）；普通对话也照做，并在提示卡片上给一个“不要继续”。

### 不采纳
- **完全去掉网关。** 跨厂商借用（Claude Code 用 sol、Codex 用 opus）是 Paddock 的卖点，Orca 明确不做。按 0.0.22 设计，它作为“选了别家模型才走”的高级路径保留，这是对的。但网关里点名某个程序的代码（`CODE.md`“已知还没分开的地方”：`passthrough.go`、`claude_mode.go`、`search.go`、`allowance.go`……）应该趁这次搬回 `agentcfg`。直连成为默认后，`passthrough.go`（Claude 登录直通）和 `claudebridge` 的使用面会大幅缩小，可以列入下一轮删除候选。

---

## 5. 界面的信息结构（侧栏、工作区卡片、通知、审查和 diff、手机和远程）

### Orca
- **左侧栏**：项目 → 工作区卡片。每张卡片上有分支、PR 状态、关联的 issue，每个 Agent 一行，带状态图标（转圈＝在做，琥珀色问号＝需要你，绿点＝完成，红点＝出错，灰点＝空闲），子工作区折叠成“N children”（`src/renderer/src/components/sidebar/workspace-card/*`，`docs/site/content/docs/model/worktrees.mdx`）。
  - 侧栏有一个过滤菜单，可以隐藏休眠中的、默认分支、自动化建的、CLI 建的工作区。
  - 未读的工作区用粗体显示，不加角标。
- **App 竖条**（`src/renderer/src/components/app-rail/app-rail-destinations.ts`）：Tasks、Automations、Artifacts、Skills、Plugins、Mobile，外加 Activity。每一项都可以隐藏。
- **中间**：当前工作区的标签页和分栏（终端、聊天、编辑器、浏览器）。**右侧栏**：文件、源码管理、CI 检查、会话历史（`right-sidebar/*`）。**状态栏**：额度 chip 和账号切换。
- **看板式“Agent Dashboard”试过，又撤了**：“an experiment that is no longer offered to new users”（`agents-sessions.mdx`）。替代它的是一个按时间排的收件箱 **Activity**：完成的轮次、等你的 Agent、Bot 的“Needs you”。已读和未读在各设备间同步；还需要你回答的条目不能清掉（`docs/site/content/docs/activity.mdx`，`src/renderer/src/attention/*`）。
- **通知**：Agent 从“在做”变成“空闲”时，发系统通知、响一声，卡片上加个标记。结构化聊天成功结束**只标未读，不弹通知**。另有铃铛、Dock 角标、按工作区静音、按机器静音（`docs/site/content/docs/notifications.mdx`）。
- **审查**：diff 里逐行写批注，“Send to agent”把所有批注合成一条消息发出去，可以选发给哪个 Agent（`docs/site/content/docs/review/annotate-ai-diff.mdx`，`src/renderer/src/components/diff-comments`）。
- **手机**：单独的 Expo App（`mobile/`），配对桌面或服务器。重点是：Agent 需要你时推送、快速回复、看聊天和终端、文件、提交、切账号（`docs/site/content/docs/mobile.mdx`）。
- **远程**：四种跑法：本机、SSH 主机、Remote Orca Server、每个工作区一台云 VM。推荐用 Tailscale；`orca serve` 一条命令（`ways-to-run.mdx`、`remote-servers.mdx`）。

### Paddock
- 侧栏分三块：“工作”（总览、看板、对话、计划、交付物）、“资源”（额度、路由、Agent 程序、设备、扩展），以及项目树（秘书、项目 → 任务 → 成员）。
- 总览是小组件网格，默认 7 个，一共 11 种。看板里有关系图、时间线、看板列和审批栏（`docs/SPEC-界面.md` §1–§3）。
- 交付物有批注（`app/nui/pages/deliverables/annotations.go`，在 `pages/session/changes.go` 的改动视图里也能用）。手机有 5 个标签。

### 采纳
1. **一个“需要你”收件箱，作为唯一的注意力入口。** 现在“需要你”分散在总览小组件、看板的“需要你”分段、审批栏、托盘计数和手机推送五处。照 Orca 的 Activity：
   - 只有一个列表：等审批或回答的、完成了待验收的、Agent 发给你的消息；
   - 已读和未读跨设备同步；还需要你回答的条目不能清掉；
   - 其他地方都只显示这个列表的数字或前几条，不各自再算一遍（数据来源只有一处：`app/client`）。
2. **完成通知分两档，照 Orca**：需要你回答或审批的，发系统通知和推送；正常完成的，只标未读、不响。这能大大减少打扰。
3. **看板和总览去重。** Orca 的看板试验撤掉，是因为它和侧栏卡片、收件箱重复。Paddock 的“进行中”“组织结构”“需要你”三个小组件，和看板的关系图、看板列、审批栏是同一批数据的两种画法。建议二选一：
   - 选项 A：看板保留关系图和时间线，“需要你”和“进行中”只在总览出现；
   - 选项 B：总览只放额度、计划、秘书，团队状态都去看板。
   SPEC 已定稿，所以这一条需要 owner 定，但建议至少把“需要你”合成第 1 条里的收件箱。
4. **侧栏的“资源”组缩小。** 照第 4 节：额度变成状态 chip 加浮层，“路由”进“模型与账号”页最下面的“高级”。“资源”组剩下 Agent 程序、设备、扩展，或者全部放进设置。
5. **侧栏成员行上的状态图标统一成五种**，照 Orca 的语义：在做、需要你、完成、出错、空闲。侧栏、关系图、手机都用同一套（放进 `kit`）。
6. **手机默认先打开“需要你”**，而不是小组件总览。Orca 手机 App 的核心就是“被叫到、回一句”。

### 不采纳
- **以工作区（worktree）为一等对象的侧栏。** Paddock 的“项目 → 任务 → 成员”是团队视角，适合 Paddock 有交接、有角色的模型。工作目录列表已经放进项目 Sheet（见上一份 Orca 对照）。
- **编辑器、文件树、浏览器分栏那一整套 IDE。** owner 说过 Paddock “也是一个普通 IDE”，但 Orca 在这上面投入了上百万行，Paddock 只该做最小可用的部分。
- **单独做一个手机 App。** Paddock 共用 MyGo 代码是优势。

---

## 6. Orca 保持简单的做法，以及 Paddock 可以照做的

| Orca 的做法 | 例子 | Paddock 可以怎么做 |
|---|---|---|
| 交给程序自己做，自己不另造 | 权限用程序的模式；对话记录以程序的为准；子 Agent 只显示 | 已经是 CONCEPTS.md 的总规矩。0.0.22 把 Claude Code 的模式交还给它，是这条规矩最大的一处欠账 |
| 不转发模型流量 | 每个程序直连，多账号就是多个目录 | 直连成为默认，网关只在“选了别家模型”时出场 |
| 工作目录就是沙箱 | 默认全自动 | 队友默认“自动”（需要 owner 定） |
| 新功能先进“实验”，用不起来就撤 | Agent 看板撤了，协调面板关了，Activity 是实验 | 设置 › 实验，停放还没站稳的功能 |
| 退役命令只回一句提示 | `orchestration run` 不做事，只告诉你改用什么 | 旧团队工具、旧路由入口照做 |
| 一处判断，处处复用 | 状态只由 `program-status/presentation.ts` 决定；送达只在 `send-agent-turn.ts` | 收件箱、状态图标、额度读数，各只算一处 |
| 用户可读的规则 | 换号按“你排的顺序” | 少用自动打分，多用用户排的顺序 |
| 每个功能一页用户文档 | `docs/site/content/docs/**` | Paddock 的 docs 多数是给开发者的。可以加一份给用户的“怎么做”，每篇一页 |

Orca 也有不值得学的地方：一个功能平均拆成几十个小文件，类似 `window-save-view-*.ts` 那样的切法；各种防回退的“ratchet”脚本有几十个；守护进程 socket 的归属协议本身就要一页长文说明。这些是它规模太大才付出的代价，Paddock 的五层结构加守卫测试已经够用。

---

## 7. 补充上一份对照（工作目录）

- **嵌套的工作区，可以带着子工作区一起休眠或删除。** Orca 的“Sleep → With Descendants (N)”和“Delete with Descendants…”（`worktrees.mdx`）。Paddock 的主控和成员已经是父子关系，“归档团队”时可以给出“连同 N 个成员的工作目录”这个选项，并复用现有的“会不会丢东西”检查。
- **保留下来的分支，批量删除后集中复核。** 批量删除时，git 拒绝删除的分支汇总成一条“复核 N 个分支”（`worktrees.mdx` 的 “Preserved branches”）。Paddock 的“清理已完成成员的副本…”可以在删除之后用同样的方式收尾。

---

## 8. 建议的整理顺序（按收益和风险排）

1. **0.0.22 第一节的改动**：账号目录共用对话记录（用链接）；换号按用户排的顺序；系统登录不弹窗；用量直接查厂商。——直接降低“换号接不上”的风险，而且代码比“复制记录”少。
2. **0.0.22 第二节的改动**：四个模式，plan 改成开关；加“用程序自己的设置”；危险检查只管“自动”和程序自己不会问的几个；工人审批改成“同时给，谁先答算谁的，派活人默认只能拒绝”，去掉 60 秒计时。
3. **0.0.22 第三节补三点**：派活编号；report 的语义写死；拿掉 `wait_for_message`。再给 MCP 用不了的程序加 `paddock team` CLI 后备。
4. **界面**：“需要你”收件箱只有一份；完成通知分两档；额度变成状态 chip；“路由”和“请求去向”进“高级”。
5. **需要 owner 定**：
   - 队友默认“自动”；
   - 团队四种形状收成动作；
   - 看板和总览去重（选项 A 或 B）；
   - 设置 › 实验，以及放进去的功能；
   - 手机默认打开“需要你”。
6. **代码清理**：退役的工具只回提示；网关里点名某个程序的代码搬回 `agentcfg`；`passthrough.go` 和 `claudebridge` 在直连成为默认后评估删除；秘书的 `propose_plan*` 六个工具合成一个；`guard.go` 和 `policy.go` 合并。
