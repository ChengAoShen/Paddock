# 命令行

`paddock` 程序在终端里能做 App 能做的事：没有屏幕的服务器上跑的就是它，Hub 添加机器时放到那台机器上的也是它。下载见[安装](install#cli)。`paddock help` 列出所有命令，`paddock help <命令>`（或 `paddock <命令> --help`）看其中一个。不带命令直接运行 `paddock` 只打印帮助，什么也不会启动。

命令分四组：Hub、工作、设置和其他。

## Hub {#hub}

运行这台机器的 Hub，配对设备，添加机器。

| 命令 | 作用 |
|---|---|
| `paddock hub start [--only gateway\|agents\|devices] [--force]` | 在这个进程里运行整个 Hub：模型网关（:3535）、Agent 服务（:3536，机器从 :3538 拨入）和配对设备用的 Hub（:3537）。`--only` 只运行其中一部分（`agents` 还有 `--detach`）。它会打印数据文件夹和端口。App 或另一个 Hub 已经在这个数据文件夹上运行时它会拒绝启动；`--force` 强行启动 |
| `paddock hub stop` | 停掉从命令行启动的 Hub 服务（不包括 App 的） |
| `paddock hub status [--json]` | 这个数据文件夹上是谁在运行 Hub，以及各端口上是什么服务 |
| `paddock hub join HUB[:PORT] 邀请码 [--name N] [--detach]` | 在你添加的机器上：用邀请码加入一个 Hub，替它运行 Agent |
| `paddock hub connect 'paddock://pair?o=…'` | 让这台机器作为设备和一个 Hub 配对（`--name`、`--platform`、`--via lan\|direct\|relay`） |
| `paddock hub hubs [--json]` | 这台机器已配对的 Hub |
| `paddock devices [--json]` | 手机、笔记本和机器 |
| `paddock devices pair [--perm view\|approve\|full] [--name N] [--ttl 10m]` | 显示一个配对码，给手机或笔记本扫。需要有 Hub 在运行（`paddock hub start` 或 App）。`--remote [--hub ID]` 用于已和某个 Hub 配对的机器 |
| `paddock devices phones [list\|revoke\|remove ID\|perm ID 级别\|rename ID 名字]` | 列出或修改已配对的手机和笔记本 |
| `paddock devices machines [list\|show 名字\|add ssh 主机\|invite [名字]\|remove 名字\|logs 名字\|reconnect 名字]` | 替这个 Hub 跑 Agent 的机器。`invite` 给出一个一次性邀请码，供 `paddock hub join` 用 |
| `paddock update [--check]` | 更新这个程序（用 Paddock 的发布密钥校验），并重启它的服务 |
| `paddock doctor [--session ID]` | 打印这台机器的诊断信息，报告问题时附上：见[排查问题](troubleshooting#diagnostics) |
| `paddock logs [--since 15m] [--level …] [--follow]` | 打印这台机器上的 Paddock 日志；`logs setting on\|off\|normal\|verbose` |

没有屏幕的服务器上的 Hub：

```
paddock hub start &
paddock devices pair --perm full
```

## 工作 {#work}

这些命令大多要和 Agent 服务通信，所以它得在运行（App 会运行它，或者用 `paddock hub start`）。

| 命令 | 作用 |
|---|---|
| `paddock run [--agent ID] [--dir D] [--worktree] [--model M] [--mode MODE] [--image F] "提示词"` | 在这个终端里运行一段 Agent 对话；不给提示词就是交互式的。有 Agent 服务时它跑在服务上，所以关掉终端对话也不会停 |
| `paddock conversations [list]` | 列出对话 |
| `paddock conversations attach 会话 [--shell] [--readonly] [--hub ID]` | 把当前终端接到一段对话的终端上（`--shell` 在它的文件夹里开一个 shell）。Ctrl-] 断开 |
| `paddock conversations goal set 会话 [--check 命令] [--rounds N] "目标"` | 给对话设定目标；还有 `pause`、`resume`、`stop`、`show` |
| `paddock conversations review 会话 [--what uncommitted\|branch\|commit] [--by 谁]` | 审查它的改动：它自己、顾问、另一段对话，或者 `程序:模型` |
| `paddock team start\|list\|show\|messages\|watch` | 启动和查看团队：`start --template single\|lead_workers\|versions --lead claude --worker codex:模型 "任务"`。`--quotas` 让 Agent 走额度池 |
| `paddock rules [list\|add\|remove\|run\|enable\|disable\|runs]` | 规则：`add --when schedule\|git\|github\|files\|webhook\|watch\|done …` |
| `paddock workflows [list\|start\|runs\|show\|stop\|pause\|resume]` | 启动和查看工作流：目标和流水线 |

一条规则的例子：

```
paddock rules add --when schedule --cron "0 9 * * 1-5" "跑一遍测试，修好失败的。"
```

### 不能用 MCP 的 Agent {#no-mcp}

Paddock 对话里不能用 MCP 服务器的程序，用三条命令做 `paddock` MCP 工具做的事：

| 命令 | 作用 |
|---|---|
| `paddock team send [--attach 文件]… 给谁 "文字"` | 给队友（名字或会话 id）、所有人（`"*"`）或人（`"you"`）发消息 |
| `paddock team report --status done\|failed\|stuck\|working [--task ID] [--file F]… [--deliverable F]… "摘要"` | 向派活的人汇报一项任务 |
| `paddock team delegate [--to 名字] [--agent A] [--model M] [--name 角色] "任务"` | 把任务派给队友，或者开一个新 Agent |

它们从对话的环境里读 `PADDOCK_AGENTD`、`PADDOCK_SESSION` 和 `PADDOCK_BUS_TOKEN`。Hub 把它们放进每个 Agent 的环境（旁支提问、顾问和 Bot 没有），而且 `paddock` 要在 Agent 的 PATH 上。其他机器上的对话现在还拿不到。

## 设置 {#setup}

| 命令 | 作用 |
|---|---|
| `paddock agents [list]` | 找到的 Agent 程序、版本和接入情况；`agents install 程序 [--via npm\|brew\|script\|winget]` |
| `paddock agents use 程序 模型\|group/名字` | 把程序接入额度池（`--direct` 用它自己的登录） |
| `paddock agents restore 程序` | 把程序自己的配置还原 |
| `paddock agents defaults [程序 [模型] [--mode M] [--effort E]]` | 程序开新对话时的默认值；`程序 --clear` 清除 |
| `paddock agents profiles [list\|save\|use\|show\|remove]` | 给一组程序和模型的选择起个名字 |
| `paddock agents env 程序 [模型]` | 打印让这个程序走网关的设置 |
| `paddock accounts [list]` | 找到的账号和它们的状态 |
| `paddock accounts models` | 每个服务商提供的模型 |
| `paddock accounts vendors` | 内置的服务商和它们的套餐 |
| `paddock accounts routing export\|import\|undo` | 分组、故障切换、账号顺序和别名（不含账号和 Key） |
| `paddock quotas [--refresh]` | 套餐窗口、余额、tokens 和按标价折算的金额 |
| `paddock quotas warmup [--yes]` | 现在就开始每个订阅的窗口（Claude、Codex）。每个都会用掉一点额度，所以先问一下 |
| `paddock library` | `list`、`init`、`sync`、`import mcp …`、`import skill …`、`update`、`remove` |
| `paddock extensions` | 推荐目录：`list`、`search 关键词`、`install ID [--skill a,b] [--secret K=V] [--param k=v]`、`update ID`、`remove ID`、`source [地址\|default]` |

## 其他 {#other}

| 命令 | 作用 |
|---|---|
| `paddock version` | 打印版本 |
| `paddock help [命令]` | 打印一个命令的帮助 |

## 用在脚本里 {#scripts}

每个列出或显示内容的命令都有 `--json`。退出码：0 成功，1 失败，2 用法有误。只有 `hub start` 和 `hub join` 会写磁盘上的日志或移动数据文件夹，其他命令只读。`PADDOCK_HOME` 可以指定另一个数据文件夹（默认 `~/.paddock`）。

## 旧名字 {#old-names}

旧名字还能用。服务名（`gateway`、`serve`、`agentd`、单独的 `hub`、`hub --all`）会一直保留，只在日志里记一句新名字。其他的会在 stderr 上打印一行提示，到 0.0.24 去掉。`rm`、`delete` 和 `ls` 仍然可以代替 `remove` 和 `list`。

| 旧名字 | 现在 |
|---|---|
| `paddock`（不带命令） | 打印帮助 |
| `hub --all` | `hub start` |
| `gateway`、`serve` | `hub start --only gateway` |
| `agentd [--detach]` | `hub start --only agents [--detach]` |
| `hub` | `hub start --only devices` |
| `join URL` | `hub connect URL` |
| `node join HUB 邀请码` | `hub join HUB 邀请码` |
| `remote hubs` | `hub hubs` |
| `pair` | `devices pair` |
| `devices list\|revoke\|rm\|perm\|rename` | `devices phones …` |
| `node add\|invite\|list\|status\|remove\|logs\|reconnect` | `devices machines add\|invite\|list\|show\|remove\|logs\|reconnect` |
| `models`、`presets`、`routing` | `accounts models`、`accounts vendors`、`accounts routing` |
| `usage`、`warmup` | `quotas`、`quotas warmup` |
| `use`、`restore`、`default`、`profile`、`env` | `agents use`、`agents restore`、`agents defaults`、`agents profiles`、`agents env` |
| `run --list` | `agents` |
| `sessions` | `conversations` |
| `term`、`goal`、`review` | `conversations attach`、`conversations goal`、`conversations review` |
| `rule`、`workflow` | `rules`、`workflows` |
| `team start --pool` | `team start --quotas` |
| `diagnose` | `doctor` |
