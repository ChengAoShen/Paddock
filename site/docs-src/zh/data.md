# 数据存在哪

Paddock 保存的东西都在你自己的机器上，大部分在 Hub 上，在一个文件夹里。

## Paddock 的数据文件夹 {#folder}

macOS 和 Linux 上是主目录下的 `~/.paddock`。Paddock 0.0.7 及更早的版本放在 `~/.config/paddock`：0.0.8 第一次启动时会把它搬过来，只搬一次，并在原来的位置留一个链接。Windows 上仍是 `%USERPROFILE%\.config\paddock`。想换一个文件夹，在启动 Paddock 前设置 `PADDOCK_HOME`。

| 里面的 | 是什么 |
|---|---|
| `gateway.json` | 额度池的设置：你加的服务商和 API Key、分组、账号顺序 |
| `state.json` | 额度池的状态：用量窗口、冷却中的账号 |
| `accounts/` | 你通过 Paddock 登录的账号，一个账号一个文件夹 |
| `paddock.db` | 项目、团队和它们的消息、审批和审批规则、交付物 |
| `sessions/` | 每段对话的事件 |
| `attachments/` | 发进对话的文件 |
| `workflows.db` | 规则和它们的运行记录 |
| `secretary/` | 秘书 Bot 的文件夹，里面有它的长期笔记 |
| `browser/` | Agent 专用的浏览器：它的配置，包括你在里面登录过的网站 |
| `library/` | 资料库的指令、技能和 MCP 服务器 |
| `backups/library/` | 每次资料库同步前，程序文件原来的样子（最近 20 份） |
| `agents/<程序>/backup/` | Paddock 把程序接入额度池之前，程序自己的文件原来的样子 |
| `routes/` | 路由记录，一天一个文件，保留 7 天 |
| `logs/` | Paddock 的日志，保留 7 天，最多 20 MB |
| `hub.json`、`devices.json`、`remote.json` | Hub 的密钥、已配对的设备、中继设置 |

桌面 App 自己的设置（外观、语言、通知、跟着哪个 Hub）放在系统给应用存数据的文件夹里。

## 你的项目里 {#projects}

团队里每个 Agent 在仓库里 `.paddock/worktrees/` 下自己的 git worktree 里干活，你发给它的文件会复制到那里的 `.paddock/attachments/`。Paddock 会自己清理哪些工作目录、哪些绝不会删：见[工作目录](worktrees#rules)。

## Agent 程序自己的文件夹 {#programs}

Claude Code、Codex 等程序的数据仍放在它们原来的地方（`~/.claude`、`~/.codex`……）。只有你把程序接入额度池、或者同步资料库时，Paddock 才改它们的文件，而且改之前先留副本（见上表）。**Agent 程序** 页上的 **还原**，或者 `paddock agents restore 程序`，把程序的配置放回原样。

## 备份 {#backup}

退出 Paddock（<kbd>⌘Q</kbd>），复制整个数据文件夹。里面有 API Key 和登录信息：备份要妥善保管。

## 全部删除 {#remove}

1. 在 **Agent 程序** 页上，对每个接入过的程序点 **还原**（或者 `paddock agents restore 程序`）。
2. 在项目的 **工作目录…** 面板里归档或删除不再需要的工作目录（见[工作目录](worktrees#project)）。
3. 退出 Paddock，删除数据文件夹和 App。
