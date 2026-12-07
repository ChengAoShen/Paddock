<div align="center">

[English](README.md) · **简体中文**

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="design/logo/final/paddock-mark-white.png">
  <img src="design/logo/final/paddock-mark-black.png" width="140" alt="Paddock">
</picture>

# Paddock

### You are the boss, not the supervisor.

我们有了许多马（LLM），有了驯服它们的 Harness，还缺一个 Paddock。<br>
<sub>All Plan · All Agent · All Device</sub>

[![License](https://img.shields.io/badge/license-MIT-111111)](LICENSE)
![Go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)<br>
![macOS](https://img.shields.io/badge/macOS-000000?logo=apple&logoColor=white)
![Windows](https://img.shields.io/badge/Windows-0078D4?logo=windows&logoColor=white)
![Linux](https://img.shields.io/badge/Linux-FCC624?logo=linux&logoColor=black)
![iOS](https://img.shields.io/badge/iOS-000000?logo=apple&logoColor=white)
![Android](https://img.shields.io/badge/Android-3DDC84?logo=android&logoColor=white)

**[官网](https://paddock.ing/zh/)** &nbsp;·&nbsp; **[下载](https://github.com/ChengAoShen/Paddock/releases/latest)** &nbsp;·&nbsp; **[概念](docs/CONCEPTS.md)** &nbsp;·&nbsp; **[界面布局](docs/LAYOUT.md)** &nbsp;·&nbsp; **[路线图](docs/PLAN.md)**

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.png">
  <img src="docs/images/board-light.png" width="900" alt="Paddock 团队看板：多个项目里的 Agent 关系图、右侧审批列表、底部订阅额度">
</picture>

</div>

<br>

## 亮点

- **管理 Agent 的新逻辑**：关系图看分工，时间线看过程，看板列看状态，审批集中处理；对话还能拆分并行、做完合回。
- **多种使用方式，一键启动**：单个 Agent、主控派活、多版本择优、实现 + 评审循环、循环直到完成、流水线、定时与事件触发，选一种就开工。
- **Agent 网与手机**：个人电脑、公司电脑、学校服务器联成一张网，SSH 一键部署；手机随时看进度、滑动审批、继续对话，随身带着一个 Agent 团队。
- **统一额度池**：Claude、ChatGPT、Gemini、Kimi、智谱、OpenCode Go 等订阅和本地模型合在一起，用完自动换账号，把每一份额度用满。
- **Go 原生**：最低的内存占用做最多的事，界面热更新。

## 详细介绍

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

| | Paddock | [T3 Code](https://github.com/pingdotgg/t3code) | [Multica](https://github.com/multica-ai/multica) | [Paseo](https://github.com/getpaseo/paseo) | [Orca](https://github.com/stablyai/orca) | [Eta](https://github.com/0xfe-project/eta) |
|---|:-:|:-:|:-:|:-:|:-:|:-:|
| 订阅 / Key 统一额度池，跨账号自动切换 | ✅ | — | — | — | 切换账号 | 部分 |
| 跨厂商多 Agent 团队（主控派活） | ✅ | 交接 | ✅ | ✅ | ✅ | ✅ |
| 关系图 + 时间线 + 看板列 | ✅ | — | 看板 | — | — | 看板 |
| 一键工作流 | ✅ | — | 部分 | 部分 | ✅ | 部分 |
| 拆分 / 合回对话 | ✅ | — | — | — | — | — |
| 多设备（SSH 部署、配对加入） | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ |
| 手机远程（iOS + Android） | ✅ | ✅ | 仅 iOS | ✅ | ✅ | 侧载 |
| 开源协议 | MIT | MIT | 源码可见 | Apache-2.0 | MIT | MIT |


## 许可

[MIT](LICENSE)
