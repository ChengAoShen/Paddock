# 额度池与路由

额度池里每个 Agent 的每个模型请求，都经过 Hub 上的网关（`internal/gateway`）。网关为请求选模型和账号，发出去，并记下去了哪里、为什么。本页说明设计不变量与路由规则。以代码为准：`internal/pool/cost.go`（四层成本阶梯、闲时折扣、周窗保护阀）、`internal/pool/pool.go`（策略与并发分散）、`internal/gateway/affinity.go`（程序亲和与稀缺模型隔离）、`internal/gateway/routing.go`（粘性与策略）、`internal/gateway/difficulty.go`（首轮分档与后台杂务分流）、`internal/gateway/summary.go`（实时余量摘要与快过期信号）、`internal/claudebridge`（Claude 订阅）。

## 核心红线（不变量）

1. **开工前选型，开工后死守 Prompt Cache**：会话第 1 轮落地 `(provider, model, account)` 后，只要该账号未休息、未耗尽（`< 98%`），整段会话锁定在同一模型与同一账号上；强弱排名和后续轮次的难度打分**绝不**中途把会话踢走毁缓存。
2. **后台杂务无状态分流**：起标题、话题检查、对话摘要、上下文压缩等无状态杂务请求，直走轻量档（`group/fast`），**不读也不覆盖**主对话的粘性槽位。
3. **程序原生亲和优先（Harness Affinity）**：自动分组默认优先走当前 Agent 程序的原生模型家族——Codex 优先 Codex/OpenAI 原生主力（如 `sol`），Claude Code 优先 Claude 主力（`sonnet`/`opus`），Antigravity / Gemini CLI 优先 Gemini 主力（`neon`/`pro`）；跨厂商借额度自动排在后面作兜底，或由显式指定触发。
4. **绝不静默打爆稀缺顶级模型**：拥有独立极紧周上限的超稀缺模型（如 `fable`、`mythos`、`astra`），默认**不进入** `group/auto` 和 `group/balanced` 的自动首选；只在显式选择 `group/best`、直接点名模型，或在分组里主动开启 `allow_scarce` 时才使用。
5. **快过期加权必须有确切重置时间**：四层成本阶梯仅对拿到明确未来 `ResetAt` 的周期订阅按「剩余额度 ÷ 距重置小时数」打分；**拿不到重置时间的账户必须降级**到常规订阅层，绝不伪造紧迫度。

## 账号按"人"认

一个订阅账号是厂商说登录的那个人，不是登录文件所在的位置（`internal/providers/roster.go`、`identity.go`）：Claude 是组织里的账号，ChatGPT 是工作区里的账号和邮箱，Copilot 是 GitHub 用户名。同一个人登录在两个位置，是一个账号、两个位置。某个位置换了人，它就归到那个人的账号下；前一个人的记录（请求、用量窗口、休息）不跟过去。一个账号的几个位置里，Paddock 自己建的排在前面，程序自己的默认位置排在最后。

网络里其他机器上发现的登录，列在额度池下面，只提示一次，从不自己加入。加入时经加密连接把登录复制到 Hub，先确认；Claude Code 的登录复制不了，它的按钮改为在 Hub 上登录。

## 程序自己的登录

本机上程序自己的登录（种类 `claude`、`codex`、`antigravity`、`gemini-cli`、`grok`、`copilot`）是账号列表里的一行「本机登录」（0.0.22 起账号只有一份；`config.OwnLogins` 里写了 `false` 的才不用）。

## 直连的对话和换号（0.0.22）

**选的模型决定怎么走**（`agentcfg.OwnRef` / `Borrowed`，agentd `fillDefaults`）：Claude Code、Codex、Antigravity 选自家的模型时直连，不经网关；选别家的模型或自动分组（auto、best……）时经网关。0.0.22 之前设过额度池的程序（defaults 里模型是自家的池模型、又没设直连）保持经网关（`Default.Pool`）。

