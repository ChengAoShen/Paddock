# 命令行

`paddock` 程序在终端里能做 App 能做的事：没有屏幕的服务器上跑的就是它，Hub 添加机器时放到那台机器上的也是它。下载见[安装](install#cli)。`paddock help` 列出所有命令，`paddock help <命令>` 看其中一个。

> 不带命令直接运行 `paddock` 会启动一个模型网关。在已经开着 App 的机器上，请用下面这些命令。

## 工作 {#work}

| 命令 | 作用 |
|---|---|
| `paddock team start\|list\|show\|messages\|watch` | 启动和查看团队：`start --template single\|lead_workers\|versions --lead claude --worker codex:模型 "任务"` |
| `paddock run --agent ID "提示词"` | 运行一个 Agent 会话（`--dir`、`--worktree`、`--model`、`--image`） |
| `paddock sessions` | 列出对话 |
| `paddock goal set 会话 [--check 命令] [--rounds N] "目标"` | 给对话设定目标；还有 `pause`、`resume`、`stop`、`show` |
| `paddock review 会话 [--what uncommitted\|branch\|commit] [--by 谁]` | 审查它的改动：它自己、顾问、另一段对话，或者 `程序:模型` |
| `paddock rule list\|add\|rm\|run\|enable\|disable\|runs` | 规则：`add --when schedule\|git\|github\|files\|webhook\|watch\|done …` |
| `paddock term 会话` | 把当前终端接到一段对话的终端上（`--shell` 开一个 shell） |

一条规则的例子：

```
paddock rule add --when schedule --cron "0 9 * * 1-5" "跑一遍测试，修好失败的。"
```

## Agent 程序和资料库 {#setup}

| 命令 | 作用 |
|---|---|
| `paddock agents` | 找到的 Agent 程序；`agents install 程序 [--via npm\|brew\|script\|winget]` |
| `paddock use 程序 模型\|group/名字` | 把程序接入额度池（`--direct` 用它自己的登录） |
| `paddock restore 程序` | 把程序自己的配置还原 |
| `paddock default 程序 [模型] [--mode M] [--effort E]` | 程序开新对话时的默认值 |
| `paddock library` | `list`、`sync`、`import mcp …`、`import skill …`、`update`、`remove` |
| `paddock extensions` | 推荐目录：`list`、`search 关键词`、`install ID [--skill a,b] [--secret K=V] [--param k=v]`、`update ID`、`remove ID`、`source [地址\|default]` |
| `paddock profile list\|save\|use\|show\|delete` | 给一组程序和模型的选择起个名字 |

## 额度池 {#pool}

| 命令 | 作用 |
|---|---|
| `paddock accounts` | 找到的账号和它们的状态 |
| `paddock usage [--refresh]` | 套餐窗口、余额、tokens 和按标价折算的金额 |
| `paddock models` | 每个服务商提供的模型 |
| `paddock presets` | 内置的服务商和它们的套餐 |
| `paddock routing export\|import\|undo` | 分组、故障切换、账号顺序和别名（不含账号和 Key） |
| `paddock env claude [模型]` 或 `env codex` | 打印让这个程序走网关的设置 |
| `paddock warmup` | 现在就开始每个订阅的窗口（Claude、Codex） |

## 机器和设备 {#network}

| 命令 | 作用 |
|---|---|
| `paddock gateway` | 运行模型网关 |
| `paddock agentd [--detach]` | 运行 Agent 服务 |
| `paddock hub` | 为配对的手机和笔记本服务（局域网和中继） |
| `paddock pair [--perm view\|approve\|full]` | 显示一个配对码，给手机或笔记本扫 |
| `paddock devices [revoke\|rm\|perm\|rename]` | 列出或修改已配对的设备 |
| `paddock join 'paddock://…'` | 让这台机器和一个 Hub 配对 |
| `paddock node add ssh 主机\|invite\|join HUB 邀请码\|list\|status\|remove\|logs\|reconnect` | 替这个 Hub 跑 Agent 的机器 |
| `paddock remote 网址` | 调用已配对 Hub 的接口 |

## 维护 {#upkeep}

| 命令 | 作用 |
|---|---|
| `paddock version` | 打印版本 |
| `paddock update [--check]` | 更新这个程序（用 Paddock 的发布密钥校验），并重启它的服务 |
| `paddock logs [--since 15m] [--level …] [--follow]` | 打印这台机器上的 Paddock 日志；`logs setting on\|off\|normal\|verbose` |
| `paddock diagnose [--session ID]` | 打印这台机器的诊断信息，报告问题时附上：见[排查问题](troubleshooting#diagnostics) |

大多数工作命令要和 Agent 服务通信，所以它得在运行（App 会替你运行它）。
