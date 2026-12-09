# 额度池与路由

额度池里每个 Agent 的每个模型请求，都经过 Hub 上的网关（`internal/gateway`）。网关为请求选模型和账号，发出去，并记下去了哪里、为什么。本页说明怎么选。以代码注释为准：`internal/gateway/routing.go`（步骤）、`auto.go`（自动分组）、`difficulty.go`（按难度分档）、`internal/pool/pool.go`（策略）、`internal/claudebridge`（Claude 订阅）。

## 账号按"人"认

一个订阅账号是厂商说登录的那个人，不是登录文件所在的位置（`internal/providers/roster.go`、`identity.go`）：Claude 是组织里的账号，ChatGPT 是工作区里的账号和邮箱，Copilot 是 GitHub 用户名。同一个人登录在两个位置，是一个账号、两个位置。某个位置换了人，它就归到那个人的账号下；前一个人的记录（请求、用量窗口、休息）不跟过去。一个账号的几个位置里，Paddock 自己建的排在前面，程序自己的默认位置排在最后。

网络里其他机器上发现的登录，列在额度池下面，只提示一次，从不自己加入。加入时经加密连接把登录复制到 Hub，先确认；Claude Code 的登录复制不了，它的按钮改为在 Hub 上登录。

## 程序自己的登录

本机上程序自己的登录（种类 `claude`、`codex`、`antigravity`、`gemini-cli`、`grok`、`copilot`），只有打开它的开关才在额度池里（订阅页，"加入额度池"；`config.OwnLogins`）。不在池里时，卡片变暗，写着那里登录的是谁。所以在程序里 `/login` 不会改变额度池，除非开关是开的。直连的对话总是用程序自己的登录。

## 分组

Agent 请求的模型名，解析成一组目标（厂商、模型）。分组是几个目标的统称：`group/<id>`。

**自动分组**不用设置，按额度池现在能用的模型算出来（`auto.go`）：

| 分组 | 包含 |
|---|---|
| `group/best` | 全部模型，最强的在前（`internal/modelinfo` 的强弱排名）；失败时沿排名往下换 |
| `group/fast` | 轻量模型（haiku、mini、flash……），其中最强的在前，其余从弱到强 |
| `group/balanced` | 最强一档和轻量一档之间的模型，然后是最强一档，最后是轻量的 |
| `group/auto` | 按难度路由：轻量 → `group/fast`，标准 → `group/balanced`，重度 → `group/best` |

不能聊天的模型（向量、语音、图片……）不放进来；每个分组最多 8 个模型。自动分组里，弱模型的账号不会排在强模型的账号前面。

`gateway.json` 里同 id 的分组是对自动分组的定制：`auto` 定制三档；其他的把指定模型钉在排名前面。删掉它就回到自动。

**自定义分组**是一组成员（`厂商/模型` 或别的分组）加一个策略，或者三档。**备用**（`fallback`）是一个分组或模型，只有所有成员都用完、休息或失败时才用。

**分档和退路**：某一档现在没有模型可用，或者它的账号全在休息、用完，就让给下一个有空的：分组的其他档（标准、重度、轻量），再到这个请求那一档的自动分组，再到其他自动分组。路由记录会写明（`tier_empty`、`tier_resting`）。都没空时，请求去它本来那一档，在那里等或失败（`tier_none`）。

## 怎么判断难度

发给分档分组的请求，只看请求本身打分，不问任何模型（`difficulty.go`）。读的是用户最近一次打的字；Agent 自己加的内容（`<system-reminder>`、`<environment_context>`、AGENTS.md 指令）跳过。

直接算**轻量**：请求的是后台模型（haiku、`-nano`、`flash-lite`），或者是 Agent 自己的杂务提示（起标题、判断话题、总结对话、Codex 的压缩）。

否则按下表加减分：

| 信号（代码） | 分 |
|---|---|
| 上下文 ≥ 6 万 token（`context`；阈值是分组的 `heavy_tokens`） | +3 |
| 上下文 ≥ 阈值的三分之一 | +1 |
| 用户输入 ≥ 约 2000 token（`long_prompt`） | +2 |
| 用户输入 ≥ 约 400 token | +1 |
| 很短的输入（< 8 token，最多 2 条消息）（`very_short_prompt`） | −2 |
| 短输入（< 15 token，最多 2 条消息）（`short_prompt`） | −1 |
| 40 行以上的代码块（`long_code`） | +1 |
| 有图片（`images`） | +1 |
| 没有提供工具（`no_tools`） | −1 |
| 60 条消息以上（`turns`） | +1 |
| 重任务的词（refactor、architecture、debug、why、root cause、死锁、迁移、并发、算法、安全……）（`heavy_words`） | 一个 +2，两个以上 +3 |
| 否则，轻任务的词（rename、typo、format、translate、重命名、错别字、翻译……）（`light_word`） | −2 |
| 推理强度 minimal、low 或 none（`effort`） | −2 |
| 推理强度 high、xhigh 或 max，只在分数已经大于 0 时（`effort`） | +2 |

3 分以上是**重度**，−2 分以下是**轻量**，其余是**标准**。单凭推理强度不会变成重度：Claude Code 每个请求都要 high。

## 策略

每个厂商的账号、每个分组的账号，按一种策略排序（`pool.OrderFor`；厂商的在订阅页设，分组的在分组里设；默认"智能"）：

