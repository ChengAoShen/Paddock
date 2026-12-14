# 用量报告 0.0.21：token 消耗对照 magpie（队友「用量」，2026-12-13）

分支 `v21/usage-magpie`（worktree `.claude/worktrees/usage-magpie`，基于 62c0a878）。magpie 读的是最新 `8c3326d75`（比上次对照的 c9e5f8c 新 27 个提交，全是性能、测试和界面，没有一个改缓存、用量或粘性）。magpie 只读，没有构建或运行。没有用真实账号，全部用假的上游（fakeclaude、httptest）。

## 一、这次已经改了的

| 提交 | 改了什么 | 对应 magpie |
|---|---|---|
| 549d29a4 | **HTTP/2 保活 ping**：`internal/netproxy/calm.go` 照搬 magpie 的 CalmHTTP2（静默 10 秒发 ping，10 秒不回就断；回了之后 5 分钟才再 ping，免得 Google 前端按 too_many_pings 断连接）。供应商客户端（`providers/client.go`）用它，等响应头从 5 分钟改成 10 分钟，加 30 秒 TLS 握手超时；大请求体（≥64KB）ping 丢了就换一个不 ping 的连接再发一次，之后 30 分钟大请求都走那条（magpie drawsApart）。换 Wi-Fi 或睡眠后，坏连接上的请求约 20 秒失败转移，不再等 5 分钟 | netproxy/calm.go、upstream_transport.go |
| 549d29a4 | **定时暂停**：`AccountPrefs.PausedUntil`。额度卡「暂停」变成菜单：1 小时、1 天、7 天、30 天、直到手动恢复（和 magpie offfor.js 一样的选项）。时间到了自动恢复；卡片写「已暂停：… 自动恢复」；全部暂停时 503 里写出每个账号暂停到几点 | provider/login_off_until.go、gui/assets/offfor.js |
| 549d29a4 | **缓存写入也记下来**：会话用量表加 `cache_write_tokens` 列（迁移 10），ingest 把 `CachedWriteTokens` 存进去；直连会话估价时缓存写入按写入价算，不再当成普通输入 | usage_cache_*_test |
| 549d29a4 | **路由日志带缓存拆分**：`RouteEntry` 加 `cache_read_tokens`、`cache_write_tokens` | 每条路由都记 input/read/write |
| 549d29a4 | **界面数字统一**（见第三节） | — |
| 965da0e5 | **可重复的测量**：`internal/claudebridge/cachehit_test.go`（见第四节） | — |
| cf6ac881、d3bdf154 | **Codex 不再跑 group**：没给模型或要 `group/…` 的池子 Codex 会话换成最新的 Codex sol；flow 行带缓存读写（见四点五） | — |
| 8f3a5752（合并 paddock/gateway-0021，10 个提交） | **网关第 1–10 项**全部移植（见第二节网关表）。最大的是第 10 项：Codex 的 tool_search 翻译成函数往返，codexcat 的条目设 `supports_search_tool: true` | toolsearch.go、billing_line.go、anthropic.go、responses.go、chat.go、ir.go、cache_in_input.go、affinity.go、codex_backend.go |
| 2b9ec56e（合并 paddock/bridge-0021，9 个提交） | **桥接第 1–6、8–10 项**移植（见第二节桥接表），第 7 项没做 | claude_subscription.go、claude_ended.go、claude_persist.go、tuitools/mcp.go、claudetui/tap.js |

## 二、逐项对照（token 相关）

### Claude 订阅桥（internal/claudebridge ↔ magpie claude_subscription.go 等）

