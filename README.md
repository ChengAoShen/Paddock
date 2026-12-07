<div align="center">

<!-- Logo：定稿后替换 design/logo/final 里的图标 -->
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="design/logo/final/paddock-icon-dark.png">
  <img src="design/logo/final/paddock-icon-light.png" width="112" alt="Paddock">
</picture>

# Paddock

### You are the boss, not the supervisor.

**你是老板，不是监工。** 定目标、批关键操作、收交付物，<br>其余的交给跨厂商的 Agent 团队。

我们有了许多马（LLM），有了驯服它们的 Harness，但还缺少一个 Paddock 来一起管理这些马。<br>
<sub>All Plan · All Agent · All Device</sub>

[![License](https://img.shields.io/badge/license-MIT-111111)](LICENSE)
![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)<br>
![macOS](https://img.shields.io/badge/macOS-000000?logo=apple&logoColor=white)
![Windows](https://img.shields.io/badge/Windows-0078D4?logo=windows&logoColor=white)
![Linux](https://img.shields.io/badge/Linux-FCC624?logo=linux&logoColor=black)
![iOS](https://img.shields.io/badge/iOS-000000?logo=apple&logoColor=white)
![Android](https://img.shields.io/badge/Android-3DDC84?logo=android&logoColor=white)

**[下载](#)** &nbsp;·&nbsp; **[概念](docs/CONCEPTS.md)** &nbsp;·&nbsp; **[界面布局](docs/LAYOUT.md)** &nbsp;·&nbsp; **[路线图](docs/PLAN.md)**

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.png">
  <img src="docs/images/board-light.png" width="900" alt="Paddock 团队看板：多个项目里的 Agent 关系图、右侧审批列表、底部订阅额度">
</picture>

</div>

<br>

## 亮点

- **当老板，不当监工**：不用盯着一排终端逐个审批；主控分派、工作 Agent 并行，你只处理关键决定和最终交付。
- **三种视图管 Agent**：关系图看分工，时间线看过程，看板列看状态。
- **统一额度池**：所有订阅、编程套餐、API Key 和本地模型放进一个池子，额度用完自动换账号（也可以关掉）。
- **一键启动工作流**：主控派活、多版本择优、评审循环、流水线、定时触发，选一个就开工。
- **拆分与合回**：一段对话拆成几条并行的线，做完带着代码和纪要合回来。
- **跨厂商 Agent**：Claude Code、Codex、Antigravity、Pi、Hermes 等 20 多个 Agent 统一管理。
- **设备集合**：个人电脑、公司电脑、服务器上的 Agent 联动，SSH 一键部署。
- **手机远程**：iOS、Android 上滑动审批、看进度、继续对话。
- **Go 原生**：最低的内存占用，界面热更新。

## 详细介绍

### 统一额度池

Claude、ChatGPT、Gemini、GitHub Copilot、Grok 等订阅，Kimi、智谱 GLM、MiniMax、百炼、火山方舟、OpenCode Go 等编程套餐，OpenRouter、Vercel、Groq 等聚合平台与按量付费的 API Key，以及 Ollama、LM Studio 本地私有模型，全部放进一个池子。一个账户额度用完，自动切到下一个；路由分组按额度重置时间、轮换、用量或匀速分配请求，把每一份额度用到最满。每个请求去了哪个账号、为什么，路由页上实时可见。

### 关系图 · 时间线 · 看板列

同一个团队，三种看法，随时切换：

- **关系图**：谁是主控、它派出了哪些工作 Agent 和子 Agent、它们之间传了什么消息。缩放时信息量跟着变，远看是状态点，近看是每个 Agent 正在做的事；分组可折叠，多台机器上的 Agent 用颜色区分。
- **时间线**：每个 Agent 在什么时候做了什么、等了多久审批、哪里卡住了，按时间排开，适合复盘一次长任务。
- **看板列**：按状态分列——运行中、等待审批、出错、完成——像管理工单一样管理 Agent。

右侧的**审批列表**把所有 Agent 的请求排成一队，按 Agent 批量允许或拒绝，危险操作单独标红。

### 一键启动工作流

新建任务时选一种协作方式，Paddock 负责把 Agent 组织起来：

| 工作流 | 做什么 |
|---|---|
| 单个 Agent | 一个 Agent 在独立的 worktree 里完成任务 |
| 主控 + 工作 Agent | 主控拆解任务，派给不同厂商的工作 Agent 并行开发，汇总结果 |
| 多版本择优 | 几个 Agent 各做一版，对比后选最好的 |
| 循环直到完成 | 反复迭代，直到测试通过或满足你给的条件 |
| 实现 + 评审循环 | 一个写、一个审，来回直到评审通过 |
| 流水线 | 按阶段接力：设计 → 实现 → 测试 → 文档 |
| 定时 / 事件触发 / 盯守 | 按时间表、git 推送或 GitHub 事件自动开工，或持续盯着某件事 |

做到一半，还能把一段对话**拆分**成几条并行的线，每条线只带它需要的上下文；做完再**合回来**，代码和对话纪要一起回到原对话。

### 跨厂商 Agent

支持 Claude Code、Codex、Antigravity、DeepSeek Harness、OpenCode、Qwen Code、Kimi Code、Copilot CLI、Pi、Hermes、OpenClaw、Cursor CLI、Cline、Grok Build、Qoder、Goose 等，每个 Agent 都能一键指向额度池，也可以直连自己的订阅。

### 设备集合

个人电脑、公司电脑、学校服务器上的 Agent 联动协作。SSH 一键部署或配对码加入，服务器上无需安装，让每一处的算力都联合起来；主控可以把任务派到另一台机器上。

### 手机远程

iOS、Android 加入你的 Agent 网络：右滑允许、左滑拒绝审批，查看进度，继续对话，随身携带一个强大的 Agent 团队。

### Go 原生

后端、网关、桌面与手机客户端都用 Go 编写，用最低的内存占用实现最多的功能；界面支持热更新。

## 和同类产品的对比

据我们调研（2026 年 12 月，以各项目公开的 README 和文档为准），同时做到**统一额度池 + 跨厂商多 Agent 团队 + 多设备 + 手机远程**的，目前只有 Paddock。

| | Paddock | [T3 Code](https://github.com/pingdotgg/t3code) | [Multica](https://github.com/multica-ai/multica) | [Paseo](https://github.com/getpaseo/paseo) | [Orca](https://github.com/stablyai/orca) | [Eta](https://github.com/0xfe-project/eta) |
|---|:-:|:-:|:-:|:-:|:-:|:-:|
| 订阅 / Key 统一额度池，跨账号自动切换 | ✅ | — | — | — | 切换账号¹ | 部分² |
| 跨厂商多 Agent 团队（主控派活） | ✅ | 交接³ | ✅ | ✅ | ✅ | ✅ |
| 关系图 + 时间线 + 看板列 | ✅ | — | 看板 | — | — | 看板 |
| 一键工作流（择优、评审循环、流水线、定时…） | ✅ | — | 部分⁴ | 部分⁵ | ✅ | 部分⁴ |
| 拆分 / 合回对话 | ✅ | — | — | — | — | — |
| 多设备（SSH 部署、配对加入） | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| 手机远程（iOS + Android） | ✅ | ✅ | 仅 iOS | ✅ | ✅ | 侧载⁶ |
| 开源协议 | MIT | MIT | 源码可见⁷ | Apache-2.0 | MIT | MIT |

<sub>¹ 可在 Codex、Antigravity 账号间热切换，不做请求路由。² 内置 Agent 经 CLIProxyAPI 汇集 ChatGPT、Grok 订阅和 Gemini Key；外部 CLI 是否经过它未见说明。³ 一个对话中可换模型、把任务交给另一个 Agent，没有团队编排。⁴ 定时任务、负责人分派。⁵ 通过技能（交接、顾问、委员会）和定时任务。⁶ Android APK、iOS 和鸿蒙需侧载安装。⁷ Apache 2.0 加托管服务、商业嵌入等附加条件。</sub>

## 许可

[MIT](LICENSE)