**直连时自动挑账号**：建对话时，agentd 问网关 `GET /paddock/direct?kind=claude&model=…`（`internal/gateway/direct.go`）。网关用额度池同一套排法（`pool.OrderWithOptions`，额度页第②块选的策略），候选只限这一家的账号，再按「先用 / 正常 / 最后用」分组，暂停的不用。对话记下用哪个账号（`Meta.Account`），程序在那个账号的登录目录里启动（`CLAUDE_CONFIG_DIR`、`CODEX_HOME`；本机登录不用设）。
- **对话记录共用**：每个账号目录里放对话记录的子目录，都是指向本机登录目录同名子目录的链接（Windows 上是目录联接），建账号时就做好，启动时再检查一次（`providers.ShareHistory`）。Claude 是 `projects`、`todos`、`plans`、`session-env`、`file-history`、`shell-snapshots`、`tasks`、`transcripts`、`paste-cache` 和 `history.jsonl`；Codex 是 `sessions`、`archived_sessions`、`history.jsonl`。账号目录原来的这些（网关自己跑出来的）改名成 `<名字>.before-share` 留着。没有自己设置的账号目录，链接用户的 `skills`、`agents`、`commands`、`plugins` 和 `settings.json`，`CLAUDE.md` 引用用户的那份；Codex 复制一份 `config.toml`。
- **用完了换号**：一轮因为额度被拒结束后，agentd 告诉网关这个账号用完了（`POST /paddock/direct/spent`），再问下一个；有就在这一轮结束后用新账号的目录重启程序、resume 同一个对话，对话里多一行「已从 A 换到 B（A 的 5 小时额度用完，16:00 恢复）」，然后自动发一句「继续」（`agentd/accounts.go`）。全部用完就等到最早恢复的时间，到点自动继续（和经网关的等待是同一套，`allowance.go`），恢复时先挑当时最合适的账号。
- **手动**：对话头部的账号标签可以选「下一轮换到 B」（之后固定用它）或「自动」；`POST /v1/sessions/{id}/account`。额度页每家有「用完自动换下一个」开关（`PUT /paddock/direct/{kind}/switch`，`config.DirectStay`）。
- **Claude 接不上时**：Claude Code 会把对话记在开始时的登录上，可能不让另一个登录接着发（`agentd/signin.go`）。换号后第一轮如果被这样拒绝，对话改成经网关、只用 Claude 的账号接着做（`/only/claude`），被拒的那句重新发出，对话里写一行说明。
- **Antigravity**：一台机器只有一个登录，直连只用本机登录，不换号；用完了就等。
- **中途换模型**：同一家的模型在对话里直接换；直连的对话换到别家的模型（或反过来）时，这一轮结束后用新的方式重启同一个程序并 resume，对话里写「已换到 sol（经网关）」。

**用量**：网关照旧用每个账号自己的登录去读厂商的用量接口（Claude `api/oauth/usage`、Codex `wham/usage`、Antigravity 的额度接口），直连的对话也看得到。读不到（接口出错、两次没读到新数）时，用程序自己报的数：Paddock 的内置驱动把 Claude Code 的 `rate_limit_event`、Codex 的 `account/rateLimits/updated` 转成 `paddock_rate_limits` 更新，agentd 交给网关（`POST /paddock/direct/observed`）。

**什么时候读用量**（`internal/gateway/usagewhen.go`，0.0.22）：每读一次，每个账号就要问一次厂商。
- 有人在看时每 5 分钟一次：额度页、总览的额度小组件、对话头上的账号标签在某台设备上显示着。客户端每分钟发一次 `POST /paddock/usage/refresh`（租约 150 秒，窗口隐藏或手机在后台就不再发）；刚开始看时，数字超过 1 分钟就马上读。
- 一个直连对话的一轮结束：agentd 发 `POST /paddock/direct/turned`，网关 5 秒后只读这个账号，同一个账号 3 分钟内最多一次。
- 直连对话用完了要换号：`/paddock/direct/spent` 先读这家其他超过 5 分钟没读的账号，最多等 2 秒，再挑下一个；新对话挑账号时也在后台读一遍旧的。
- 窗口重置、休息结束时读一次；其他时候每 30 分钟一次（5 小时窗口的十分之一）。
- 额度页的「刷新」照旧马上读。
- 读用量时从不为续登录而启动 Claude Code 或别的程序：登录过期就显示出来，等这个账号下次真正运行时由 Claude Code 自己续期。Codex、Google 的令牌刷新是普通的 HTTP 请求，和真正使用时一样。