| 项 | magpie | Paddock | 一样？ | 结论 |
|---|---|---|---|---|
| 系统提示内容 | leanSystem：去掉计费行，加环境说明 | systemText + cwdNote | 一样 | 不改 |
| 工作目录 | 取第一个 | 取第一个（652faac0） | 一样 | 已对齐 |
| 末尾 system 消息 | 跳过，只转发用户中途说的话、任务通知、agent-message | 同（92335f3b、405cc3c9） | 一样 | 已对齐 |
| 工具列表哈希 | 按原顺序 | 排序后哈希 | 故意不同 | Paddock 更宽容，保留 |
| 子进程环境 | 关掉 auto-compact、auto-memory、claude.ai MCP、artifact | 只关 git 说明 | 不一样 | 已移植（a901670c，`start.go` cleanEnv） |
| ToolSearch 载入新工具时等待中的运行 | 留在原运行，发 tools/list_changed | 判「工具不同」，整段重发 | 不一样 | 已移植（aa251709：新工具加进原运行，`mcp.go` 发 list_changed，最多等 5 秒） |
| 改 effort | 原运行内改（apply_flag_settings／tap 守护文件） | 新开运行，整段重发 | 不一样 | 已移植（169d9ad5，`effort.go`；没有 tap 的运行，或从指定等级改回 Claude Code 默认，仍然新开） |
| 回复比较 | 去掉所有空白再比 | 原文比较 | 不一样 | 已移植（765c7c91，`bridge.go` replyWords） |
| Claude Code 自己的「No response requested.」 | 认得，接回等待的运行 | 当成真回复，接不上 | 不一样 | 已移植（765c7c91，localReply / afterReply） |
| 让位的「等工具结果」运行 | 会话留下，结果来了复制一份切到调用处 --resume，只发新消息 | 直接杀掉，之后整段重发 | 不一样 | 已移植（481e9ca2，`ended.go`：留 1 小时、最多 16 个，历史哈希要对上） |
| 让位顺序 | 最老的空闲 → 停得最久的等待者 | 最老的空闲 → 上下文最小的等待者 | 故意不同 | Paddock 的更省（重发量更小），保留 |
| 空闲保留 | 1 小时 | 55 分钟（3c7e1f2f） | 基本一样 | 不改 |
| 重启后 | 挂起的会话写进文件，重启后能接着用 | 关闭时删掉 | 不一样 | 已移植（608eb566，`persist.go`，写到 Paddock 目录下 `claude-bridge/suspended.json`） |
| thinking 关闭 | `--thinking disabled` | 没传 | 不一样 | 已移植（706bf955，也算进匹配条件） |
| 交互模式卡住后重试 | 从切好的会话副本重试，只发这一轮 | 整段重发给 -p | 不一样 | **没做**：要么在 -p 下 resume 交互会话（会话目录不同，fakeclaude 证明不了真 Claude Code 能找到），要么卡住后立刻再开交互（和账号的 -p 退避冲突，再卡一次又多等 10 秒）；失败那次的 token 也拿不到（卡在 message_start 之前）。magpie 的 retryBranch 其实解决的是另一件事（客户端在运行还在答时重发同一轮）。保持整段重发给 -p |
| 一次性请求（标题、摘要） | 回完就结束，会话留着 | 占一个位置 55 分钟 | 不一样 | 已移植（a24dae47，最多 16 个） |
| -p 运行的会话 | 保存 | `--no-session-persistence` | 不一样 | 已移植（d8d232cb：`--session-id` 保存，用 `claude -p --resume` 接，绝不用交互模式接；接不上才整段重发） |
| cache_control | 交互模式整段重发也不带标记 | 不带 | 一样 | 不改（-p 整段重发分块打标记，排在最后） |

### 网关（internal/gateway、translate、pricing ↔ magpie gateway）

