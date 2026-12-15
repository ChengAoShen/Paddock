<div align="center">

<img src="docs/images/logo.png" width="128" alt="Paddock">

# Paddock

### 一眼看懂你的 Agent 团队在做什么。

**只看汇报，不翻对话。** 当老板，不当监工。

<sub>Claude Code · Codex · Kimi Code · OpenCode 等，一个团队，所有设备</sub>

<a href="https://github.com/ChengAoShen/Paddock/releases/latest"><img src="https://img.shields.io/github/v/release/ChengAoShen/Paddock?style=flat-square&color=1f6feb&label=release" alt="Release"></a>
<img src="https://img.shields.io/badge/platform-macOS%20%7C%20Windows%20%7C%20Linux%20%7C%20iOS%20%7C%20Android-111111?style=flat-square" alt="Platforms">
<a href="https://github.com/egoist/mygo"><img src="https://img.shields.io/badge/built%20with-Go%20%2B%20MyGo-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Built with Go and MyGo"></a>
<a href="LICENSE"><img src="https://img.shields.io/github/license/ChengAoShen/Paddock?style=flat-square" alt="MIT License"></a>

**[官网](https://paddock.ing/zh/)** &nbsp;·&nbsp; **[文档](https://paddock.ing/zh/docs/)** &nbsp;·&nbsp; **[下载](https://github.com/ChengAoShen/Paddock/releases/latest)** &nbsp;·&nbsp; **[X](https://x.com/Paddock_ADE)**

<sub>[English](README.md) · **简体中文**</sub>

<br>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/board-dark.png">
  <img src="docs/images/board-light.png" width="900" alt="Paddock 团队看板：多个项目里的 Agent 关系图、右侧审批列表、底部订阅额度">
</picture>

</div>

<br>

## 看起来是这样

- **汇报页上的三张卡片。** 一个 Agent 做完了：摘要、改了哪些文件、一张截图。一个卡住了，问你要一个令牌。一个审查员发现了问题，把活退给作者。你读三张卡片，不用点开任何一个对话。
- **在手机上批准。** Agent 需要你拿主意，手机上出现一张卡片，点一下它就接着干。右滑允许，左滑拒绝。
- **Claude Code 和 Codex 在同一个团队。** 主控把活派给不同厂商的 Agent。对话连同图片、工具结果和文件改动，一键就能交给另一家的 Agent 接着做。
- **把团队存成模板。** 一个团队跑顺了，存下来，下次一键启动，也可以分享给别人。分享出去的模板不带密钥，也不带免审批。

## 亮点

- **汇报优先**：每个 Agent 做完一件活都交一份短汇报：做完、失败或卡住，三行摘要，改了哪些文件，交付了什么。你可以接受，可以带着意见退回，想看时才打开对话。
- **看清整个团队**：关系图看分工，时间线看过程，看板列看状态。真正轮到你的审批集中在一处，其余的由派活的 Agent 自己处理。
- **多种使用方式，一键启动**：单个 Agent、主控派活、多版本择优、流水线、朝目标做到底，还有自动开工的规则。
- **各家厂商，一个团队**：Claude Code、Codex、Antigravity、Kimi Code、OpenCode 等并肩工作，默认各用各的订阅。
- **机器和手机连成一张网**：不同机器里的 Agent 一起干活；手机上看进度、做审批。
- **秘书 Bot**（默认关闭，需要你打开）：替你盯着所有团队，只汇报需要你处理的事。
- **自动挑账号**：同一家有几个账号时，每个新对话自动挑最合适的那个，用完自动换下一个；用别家的模型时，可以借别家的账号。
- **热门技能和 MCP，一键安装**：内置目录，装到你用的每个 Agent 程序里。
- **Go 原生**：界面原生绘制，不用网页引擎，内存占用小。

## 快速开始

**安装**（在 [paddock.ing](https://paddock.ing/zh/) 下载，或 [GitHub Releases](https://github.com/ChengAoShen/Paddock/releases/latest)）：

| 系统 | 下载 | 或在终端里 |
|---|---|---|
| **macOS** | Apple 芯片或 Intel 的 `.dmg` | `curl -fsSL https://dl.paddock.ing/latest/install.sh \| sh` |
| **Windows** | `paddock-setup-…-amd64.exe`（或 `arm64`），或便携版 `.zip`：解压后运行 `Paddock.exe` | `irm https://dl.paddock.ing/latest/install.ps1 \| iex`（PowerShell） |
| **Linux** | `.deb` 或 `.rpm` | `curl -fsSL https://dl.paddock.ing/latest/install.sh \| sh` |
| **Android** | `.apk` | |
| **iOS** | [App Store](https://apps.apple.com/app/id6844312808) | |

**第一次使用**：

1. 打开 Paddock，选择**使用这台机器**。它会找到你已安装的 Agent，其他的一键装好。
2. 在**订阅**里加入你的订阅。
3. **新建**：选项目和 Agent，写下任务，开始。
4. **设备 › 配对设备**，用手机上的 Paddock 扫码。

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
| 朝目标做 | 一个 Agent 一直做到目标达成；可以用一条检查命令来判定 |
| 流水线 | 按阶段接力：设计 → 实现 → 测试 → 文档 |
| 自动规则 | 到时间、有推送、PR 打开、CI 失败、文件变化，或某个 Agent 做完时自动开工 |

任何团队都可以设成做完后**审查**：由另一个 Agent（默认用另一家厂商的模型）来审，不通过就发回，最多 N 轮。

做到一半，还能把一段对话**拆分**成几条并行的线，每条线只带它需要的上下文；做完再**合回来**，代码和对话纪要一起回到原对话。

### 跨厂商 Agent

支持 Claude Code、Codex、Antigravity、DeepSeek Harness、OpenCode、Qwen Code、Kimi Code、Copilot CLI、Pi、Hermes、OpenClaw、Cursor CLI、Cline、Grok Build、Qoder、Goose 等，每个 Agent 都能一键指向额度池，也可以直连自己的订阅。

### 请求去向

**路由与分组**把最近 5 分钟、1 小时或今天的请求画成流向：谁在请求、请求的是哪个模型或分组、实际由哪个模型回答、记在哪个账号上。分组是一个名字代表几个模型（`group/coding`、`group/cheap`……），额度池挑合适的用，账号用完就换下一个。

<img src="docs/images/routing-light.png" width="900" alt="路由与分组：请求从 Agent 经分组流向模型和实际使用的账号">

### 扩展：技能和 MCP 服务器

**扩展**按分类列出 GitHub 上热门的技能和 MCP 服务器（热门、本周新增、编程、网页、文档、设计……）。每一项都写明来源仓库、作者、星标和许可证，以及安装会做什么，看过再装。技能一键安装；MCP 服务器先打开详情。Paddock 链接到作者的仓库，从固定的提交安装到你用的每个 Agent 程序，也能一处更新、处处移除。

<img src="docs/images/extensions-light.png" width="900" alt="扩展：一行行热门技能，带仓库、星标和安装按钮">

### 一张 Agent 网，装进口袋

自己的机器、公司的机器、学校服务器上的 Agent 联动协作：SSH 一键部署（服务器上无需安装）或配对码加入，主控可以把任务派到另一台机器上。iOS、Android 加入同一张网：右滑允许、左滑拒绝审批，查看进度，继续对话。

### Go 原生

后端、网关、桌面与手机客户端全部用 Go 编写，界面由 GPU 原生绘制，不用网页引擎，用最低的内存占用实现最多的功能。

隐私：Paddock 不收集任何统计。有两个开关，默认都关：把密钥遮盖后再发给厂商（**设置 › 网络与隐私**），以及在局域网里把额度池共享给你的其他机器（**设备**）（[详情](https://paddock.ing/zh/docs/privacy/)）。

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

## 参与贡献

欢迎报告问题、提想法和发 Pull Request：见 [CONTRIBUTING.md](CONTRIBUTING.md)。在 App 里，**设置 › 诊断 › 报告问题**会替你填好一份 issue。

## 许可

[MIT](LICENSE)
