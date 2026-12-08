<p align="center">
  <img src="docs/images/logo.png" alt="Paddock" width="128" height="128" />
</p>

<h1 align="center">Paddock</h1>

<p align="center">
  <strong>当老板，不当监工。让所有人都能管理一支 Agent 团队。</strong><br>
  跨厂商 Agent 团队 · 关系图、时间线、看板列 · 一键工作流 · 统一额度池 · 手机远程 · Go 原生，不用 Electron。
</p>

<p align="center">
  我们有了许多马（LLM），有了驯服它们的 Harness，还缺一个 Paddock。<br>
  <sub>All Plan · All Agent · All Device</sub>
</p>

<p align="center">
  <a href="https://github.com/ChengAoShen/Paddock/releases/latest"><img src="https://img.shields.io/github/v/release/ChengAoShen/Paddock?style=flat-square&color=1f6feb&label=release" alt="Release"></a>
  <img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux%20%7C%20Android-111111?style=flat-square" alt="Platforms">
  <a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/built%20with-Go%20%2B%20MyGo-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Built with Go and MyGo"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/ChengAoShen/Paddock?style=flat-square" alt="MIT License"></a>
</p>

<p align="center">
  <a href="README.md">English</a> · 简体中文 · <a href="https://paddock.ing/zh/">官网</a> · <a href="https://github.com/ChengAoShen/Paddock/releases/latest">下载</a>
</p>

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.png">
    <img src="docs/images/board-light.png" width="900" alt="Paddock 团队看板：多个项目里的 Agent 关系图、右侧审批列表、底部订阅额度">
  </picture>
</p>


<br>

## 亮点

- **管理 Agent 的新逻辑**：关系图看分工，时间线看过程，看板列看状态，审批集中处理；对话还能拆分并行、做完合回。
- **多种使用方式，一键启动**：单个 Agent、主控派活、多版本择优、实现 + 评审循环、循环直到完成、流水线、定时与事件触发，选一种就开工。
- **Agent 网与手机**：个人电脑、公司电脑、学校服务器联成一张网，SSH 一键部署；手机随时看进度、滑动审批、继续对话，随身带着一个 Agent 团队。
- **统一额度池**：Claude、ChatGPT、Gemini、Kimi、智谱、OpenCode Go 等订阅和本地模型合在一起，用完自动换账号，把每一份额度用满。
- **Go 原生**：界面原生绘制，不用网页引擎，最低的内存占用做最多的事。

## 快速开始

**安装**（在 [Releases](https://github.com/ChengAoShen/Paddock/releases/latest) 下载）：

- **macOS**：下载 `.dmg`（Apple 芯片和 Intel 通用），或 `curl -fsSL https://github.com/ChengAoShen/Paddock/releases/latest/download/install.sh | sh`
- **Windows**：运行 `paddock-setup-…-amd64.exe`（或 `arm64`），或在 PowerShell 里 `irm https://github.com/ChengAoShen/Paddock/releases/latest/download/install.ps1 | iex`
- **Linux**：`.deb` / `.rpm`，或 `curl -fsSL https://github.com/ChengAoShen/Paddock/releases/latest/download/install.sh | sh`
- **Android**：`.apk`；iOS 即将上架 TestFlight。

**第一次使用**：

1. 打开 Paddock，选择**这台电脑**：它会在 **Agent 程序** 里找到你已安装的 Agent（Claude Code、Codex、OpenCode……），其他的可以一键安装和设置。
2. 在**订阅与额度**里加入你的订阅和 API Key，所有 Agent 都能用这个额度池。
3. 点看板上的**新建**：选项目、工作流和 Agent，写下任务，开始。审批会集中到看板右侧。
4. 手机上：在电脑的 **设备 › 配对设备** 打开二维码，用手机扫码。

**从源码运行**（Go 1.27+）：`cd app && go tool mygo dev`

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

### 一张 Agent 网，装进口袋

个人电脑、公司电脑、学校服务器上的 Agent 联动协作：SSH 一键部署（服务器上无需安装）或配对码加入，主控可以把任务派到另一台机器上。iOS、Android 加入同一张网：右滑允许、左滑拒绝审批，查看进度，继续对话。

### Go 原生

后端、网关、桌面与手机客户端全部用 Go 编写，界面由 GPU 原生绘制，不用网页引擎，用最低的内存占用实现最多的功能。

## 和同类产品的对比

| | Paddock | [T3 Code](https://github.com/pingdotgg/t3code) | [Multica](https://github.com/multica-ai/multica) | [Paseo](https://github.com/getpaseo/paseo) | [Orca](https://github.com/stablyai/orca) | [Eta](https://github.com/0xfe-project/eta) |
|---|:-:|:-:|:-:|:-:|:-:|:-:|
| 订阅 / Key 统一额度池，跨账号自动切换 | ✅ | — | — | — | 切换账号 | 部分 |
| 跨厂商多 Agent 团队（主控派活） | ✅ | 交接 | ✅ | ✅ | ✅ | ✅ |
| 关系图 + 时间线 + 看板列 | ✅ | — | 看板 | — | — | 看板 |
| 一键工作流 | ✅ | — | 部分 | 部分 | ✅ | 部分 |
| 拆分 / 合回对话 | ✅ | — | — | — | — | — |
| 手机远程（iOS + Android） | ✅ | ✅ | 仅 iOS | ✅ | ✅ | 侧载 |
| 开源协议 | MIT | MIT | 源码可见 | Apache-2.0 | MIT | MIT |


## 致谢

感谢 [magpie](https://github.com/yetone/magpie)（MIT）：Paddock 接入各家订阅的部分代码参考并改编自它。

感谢 [LINUX DO](https://linux.do) 社区。

## 许可

[MIT](LICENSE)