| 项 | magpie | Paddock | 一样？ | 结论 |
|---|---|---|---|---|
| 非 Claude 模型走 Anthropic 格式时的计费行（`cch=` 每轮都变） | 去掉 | 保留，DeepSeek/GLM/Kimi/MiniMax/xAI/Ollama 的前缀缓存全部不命中（magpie #1600：4% → 96%） | 不一样 | 已移植（919fcf6f，`attempt.go`，`translate.WithoutBillingLineRaw`） |
| Chat/Responses 客户端用 Claude key 时加缓存标记 | 系统末尾 + 最后一条消息各一个 | 不加，等于不缓存 | 不一样 | 已移植（858ebced，`translate/cachemarks.go`；400 提到 ttl 时去掉 ttl 重发一次并记住；Claude 订阅桥不打） |
| 对话中途的 system/developer 消息 | 原位变成 system-reminder | 追加到顶层 system，前缀变了要整段重写 | 不一样 | 已移植（4e0cb5e0） |
| 用量字段解析（DeepSeek、Moonshot、Mistral、OpenRouter 的缓存字段、Responses 的 cache_write、流式合并、1 小时写入价） | 全认 | 只认 `cached_tokens`；流式合并可能把缓存部分算两遍；1 小时写入按 5 分钟价算 | 不一样 | 已移植（b05f913e，`translate/usage.go`、`gateway/cache_in_input.go`；1 小时写入按 2 倍输入价，`pricing.go`）。「缓存算在输入里」的判断用请求字节数 ÷ 4 估算，可能漏判，不会误判 |
| 粘性 | 带子代理 id、持久化、只在新一轮用户消息时换账号 | 不带子代理、只在内存、工具循环中也可能换 | 不一样 | 已移植（5f74e899，`stickdisk.go` 存 `stickies.json`；超额信用的例外照 difficulty.go） |
| 粘住的账号临时 5xx | 原地再试一次 | 立刻换账号（整段写缓存） | 不一样 | 已移植（5d90a621，等 min(Retry-After, 2 秒)） |
| Chat 上游的 prompt_cache_key | 有，哈希过 | 只有 Responses 有，且未哈希 | 不一样 | 已移植（c0b339d1，只给 OpenAI、Mistral 和用户自填地址；客户端自己的 key 保留；400/422 提到它就去掉重发并记住） |
| Codex 压缩 | ChatGPT 账号交给后端自己压 | 一律本地压 | 不一样 | 已移植（1df941c5；只对流式客户端，没有假上游测试，因为 ChatGPT 地址是 providers 里的常量） |
| 取消的请求 | 已产生的用量照记 | 不记 | 不一样 | 已移植（053ec8d3，取消的请求照记，账本行带缓存读写） |
| Codex tool_search（网关第 10 项） | 翻译成普通函数，结果作为 tool_search_call 回给 Codex，找到的工具排在已发工具后面；目录写 `supports_search_tool: true` | 直接丢掉，目录不写，Codex 每次带全部 MCP 工具 | 不一样 | 已移植（1ef68a43，`translate/toolsearch.go`、`codexcat.generic`） |
| 打码 | 已发过的文本按上次方式打码 | 每次全量打码，学到新值会改旧文本 | 不一样 | 本轮不做（要持久化打码记录，牵涉隐私，工作量大） |
| 失败后已产生用量时 | 换账号重发 | 直接报错不重发 | 故意不同 | Paddock 更省，保留 |
| Claude Code 压缩、日常预热 | — | — | 一样 | 不改 |

## 三、界面数字（都用同一个 `client.SplitTokens`）

- 规则：**输入 = 缓存读取 + 写入缓存 + 未缓存**；**命中率 = 缓存读取 ÷ 全部输入**。网关、会话、额度卡都这样算，数字能对上。
- 会话「上下文与缓存」卡：以前「未缓存输入」= 输入 − 读取，把缓存写入（1.25–2 倍价）算进去了，有误导。现在分成「输入、从缓存读取、写入缓存、未缓存输入、输出」五行；写入超过输入的四分之一时标亮，并提示「这段对话的缓存丢了（新开了运行、换了账号或停了很久）」。
- 会话头部的用量提示：「1.3k 输入（缓存命中 92% · 写入 60）」。
- 路由日志 Tokens 列（只动了这一列，没碰卡片高度和分页）：「总数 + 命中%」，写入过多时命中%显示橙色；悬停和「为什么走这里」里有完整拆分。
- 额度卡的「今天 N 次请求」：加了悬停提示（总 token、按 API 价、输入/读取/写入/未缓存/输出），和路由日志同一个账号的数字一致。

## 四、测量

`go test ./internal/claudebridge -run TestCacheHitLongSession -v`（设 `PADDOCK_CACHEHIT_OUT=<文件>` 会追加 JSON 行，方便对比不同提交）。

脚本：一个约 30k token 系统提示 + 9 个工具的 Claude Code 对话，34 次请求：16 轮工具调用，每 3 轮末尾跟一条 "# Environment update"，第 5 轮改 effort，第 7 轮回复换了空白，第 9 轮有被取消的一轮（「No response requested.」），第 11 轮 ToolSearch 载入新工具，第 13 轮等待中的运行被别的对话挤掉，第 15 轮空闲运行被挤掉；桥只有 1 个位置。fakeclaude 不计 token，所以按 Anthropic 的方式模拟：接着原运行的请求读前面已发的部分、只写新增；整段重发的只读系统提示和工具、其余全写。按 4 字节一个 token 估算。