## 四层成本阶梯与硬保护阀

在 `smart`（智能省额度）策略下，可用账号先按边际成本分 4 层排序，层内再按消耗效率与并发负载排序（`internal/pool/cost.go`）：

| 层级 | 代码 | 范围与排序规则 |
|---|---|---|
| 第 1 层 | `expiring_sub` | 拿到**确切未来 `ResetAt`**（24 小时内重置，或短周期滚动窗）的周期订阅。按 `(剩余% ÷ 距重置小时数) ÷ 闲时系数` 从高到低排，快过期且剩得多的先用。 |
| 第 2 层 | `regular_sub` | 长周期订阅（距重置 > 24 小时）、免费每日额度（`free`），以及**拿不到精确 `ResetAt` 的周期订阅/Coding Plan**（降级不参与快过期加权）。若处于闲时折扣时段（见 [QUOTAS.md](QUOTAS.md)：智谱 0.5x、阿里 Token Plan 夜间 0.5x、小米夜间 0.8x），层内优先。 |
| 第 3 层 | `payg_credits` | 按量付费 API Key（`payg`），以及套餐窗口已用完、当前正在花**超额 Credits** 的订阅账号。闲时折扣按量（如 DeepSeek 0.5x）排在全价按量前面，但不会排在健康周期订阅之前。 |
| 第 4 层 | `local` | 本机推理服务（Ollama、LM Studio）。 |

**硬保护阀**：
- **周窗 / 长窗口 ≥ 85% 保护阀**：当某账号的周/月长窗口已用 ≥ 85%（未满 100%，且未走超额 Credits）时，标记 `long_window_protected = true`。轻量与常规请求自动绕开它，把最后 15% 的周额度留给重度任务或显式指定；若所有候选都在保护态，仍正常服务，绝不卡死。
- **≥ 98% 排末与 100% 剔除**：任一限制该模型的窗口达到 100% 且未到重置时间（且无超额 Credits）时直接跳过；≥ 98% 排最后且不触发粘性。
- **低阈值并发错峰（`pool.LoadStep = 2`）**：在 `smart`、`usage`、`pace` 下，同一候选组里某账号的活跃对话数比另一账号多 2 个时即让位分散，避免多子 Agent 同时启动扎堆打穿同一个账号。

## 分组与程序亲和

Agent 请求的模型名，解析成一组目标（厂商、模型）。分组是几个目标的统称：`group/<id>`。

**自动分组**不用设置，按额度池现在能用的模型实时算出来（`auto.go`、`affinity.go`）：

| 分组 | 包含与规则 |
|---|---|
| `group/best` | 全部模型，最强在前（包含超稀缺顶级模型）；显式追求最强能力时使用。 |
| `group/fast` | 轻量模型（haiku、mini、flash、luna……）在前，默认应用**程序亲和**，跨厂商排后兜底。 |
| `group/balanced` | 主力编程模型同档竞争（`sol` / `neon` / `sonnet` / `terra` 等），**默认剔除超稀缺模型**，应用**程序亲和**与四层成本阶梯，跨厂商排后兜底。 |
| `group/auto` | 首轮按难度分档（轻量 → `group/fast`，标准 → `group/balanced`，重度 → 非稀缺旗舰），**默认剔除超稀缺模型**、应用**程序亲和**，且第 1 轮落地后**整段会话锁死粘性**，仅后台杂务无状态分流去 `group/fast`。 |

不能聊天的模型（向量、语音、图片……）不放进来；每个分组最多 8 个模型。

`gateway.json` 里同 id 的分组是对自动分组的定制：`auto` 定制三档；其他的把指定模型钉在排名前面（`auto: true`）。分组支持可选护栏字段：`allow_scarce`（允许自动选超稀缺模型，默认关）和 `cross_vendor`（关闭程序亲和、允许直接跨厂商排序，默认关）。删掉定制记录就回到自动。

**自定义分组**是一组成员（`厂商/模型` 或别的分组）加一个策略，或者三档，外加可选 `fallback`（所有成员用完、休息或失败时才走）。