| 策略（界面上的名字） | 谁先 |
|---|---|
| `smart`（智能） | 最满的那个窗口最快重置的账号先用，免得额度过期浪费 |
| `order`（按顺序） | 按列出的顺序；前一个用不了才用下一个 |
| `rotate`（轮询） | 轮流 |
| `usage`（最少使用优先） | 用得最少的先 |
| `pace`（均匀消耗额度） | 到重置前每小时剩得最多的先 |

不管哪种策略：休息中的账号去掉；限制这个模型的窗口已用完的账号也去掉（套餐的 5 小时、每周窗口，或者某个模型系列自己的窗口，比如"Week · Opus"：它只让 Opus 不走这个账号，Sonnet 照常）。用到 98% 以上的排最后。在 `smart`、`usage`、`pace` 下，看不到用量窗口的账号（API Key）按最近发给它的量排。

## 按进行中的对话分散

用量窗口几分钟才读一次，两次之间新开的对话会全落到同一个账号。在 `smart`、`usage`、`pace` 下，一个账号上进行中的对话（最近半小时）比另一个多 4 个，就排到它后面（`pool.LoadStep`）。

## 粘性

一个对话回到上次回答它的账号，这样厂商缓存的提示可以再用，不用在别的账号上全价重算。空闲一小时内记得。粘性只胜过策略的顺序：不会胜过休息中、已用完或 98% 以上的账号；在自动分组里也不会胜过排名（不会让对话留在更弱的模型上）。换到另一个账号的 Claude 对话，会把整段对话交给那个账号的 Claude Code。

## 额度用完：等待和自动继续

账号被拒就休息（用完的窗口休息到厂商说的重置时间；限流和出错是短暂的、逐次加长的等待），换下一个账号。Agent 自己取消的请求不算任何账号的失败。

没有账号能在 5 分钟内服务这个模型时，网关用 Agent 会停下来的说法结束这一轮（不让 Agent 按 `Retry-After` 干等几个小时），并为这个对话记一条**等待**：等到几点、谁因为什么在休息（`allowance.go`，`GET /paddock/holds/{session}`）。对话空闲等着，队列也等着；到点后自动给 Agent 发一句简短的"继续"，不重发上一轮（`internal/agentd/allowance.go`）。界面上是一张卡片，写"额度已用完，HH:MM 恢复"，可以"停止等待"；这期间你发的消息立刻尝试。agentd 重启后等待还在。

## Claude 桥

Claude 订阅由 Hub 上已登录的 Claude Code 来服务，一个对话一个进程（`internal/claudebridge`，从 Magpie 移植）。每个账号是一个 `CLAUDE_CONFIG_DIR`。

- **默认交互模式。** 在终端里驱动 Claude Code 的交互模式：Anthropic 对它算的额度约为 `claude -p` 的一半。Claude Code 2.1.339 起不再加载逐字转发回复的分流器，所以回复从 Claude Code 的对话记录里读，**一次一整条**，不再逐字出现。
- **工具调用**：Agent 的工具经一个本地 MCP 服务器提供给 Claude Code。模型调用工具时，这一段回复到此结束，进程等着；Agent 的下一个请求带着结果，交给等着的那个进程。
- **退回 `-p`**：配置里选了 print 模式、对话里有图片，或者某个账号的交互模式在这个 Claude Code 版本上启动失败或卡住（之后 10 分钟内），用 `claude -p`。订阅卡片上会写"当前用的是 -p 模式，用量更高"，提示里写原因。
- **进程上限**：同时运行的 Claude Code 进程数 = 本机内存的一半 ÷ 320 MB，在 4 到 64 之间（16 GB 的机器是 25；`maxruns.go`；可用配置 `max_runs` 改）。新进程先用空位，再用空闲进程的位置，再用等工具结果超过一分钟的进程的位置，都没有就**排队**，先来先得，Agent 等多久就排多久。只有队伍 10 分钟没动才回答"忙"，并让 Agent 重试；不会因此让任何账号休息。

## 网络代理

Paddock 连互联网只看一个设置（"设置"里的"网络"；`internal/netproxy`）：跟随系统（默认）、不使用，或者自己填 `http://`、`https://`、`socks5://` 地址和不走代理的列表。Paddock 启动的程序拿到相应的代理变量，网关的地址放在 `NO_PROXY` 里。本机和局域网地址从不走代理，Paddock 自己的连接（Hub、节点、设备、SSH）也不走。Claude Code 不支持 SOCKS 代理：给它填 `http://` 地址。

## 路由记录和原因代码

每个经过路由的请求记一条：时间、Paddock 的对话（以及 Agent 自己的会话 id）、模型、账号、结果、原因、耗时。不记请求和回复的内容，不记任何凭证。每条一行 JSON，写在 `<数据目录>/routes/YYYY-MM-DD.jsonl`，保留 7 天（`routedisk.go`；`GET /paddock/routes?day=…&session=…`）。

每个原因同时给英文句子（给旧客户端）和代码，由 App 翻成界面语言（`reasons.go`）：

- 为什么是这个账号：`failover`（前面的尝试失败）、`sticky`、`first_by`（策略）、`others_resting`、`waited`（等过 Claude Code 进程）、`model_gone`（厂商已经没有这个模型）、`no_provider`；
- 对话的账号换了或没换：`sticky`、`order`、`used_up`、`error`；
- 自动分组的选择：`failed_before`、`sticky`、`strategy`、`others_resting`、`passed`（跳过了更强的模型）；
- 分档退路：`tier_empty`、`tier_resting`、`tier_none`；
- 难度信号：上表里的代码，加上 `background_model`、`background`、`no_signal`。

取消的请求记为已取消，不算失败。