| 版本 | 模式 | 整段重发 | 命中率 | 写入缓存 token |
|---|---|---|---|---|
| 第一轮修复前（92335f3b^） | 交互 | 10 | 90.8% | 79,134 |
| 第一轮修复前 | -p | 11 | 90.0% | 85,750 |
| 现在（62c0a878 / 本分支） | 交互 | 5 | 93.5% | 56,893 |
| 现在 | -p | 6 | 92.5% | 65,186 |
| 本分支（合并桥接后，2b9ec56e） | 交互 | **0** | **96.5%** | **30,924** |
| 本分支 | -p | **0** | **96.5%** | **30,912** |

桥接各项逐个的效果（交互 / -p 的重发次数）：第 4 项 5→3 / 6→4；第 3 项 →2 / →3；第 1 项 →1 / 不变；第 2 项 →0 / →2；第 9 项把 -p 也降到 0。

和第一轮修复前比，写入缓存从 7.9–8.6 万降到约 3.1 万，**少了约 61–64%**；和 0.0.20 比少了 46–53%（写入是 1.25–2 倍输入价，而且算进周额度）。这个脚本里已经没有整段重发。注意脚本历史短（几万 token），真实会话动辄 20 万–50 万 token，每次整段重发的代价按比例大得多。

## 四点五、实例：Codex 会话 2f64050bc4de（旅行负责人）一条消息后上下文 83%

主控给的数据：group/auto → claude-opus-5-5（Claude 订阅账号），一轮 5 次请求，输入 613,475，输出 1,733，$0.91，/paddock/flow 里没有缓存字段。自动模式的安全检查不允许我读线上 Hub（连只读 GET 也拦），所以下面是按代码和这几个数推的，没能抓到那次请求本身。

1. **其实有缓存，只是 flow 不显示。** flow 的行（`FlowEdge`）根本没有缓存字段，`input_tokens` 是「未缓存 + 读取 + 写入」的总和。按 Opus 5.5 的价（输入 $4、读 $0.2、写 $5 每百万）反推：如果 61 万全是未缓存输入，应是 $2.49；实际 $0.91，对得上的是**写入约 15.7 万、读取约 45.7 万，命中约 74%**。也就是第一次请求把约 12 万写进缓存，后面 4 次都读它，缓存是生效的。已修：flow 行加上 `cache_read_tokens` / `cache_write_tokens`（测试 `TestFlowKeepsCacheSplit`）。
   - 这条走的是 Claude 订阅 → Claude 订阅桥 → Claude Code，缓存标记是 Claude Code 自己打的，所以「Codex→Claude 翻译时不加 cache_control」这个问题这里不涉及。但它在 Claude **API key** 上是真问题，已由网关第 2 项修好。