**分档和退路**：某一档现在没有模型可用，或者它的账号全在休息、用完，就让给下一个有空的：分组的其他档（标准、重度、轻量），再到这个请求那一档的自动分组，再到其他自动分组。路由记录会写明（`tier_empty`、`tier_resting`）。都没空时，请求去它本来那一档，在那里等或失败（`tier_none`）。

## 怎么判断难度（首轮与杂务）

发给分档分组的请求，只看请求本身打分，不问任何模型（`difficulty.go`）。读的是用户最近一次打的字；Agent 自己加的内容（`<system-reminder>`、`<environment_context>`、AGENTS.md 指令）跳过。

- **后台杂务直走轻量且不碰粘性**：请求的是后台模型（`haiku`、`-nano`、`flash-lite`）、Codex 压缩（`compact`），或匹配杂务提示（起标题、判断话题、总结对话、检查点压缩）。
- **已有活跃粘性槽位的会话直接复用**：正常对话第 2 轮起不再因上下文变长或出现关键词而在档位间反复横跳，直接沿用第 1 轮锁定的模型与账号，直到该账号休息、耗尽或超过 `stickTTL`（1 小时）。
- **新会话第 1 轮按信号打分**：上下文规模、提示词长度、长代码块、图片、是否带工具、轮次、重/轻关键词、推理强度（单凭 `effort: high` 不会直接变重度）。3 分以上为重度，−2 分以下为轻量，其余为标准。

## 策略

每个厂商的账号、每个分组的账号，按一种策略排序（`pool.OrderWithOptions`；路由页唯一入口配置，默认 `smart`）：

| 策略 | 含义 |
|---|---|
| `smart`（智能省额度，兼容别名 `auto`） | 按四层成本阶梯排序：快过期周期订阅按「剩余 ÷ 距重置小时数」优先消耗，受闲时折扣加权与周窗 ≥ 85% 保护，配合活跃会话差 ≥ 2 并发错峰。 |
| `pace`（均匀续航） | 到重置前每小时剩得最多的先，拉平整个周期消耗；同样避开超额 Credits 与周窗保护账号。 |
| `order`（严格顺序） | 严格按列出的顺序；前一个用不了才用下一个。 |
| `rotate`（轮询） | 在可用账号之间轮流分配。 |
| `usage`（兼容旧配置：最少使用优先） | 已用比例最少的先，保留向后兼容。 |

不管哪种策略：休息中的账号去掉；限制这个模型的窗口已用完且无超额 Credits 的账号也去掉（套餐的 5 小时、每周窗口，或某个模型系列自己的窗口如 `Week · Opus`）。用到 98% 以上的排最后。在 `smart`、`usage`、`pace` 下，看不到用量窗口的账号（API Key）按最近发给它的衰减用量（`State.Lately`）排。

## 粘性

一个对话回到上次回答它的 `(厂商, 模型, 账号)`，让上游 Prompt Cache 持续命中。空闲 1 小时（`stickTTL`）内记得。粘性胜过策略顺序与强弱排名，但绝不胜过休息中、已用完或 ≥ 98% 的账号。换到另一个账号的 Claude 对话，会把整段对话交给那个账号的 Claude Code。

## 实时余量摘要与快过期信号

网关暴露 `GET /paddock/pool/summary`（`internal/gateway/summary.go`）：
- **开工前选型摘要**：按厂商和程序（`codex` / `claude` / `gemini`）给出当前健康账号数、最高剩余比例、推荐原生主力模型、成本层级与是否处于闲时折扣，供主控、综合 Bot、`delegate` 与排期器在启动子 Agent 前读取。
- **快过期捡漏信号（`idle_expiring_quota`）**：列出拿到确切未来 `ResetAt`（≤ 4 小时内重置）且剩余 ≥ 35% 的周期订阅，供 `internal/workflow` 规则触发器（`when.kind = "idle_expiring_quota"`）与未来排期器消费。
- **实时落点预览**：`POST /paddock/route/try` 支持传入 `harness`（`codex` / `claude` / `gemini`），返回当前候选座位的成本层级、保护阀状态、是否原生亲和以及首跳落点。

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
- 难度信号：上表里的代码，加上 `background_model`、`background`、`sticky_session`、`no_signal`。

取消的请求记为已取消，不算失败。