2. **为什么第一轮就有约 12 万。** 最可能是工具定义。Paddock 给 Codex 的模型目录（`internal/codexcat`）里，Codex 不认识的模型（包括所有 group）没有写 `supports_search_tool`。这样 Codex 不用自己的 tool_search，**每次请求都带上所有 MCP 服务器的全部工具定义**。magpie 碰到过一模一样的事（#258：「第一个字之前就有 19 万 token」），所以它给每个这类条目都设 `supports_search_tool: true`，再在网关里把 tool_search 当成普通函数翻译过去（`gateway/toolsearch.go`）。Paddock 现在的翻译会把 `tool_search` 工具和 `tool_search_call/output` 直接丢掉，所以**不能只改目录**：只改目录，模型会连 MCP 工具都找不到。两处要一起改，**已由网关第 10 项修好**（1ef68a43）：目录写了 `supports_search_tool`，翻译也接上了 tool_search 往返。另外 Codex 自己给陌生模型的说明约 17KB（约 4 千 token），不是大头。
3. **83% 怎么来的；要不要把窗口告诉 Codex。** 已经在告诉了，和 magpie 一样：Paddock 用 `model_catalog_json` 给池子里每个模型一个条目，写明 `context_window` 和 `effective_context_window_percent: 95`。group 取成员里最小的窗口，magpie 也是这样（`catalog.LeastWindow`）。`auto_compact_token_limit` magpie 只在用户自己设了压缩阈值时才写，Paddock 也是走用户的设置（`model_auto_compact_token_limit`），所以这里不用改。问题出在 group 本身：group 的窗口取的是成员里**最小**的那个（`codexcat.group`），所以 group/auto 里只要有一个小窗口模型，显示的就是「12 万 / 小窗口」，Codex 也会按这个小窗口提前自动压缩。实际干活的是 Opus。Codex 不用 group 以后，窗口就是具体模型自己的。
4. **这个会话的 group/auto 从哪来。** 主人的 `~/.codex/config.toml` 没写模型，Paddock 的 codex 默认值也可能是空的。会话没带模型时，Codex 取 Paddock 给的目录里排第一的条目。`codexcat.Catalog` 故意把 group 排在前面（Codex 的 `/model` 菜单就按这个顺序列），所以第一个就是 `group/auto`（priority 1）。另一条路是 `defaults.json` 里 codex 的默认值本身就是 group/auto。两条路都在 `agentd.fillDefaults` 堵上了：Codex 走池子的会话，要的是 `group/…`，或者**根本没给模型**时，换成池子里最新的 Codex sol 模型 `codex/<slug>`（按本机 Codex 目录的顺序，现在是 gpt-6.2-sol），并写日志；池子里没有这个模型就保持原样。测试 `TestCodexNeverRunsAGroup`、`TestOwnNewest`。界面上新建菜单的选项没动（界面队友在改）。

## 五、还没完成的

- 桥接第 7 项（交互卡住后从会话副本重试）没做，原因见桥接表。
- 网关的打码对齐没做（见网关表）。
- 没有做真实账号测量（7535 端口的开发 Hub）；上面的数字都来自假的上游。真实会话里 Codex 那 12 万工具定义省下多少，要等 0.0.21 上线后看路由日志的 Tokens 列和 flow 里的缓存字段。
- 桥接移植时，-p 模式的测试替身曾往本机 `~/.claude/projects/print/` 写了 40 个测试文件（2026-12-13 22:59–23:01，`<uuid>.args`/`.jsonl`）。现在测试已用临时 HOME，不会再写；那个目录需要主人手动删除（自动模式不允许代理删）。
- 桥接第 1、2 项依赖真 Claude Code 的行为（`--resume` 切好的副本、tools/list_changed 后重新列工具），fakeclaude 只证明了 Paddock 这一侧；建议 0.0.21 发布前在开发 Hub 上用真账号短跑一次确认。

## 六、检查

- 合并桥接、网关之后（2b9ec56e）重新跑过：根模块 `go vet ./...` 通过，`go test -short ./...` 通过（跳过 `TestCodexAcceptsCatalog`，它会运行本机真的 codex）；`-race` 在 claudebridge、gateway、translate、netproxy、providers、store、team、agentd、codexcat、config 全部通过；app 的 `go vet` 和 client、nui 的 `-short` 通过，`-race` 在 client、routing 通过。
- 下面三处失败在基准提交 62c0a878 上就有，属于原有问题，不挡本分支。
- app 的 `nui/pages/session` 在 `-race` 下报数据竞争：`files.go` 的 `readPicture`（第 153 行，后台写图片）和 `picView`（第 165 行，渲染时读）没有加锁。在 62c0a878 上用同样三个测试跑两次，两次都失败（`TestBackgroundSheetOnPhone`）。本分支没改 files.go，留给界面队友。
- 根模块：`go vet ./...`、`go test -short ./...` 全部通过；改动过的包（netproxy、providers、gateway、store、team、config、claudebridge）`-race` 通过。
- app 模块：`go vet ./...` 通过；`go test -short ./...` 只有 `paddock/app` 的 `TestNoFreezeHubGone/refused/was_connected` 卡到 10 分钟超时，其余 22 个包通过。这个测试在基准提交 62c0a878（不含本分支任何改动）上同样卡住，不是这次引入的。
- app 的 `-race`：client、nui/pages/routing 通过；nui/pages/quotas 报数据竞争，在 62c0a878 上同样出现（`quotas.view` 渲染路径），不是这次引入的，留给界面队友。
