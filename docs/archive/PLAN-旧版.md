> 本文留作参考：0.0.7 之前的总体规划和各阶段进度，已经过时。现行的计划以 [../PLAN.md](../PLAN.md) 为准，其他说明见 [../CONCEPTS.md](../CONCEPTS.md)。

# Paddock 总体规划

> 一个面板，管理你所有机器上的所有 Agent：本地、服务器、家里的工作站。
> 所有订阅放进一个池子，任何 Agent 都能用；Agent 之间能互相派活、互相发消息，像一个团队一样工作。

设计稿：<https://claude.ai/artifact/Ue2CMUsNeBDzh8ow2A7Emf>（团队看板 / 会话详情 / 订阅与额度）

相关文档：**[产品概念与界面规划](CONCEPTS-愿景-2026-11.md)** · [分布式：主电脑、多台机器、手机](../DISTRIBUTED.md) · [订阅与额度对照](../QUOTAS.md)

---

## 1. 架构

```
┌──────────── Paddock 客户端（MyGo：macOS / Windows / Linux / iOS / Android）────────────┐
│ 团队看板 │ 会话 │ 审批 │ 订阅与额度 │ 路由与分组 │ 机器 │ 设置                          │
└───────────────┬─────────────────────────────────────────────────────────────────────┘
                │ 本机：unix socket ／ 远程：SSH 通道（反向隧道把网关带过去）
┌───────────────┴──────────── agentd（每台机器一个，常驻）────────────────────────────┐
│ ACP 客户端：启动并驱动 Claude Code / Codex / Gemini CLI / OpenCode …                 │
│ 团队总线：注入每个 Agent 的 `paddock` MCP 服务器（发消息、派任务、看队友）            │
│ 会话存储：统一格式记录每个 Agent、每个子 Agent 的完整对话                              │
│ worktree / PTY / 文件改动 / 审批队列                                                  │
└───────────────┬────────────────────────────────────────────────────────────────────┘
                │ 所有模型请求
┌───────────────┴──────────── gateway（已完成核心，internal/gateway）──────────────────┐
│ Anthropic / Responses / Chat 三种格式互转 · 账号池 · 故障转移 · 额度 · 用量         │
└──────────────────────────────────────────────────────────────────────────────────────┘
```

关键点：**所有模型流量都经过网关，所有 Agent 都由 agentd 驱动**，所以 Paddock 天然能看到每个 Agent（包括子 Agent）的每一轮对话。这是做"跨 Agent 对话"和"团队看板"的基础。

---

## 2. 对标 magpie：功能清单

状态：✅ 已完成 ｜ 🟡 部分完成 ｜ ⬜ 计划中

### 2.1 网关与路由
| 功能 | 状态 | 说明 |
|---|---|---|
| Anthropic / OpenAI Chat / OpenAI Responses 互转（流式、工具、图片、thinking） | ✅ | `internal/translate` |
| 同格式透传（不翻译，保真） | ✅ | 多端点厂商自动选 Agent 自己的格式 |
| 账号池、冷却阶梯、额度用完自动切换（内容开始前） | ✅ | `internal/pool` |
| 路由分组 `group/xxx`、模型别名 | ✅ | |
| 分组策略：smart（先用快重置的）、order、rotate、usage、pace | ✅ | `groups[].strategy`，provider 也可设 `strategy` 排它自己的账号；`pool.OrderBy` |
| 会话粘性（按 prompt 缓存保持同一账号） | ✅ | session 头，否则 system + 首条消息的哈希；账号休息或将用完时改走别处，空闲 1 小时遗忘；`sticky: false` 关闭 |
| 嵌套分组、意图路由（小模型判断这轮该用强模型还是便宜模型） | ⬜ | |
| Gemini 格式入口（`/v1beta/models/...`） | ✅ | `:generateContent`、`:streamGenerateContent`（`alt=sse` 或 JSON 数组）、`:countTokens`、模型列表 |
| Responses over WebSocket、`/responses/compact` | ⬜ | Codex 新版会用 |
| 网关中间件（onRequest / onEvent / onResponse 脚本） | ⬜ | 用 Go 插件或 JS（goja）实现 |
| 每个 Key / 账号单独走代理 | 🟡 | 按 provider 配 `proxy`（http / https / socks5 / direct）；单个 Key 各走各的代理待做 |

### 2.2 订阅（读取 Agent 自己的登录）
| 订阅 | 状态 | 说明 |
|---|---|---|
| ChatGPT（Codex 登录） | ✅ | 读取、刷新、额度头、`wham/usage` 主动查询；已用真实账号跑通 |
| Codex 钥匙串存储（`cli_auth_credentials_store = keyring`） | ⬜ | |
| GitHub Copilot（编辑器登录） | 🟡 | 已实现，本机没有登录，未实测 |
| Copilot CLI 登录 | ⬜ | |
| Claude 订阅：给任何 Agent 用（驱动本机 `claude` + MCP 桥） | ✅ | `internal/claudebridge`（移植自 magpie）：每段对话一个 Claude Code 进程（默认交互模式，见下一行；`print` 模式为 `claude -p` stream-json），调用方的系统提示作 system prompt、不带内置工具，调用方的工具经本机回环 HTTP 的 MCP 服务器提供；模型调用工具时回复以 `tool_use` 结束、进程在 MCP 调用里等，Agent 下一轮带回结果时按 tool_use id 接上原进程（提示缓存不丢）；无工具的回复后进程保留 10 分钟接下一轮；找不到进程时新进程收到整段历史。Anthropic / Chat / Responses / Gemini 入口都能用；已用真实账号跑通 Chat、Responses（Codex 格式）的流式回答与工具往返 |
| Claude Code 自己的请求也进池子 | ✅ | 不再透传：Claude Code 经网关的请求和其他 Agent 一样按模型路由到 Claude 账号池（多账号、窗口、用完换号或按分组换到别的厂商），统计照记；它的 OAuth 凭据不再外发；Claude Code 的计费行与身份行去掉（运行的 claude 自己会加）、`output_config.effort` 传给 `--effort`。没有任何 Provider 服务该模型时才回退为透传。原来"Claude Code 直连以保留 Remote Control"的例外取消（远程控制由 Paddock 自己负责），`paddock use claude --direct` 是个别会话的直连开关。已用真实 Claude Code 跑通（含 Bash 工具往返） |
| Claude 多账号（多个 `CLAUDE_CONFIG_DIR`） | ✅ | `providers[].homes`；按 accountUuid 去重；模型取 Claude Code 自己的 model-catalog |
| Claude 额度窗口 | ✅ | 每次回答的 `rate_limit_event`（five_hour / seven_day / seven_day_opus …）实时写入窗口；`api/oauth/usage` 定时查询（凭据取 `.credentials.json` 或钥匙串，按 Claude Code 的刷新锁读取，见 claudelock 移植）；`rejected` 时账号休息到重置时间 |
| Claude 并发上限 | ✅ | 同时运行的 claude 进程数 `max_runs`（默认 8）；满了先回收空闲进程，再等最多 2 分钟，仍满则 503 让路由换号 |
| Claude TUI 驱动（交互模式，按 `cli` 入口计费，约为 `-p` 的一半额度） | ✅ | 默认模式（移植自 magpie 的 claudetui / tuidrive，进程内实现）：`claude` 在本机伪终端里运行（Unix 用 creack/pty，Windows 用 ConPTY / go-pty，200×50），参数同 print 模式但去掉 `-p` 一类、`--permission-mode default --allowedTools mcp__paddock --no-chrome --session-id <uuid>`，工作目录是 Paddock 自己的 `<cache>/paddock/claude-work`（信任提问自动答“是”，首次运行的主题 / 安全说明 / 终端设置 / Chrome 提示按人的方式跳过）；等提示符出现且 MCP 工具已被列出后才发消息；消息按 Claude Code 当作“打字”的分段（≤780 UTF-16 单位、≤2 个换行）用括号粘贴输入再回车，直到会话记录里出现这条用户消息；回答、思考和工具调用从 tap 实时取（`BUN_OPTIONS=--preload tap.js` 包一层 `Bun.FetchSession`，复制 main 请求的 SSE 流和 `anthropic-ratelimit-unified-*` 头），会话记录 `projects/*/<session>.jsonl` 给出“消息已收到”、回合结束（`turn_duration`）和 API 错误（`<synthetic>`，含 rate_limit_info）；对网关仍是同样的 stream-json，所以工具调用结束回复、工具结果接回原进程、空闲复用、缓存保留、并发上限、多账号、额度窗口与 print 模式一致；会话文件在进程结束时删除。`"claude": {"mode": "interactive"|"print"}`（或 provider 级 `mode`）切换；交互模式起不来（没出提示符、要登录、没加载 tap 等）时自动用 print 模式并记日志，该账号 10 分钟内直接走 print；含图片的对话走 print（未移植图片粘贴）。预热仍用 `-p`。已用真实账号（haiku）经网关 Chat 格式跑通工具往返：入口为 `cli`，第二轮读缓存 1307 token；同一请求 print 模式提示词 1089 token、交互模式 1309 token（多了 Claude Code 交互模式自己的系统内容）。额度窗口按整数百分比报告，单次 haiku 往返的差异观测不到 |
| Antigravity 订阅（agy 登录） | ✅ | 读 agy 的登录（钥匙串 `gemini`/`antigravity` 或 `~/.gemini/antigravity-cli/antigravity-oauth-token`，取较新的）、内存中刷新令牌、`loadCodeAssist` / `onboardUser` 取项目；`fetchAvailableModels` 列出账号的模型（Gemini 与 Antigravity 上的 Claude / GPT-OSS）；上游 Code Assist 的 Gemini 格式（`v1internal:streamGenerateContent`），翻译成各 Agent 的格式；窗口取 `retrieveUserQuotaSummary`（Gemini / Claude & GPT 两个池，5 小时 + 周）。已用真实账号跑通 Gemini 3 Flash 的工具往返和 Antigravity 上的 Claude Sonnet |
| Gemini Code Assist（旧 Gemini CLI 登录） | 🟡 | `~/.gemini/oauth_creds.json`，按模型的日额度（`retrieveUserQuota`）；本机没有登录，只有假端点测试 |
| Grok 订阅（Grok Build / X 订阅） | 🟡 | 按 magpie 读 `~/.grok/auth.json`，Responses 格式发往 `cli-chat-proxy.grok.com/v1`，过滤 Grok 不认的工具类型；令牌由 `grok models` 续期。magpie 已把 Grok 的续期和额度移到未公开的插件，额度未接；本机没有登录，只有假端点测试 |
| 每日预热（在指定时间启动 5 小时窗口） | ✅ | `warmup: {"times": ["07:00"], "zone": "Asia/Shanghai", "providers": [...]}`：到点（晚到 1 小时内）给 5 小时窗口未开始的 Claude / Codex 账号发一个最小请求，每天每个时间点一次，记录在 `warmup.json`；`paddock warmup` 立即预热。Antigravity 按 magpie 不预热 |
| 多账号：同一订阅多个登录（多个 CODEX_HOME 等） | ✅ | Codex、Claude、Grok 用 `homes`（目录），Antigravity / Gemini CLI 用 `homes`（凭据文件） |

### 2.3 厂商预设（填 Key 即用）
| 状态 | 说明 |
|---|---|
| ✅ 30 个预设 | 国际：Anthropic、OpenAI、Gemini、xAI、Mistral、Z.ai；国内：DeepSeek、智谱 GLM（Coding Plan / 按量）、Kimi Code 会员、月之暗面 API、MiniMax、腾讯混元 TokenHub（Token Plan / 按量）、阿里云百炼、火山方舟（Coding / Agent Plan）、百度千帆、阶跃星辰、小米 MiMo、华为云 MaaS、美团 LongCat；中转：OpenRouter、硅基流动、魔搭；本地：Ollama、LM Studio。`paddock presets` 可查看 |
| ⬜ | 从 CC Switch / Claude Code / Codex 配置导入；"一键添加到 Paddock"链接 |

### 2.4 用量、额度与账单
| 功能 | 状态 |
|---|---|
| 每个账号的请求数、token、缓存命中 | ✅ |
| 订阅窗口（5 小时 / 周 / 月）读取与展示 | 🟡 Codex、Copilot（AI Credits / 高级请求，月）、MiniMax（5 小时 + 周）、Claude（5 小时 / 周 / 各模型周）、Antigravity（两个池的 5 小时 + 周）、Gemini CLI（各模型日额度）完成；窗口带类型 5h / day / week / month / balance |
| 国内 Coding Plan 余额与额度查询 | 🟡 MiniMax `token_plan/remains`、DeepSeek `user/balance`、硅基流动 `user/info`（已被厂商下线，返回 410 时自动停查）；`paddock usage` 查看 |
| 按列表价折算成本（美元 / 人民币），可自定义价格 | ✅ `internal/pricing` 内置价格表，`prices` / `cny_per_usd` 覆盖；按账号、按模型 |
| 窗口即将重置但剩很多时提醒 | ⬜ |
| 上下文占用分析（多少来自缓存、是什么填满了上下文） | ⬜ |
| OTLP 导出 | ⬜ |

### 2.5 隐私与安全
| 功能 | 状态 |
|---|---|
| 隐私遮罩：发出前把 Key、Token、邮箱等替换成占位符，回复里再换回来 | ✅ `mask.enabled`（`emails`、`words` 可选），流式增量里被拆开的占位符也能还原；`internal/masking` |
| 遮罩记录页（看厂商实际收到了什么） | 🟡 状态接口和 `paddock usage` 有计数与类型（不含原文）；界面页待做 |
| 网关只监听本机；远程通过 SSH | ✅ |

### 2.6 Agent 配置管理
| 功能 | 状态 |
|---|---|
| Agent 目录：Claude Code、Codex、Antigravity CLI（agy）、Gemini CLI（旧）、OpenCode、Qwen Code、Kimi Code、Copilot CLI、Crush、Factory Droid、DeepSeek Harness（dsh）、Codewhale、MiniMax Code、Goose；各 OS 配置路径、LobeHub 图标、ACP 原生/适配器启动命令 | ✅ `internal/agentcfg` |
| 检测安装与版本、一键安装（npm / brew / winget / 官方脚本，`--yes` 才非交互执行） | ✅ `paddock agents`、`paddock agents install` |
| 一键把 Agent 指向网关并选模型（原子改写配置、保留注释和格式；JSON/JSONC、TOML、YAML、.env；备份 + 逐键记录，`paddock restore` 精确还原，外部改动过则只撤回 Paddock 的键） | ✅ `paddock use` / `paddock restore`（`internal/agentcfg/edit`）。所有 Agent 默认经网关（Claude Code 也一样，它的请求进 Claude 账号池），`--direct` 让 Claude Code 直连官方；dsh、MiniMax Code 暂需手动接入；agy / Gemini CLI 需网关的 Gemini 入口 |
| Profiles：一组 Agent 配置一键切换（切换时还原不在 profile 里的 Agent） | ✅ `paddock profile save/use/list/show/delete`（`internal/profile`） |
| Library：指令、MCP 服务器、Skills 写一次，同步到每个 Agent 的格式（指令写在标记块里；只改动 Paddock 写入的条目，同名的用户条目保留并提示） | ✅ `paddock library sync [--dry-run]`（`internal/library`）；子 Agent、slash 命令、Skill router 待做 |
| Library 导入：MCP | ✅ `paddock library import mcp <json/toml 文件 \| - \| url> \| --from agent,…\|all [--project dir]`。粘贴的配置认得 Claude Desktop / Claude Code `mcpServers`、VS Code / Cursor `servers`、Codex `[mcp_servers.*]`（含 `env_vars`、`bearer_token_env_var`、`env_http_headers`）、OpenCode `mcp`、Zed `context_servers`、单个条目；URL 先发 MCP `initialize` 探测 streamable HTTP，不行再 GET 看是不是 SSE，401 时提示需登录（OAuth 的 `resource_metadata`），`--header "K: V"`、`--transport`、`--no-probe`；从已装 Agent 一键导入：Claude Code（用户级 + 项目级 `~/.claude.json` projects 和 `.mcp.json`）、Codex、Gemini、Antigravity、OpenCode、Qwen、Kimi、Copilot、Crush、Droid、Codewhale，以及 Claude Desktop、Cursor（含项目 `.cursor/mcp.json`）、VS Code、Windsurf。统一成库里的 `mcp.json`；变量引用统一写成 `${VAR}`（`${env:X}`、`{env:X}`、`$X` 都会转换），同步时按各 Agent 的写法给（Codex 用 `env_vars` / `bearer_token_env_var` / `env_http_headers`，OpenCode 用 `{env:X}`）；明文密钥在预览里列出，`--env-refs` 把它们换成 `${VAR}` 引用、不写进库里。按名字和命令/URL 去重：同名同内容为 unchanged，同名不同为 conflict（`--replace` 覆盖），不同名同命令为 duplicate；Paddock 自己同步过去的条目不会被再导回来 | Goose（YAML）的配置暂不读取；OAuth 只做提示，不代为登录 |
| Library 导入：Skills | ✅ `paddock library import skill <目录 \| zip \| git 地址> [--ref r] [--path 子目录] \| --from agent,…\|all`。zip（本地、上传或 https 链接）安全解压：拒绝绝对路径、`..`、盘符，跳过链接和特殊文件，按实际写出的字节限制（单文件 16 MiB、总共 64 MiB、5000 个文件）；git 浅克隆（`--depth 1`，可指定分支 / 标签 / 提交，GitHub `/tree/<ref>/<path>`、GitLab `/-/tree/`、Gitea `/src/branch/` 链接自动拆出 ref 和子目录），地址作为 `--` 之后的参数传给用户自己的 git，拒绝 `ext::` 等传输和带密码的地址，关闭交互登录和 hooks，本地裸仓库路径也可以；从各 Agent 的 Skills 目录和 `~/.agents/skills` 导入（跟随链接拷贝实际文件，跳过 Paddock 自己的链接）。校验 SKILL.md 前置信息（`name` 小写字母数字连字符 ≤ 64，`description` 必填 ≤ 1024）；扫描并列出会运行的脚本（按扩展名、shebang、可执行位、二进制文件头）、文件里出现的网络地址，以及值得一看的行（下载后管道给 shell、读凭据文件、读密钥类环境变量、看不见的字符）。来源（种类、地址、ref、提交、子目录、导入时的内容哈希）记在 `library/sources.json` | |
| Library 预览与更新 | ✅ 每个导入都先算出计划：add / replace / unchanged / conflict / duplicate / invalid，每个 MCP 服务器运行的命令行和程序（`npx` / `uvx` 会下载哪个包）、访问的网络地址、明文密钥、需要的环境变量，每个 Skill 的文件数、大小、脚本和发现；`--dry-run` 只看不写。`paddock library update [name…] [--force] [--dry-run]` 按来源重新拉取（git 同一 ref、zip、目录、Agent 目录、配置文件），库里改过的 Skill / 服务器默认不覆盖（`--force` 覆盖）；`paddock library list`、`paddock library remove mcp\|skill <name>`。导入只写库，`paddock library sync` 才写进各 Agent | 界面页待做 |
| Agent 自动更新（检测有新版本、按安装方式更新） | 🟡 有版本检测；更新目前即重新运行安装命令 |
| 给不会搜索的模型加 Web 搜索（MCP：web_search / web_fetch） | ✅ `paddock` MCP 的 `web_search`（默认 DuckDuckGo HTML，无需 Key；有 `BRAVE_API_KEY` 用 Brave）、`web_fetch`（正文提取成 Markdown） |
| 图片 / 视频生成工具（MCP） | 🟡 `generate_image` 经网关的 Responses `image_generation` 工具（ChatGPT / Codex 订阅）；`vision` 借视觉模型看图；视频待做 |
| WSL 内的 Agent | ⬜ |

### 2.7 共享与同步
| 功能 | 状态 |
|---|---|
| 远程机器复用本机网关（SSH 反向隧道） | ⬜ M2 |
| 局域网共享 + 每个客户端独立 Key 和额度上限 | ⬜ |
| 备份 / WebDAV / S3 / 加密 GitHub 仓库同步 | ⬜ |
| Docker 镜像（服务器 / NAS） | ⬜ |

### 2.8 Paddock 独有（magpie 没有）
| 功能 | 说明 |
|---|---|
| ACP 驱动多个 Agent、worktree 隔离、diff 审查 | 指挥台核心 |
| 团队看板：Agent 关系图、消息流、子 Agent 树 | 见第 4、5 节 |
| 跨 Agent 对话接力 | 见第 3 节 |
| 统一审批队列（桌面 + 手机） | ACP `session/request_permission` |
| SSH 远程 Agent 常驻、断线不停 | agentd |

---

## 3. 跨 Agent 对话

目标：任何一段对话，都能交给另一个 Agent 接着做；也能把多个 Agent 的对话放在一起看。

### 3.1 统一会话格式
- 存储格式以 **Anthropic Messages 为骨架**（网关已经用它做中间格式），外加元数据：
  `session_id、agent、model、provider/account、machine、worktree、parent_session（子 Agent 指向父）、team_id`。
- 每条消息记录：内容块（文本 / 图片 / 工具调用 / 工具结果 / thinking）、时间、token 用量。
- 存 SQLite（`modernc.org/sqlite`，无 cgo），图片等附件存文件，按哈希去重。

### 3.2 数据从哪里来（三路，互相补全）
1. **网关**：每个模型请求都经过它，能拿到完整的输入和输出。用请求头区分 Agent 和子 Agent（Paddock 启动 Agent 时注入 `x-paddock-agent` / `x-paddock-session`；Claude Code 自带 `x-claude-code-session-id`、子 Agent 的 `x-claude-code-agent-id`）。
2. **ACP 事件**：agentd 驱动的 Agent 会推送计划、工具调用、权限请求和消息块，是看板实时状态的来源。
3. **Agent 自己的会话文件**：导入不经 Paddock 启动的历史对话（Claude Code、Codex、Gemini CLI、OpenCode 都在本地存了会话记录，格式需逐个适配）。

### 3.3 接力方式
| 方式 | 做法 | 适用 |
|---|---|---|
| 完整历史 | 把统一格式的历史翻译成目标 Agent 能接受的形式：能恢复会话的（ACP `session/load`）直接导入；不能的，作为第一条消息附上历史 | 换个模型或 Agent 接着做 |
| 摘要接力 | 先让便宜模型写一份交接摘要（目标、已做、未做、改过的文件），新 Agent 从摘要开始 | 上下文太长、换团队成员 |
| 网关层续写 | 同一个 Agent 不换，只在网关把后续轮次路由到另一个模型 | 额度用完时无感切换（已经实现） |

注意：加密的 reasoning（Responses 的 `encrypted_content`）和 Claude 的 thinking 签名只能回到同一家甚至同一账号，跨家接力时要剥掉，只保留可读的摘要。

---

## 4. Agent 团队与消息总线

### 4.1 机制
各家 Agent 自带的"多 Agent"都只在自家内部生效（例如 Claude Code 的子 Agent 和团队成员、Codex 的多 Agent）。Paddock 在它们之上加一层**跨厂商的团队总线**：agentd 给每个 Agent 注入一个名为 `paddock` 的 MCP 服务器，提供这些工具：

| 工具 | 作用 |
|---|---|
| `list_teammates` | 列出团队里的 Agent：角色、所用 Agent 和模型、状态、所在机器 |
| `send_message(to, text, attachments)` | 给某个队友或全体发消息；`to` 可以是"你"（人） |
| `read_inbox` / `wait_for_message` | 读取或等待发给自己的消息 |
| `delegate(task, to?, agent?, model?, name?)` | 派一个子任务：可以指定队友，也可以让 Paddock 新开一个 Agent（任意厂商）在新 worktree 里做 |
| `report(status, summary)` | 汇报进度或完成，更新看板 |
| `share(path or snippet)` | 把文件、diff、截图分享给队友 |

- 消息持久化在 agentd，Agent 断开重连不丢；远程机器的 Agent 通过 SSH 通道和本机团队互通。
- 人在看板上 `@某个 Agent` 发消息，走的是同一条总线。
- 每条消息都在看板的"团队消息"流里显示，连线上标出最近一条。

### 4.2 角色与编排
- **主控**：接收你的需求，拆分任务，用 `delegate` 派给工作 Agent，汇总结果。
- **工作 Agent**：各在自己的 worktree 里干活，可以互相发消息对齐接口。
- **子 Agent**：Agent 自己开的（如 Claude Code 的 Explore），挂在父 Agent 下面。
- 预设团队模板：例如"前端 + 后端 + 测试"、"三个模型各做一版，主控挑最好的"。

---

## 5. 子 Agent 怎么看

- **树状结构**：会话详情左侧显示 主控 → 工作 Agent → 子 Agent 的层级，每个节点显示状态点（运行中 / 等待 / 完成 / 出错）。
- **对话里内联**：子 Agent 调用以折叠卡片出现（名字、任务、耗时、结果摘要），点开可以回放它完整的对话、工具调用和用量。
- **识别来源**：网关请求头（子 Agent ID）+ ACP 工具调用事件 + Agent 会话文件里的子会话记录。
- **团队看板**：子 Agent 以小卡片挂在父 Agent 下方，用灰色连线区分。

---

## 6. 界面规划

风格：Apple Liquid Glass 的真实用法 + Paddock 配色，完整规范见 [CONCEPTS.md 第 4 节](CONCEPTS-愿景-2026-11.md#4-视觉规范)。
- 内容区实底（白 / 深灰），卡片不透明；玻璃只用在侧边栏、工具栏、浮层这些导航层，透出的是用户自己的桌面壁纸，App 不画彩色背景。
- 字体：系统字体（SF Pro / 苹方），一个强调色（默认系统蓝，可切换）。
- 状态色：绿（运行中）、橙（等待审批 / 冷却）、灰（完成）、红（出错），同时用文字标注，不只靠颜色。
- **厂商和 Agent 图标一律用官方 logo**：订阅卡片、账号、模型选择器、Agent 头像、看板节点上，每家都显示自己的官方标志，不用字母色块代替。来源是 LobeHub 图标库 `@lobehub/icons-static-svg`（MIT，1000+ 个，覆盖国内厂商），SVG 打包进客户端、离线可用；预设里的 `icon` 字段就是它的文件名（如 `claude`、`deepseek`、`hunyuan`、`xiaomimimo`、`siliconcloud`）。有彩色版（`-color`）就用彩色版，没有就用单色版并按深浅模式着色；Agent 程序同样用官方图标（`claudecode`、`codex`、`geminicli`、`opencode`、`cursor`、`kiro`、`qoder`……）。图标库里没有的，再从厂商官网的品牌资源页取；都没有时才退回字母色块。图标只用来标识服务，不改动、不暗示官方合作，遵守各家品牌规范。
- MyGo 实现：全部是 MyGo 原生 UI（`app/nui`：玻璃顶栏、侧边栏和内容面板，手机的系统标签栏，终端、扫码、推送），桌面和手机共用一套；WebView 只显示 HTML 交付物和预览；只有整个 App 的更新，没有页面热更新（见 CONCEPTS.md 第 8 节"客户端架构与更新"）。

页面：
1. **团队看板**：关系图 / 时间线 / 看板列三种视图，右侧审批和团队消息，底部额度条（设计稿已出）
2. **会话详情**：子 Agent 树、对话（可粘贴图片）、在其他 Agent 中继续（设计稿已出）
3. **订阅与额度**：所有订阅和 Key 的卡片、窗口进度、冷却原因（设计稿已出）
4. 路由与分组：拖拽排序、实时路由决策
5. 机器：SSH 主机、agentd 状态、一键部署
6. 设置：隐私遮罩、Library、Profiles、同步
7. 手机端：审批、进度、推送

---

## 7. 路线图

路线图与验收标准已移到 [CONCEPTS.md 第 14 节](CONCEPTS-愿景-2026-11.md#14-路线图与验收)。

---

## 8. M1 进度：Agent 运行时（agentd + ACP）

| 部分 | 状态 | 说明 |
|---|---|---|
| ACP 客户端 `internal/acp` | ✅ | stdio JSON-RPC 2.0（协议 v1）：initialize（声明 fs 读写 + terminal）、authenticate、session/new、session/load、session/prompt（文本 / 图片 / 资源块）、session/cancel、set_mode、模型选择（config option，旧版 session/set_model 兜底）；处理全部 session/update（未知类型保留原文）；服务 request_permission（可插拔审批）、fs 读写（限制在会话目录内，防符号链接逃逸）、terminal/*（进程组、输出上限）；`$/cancel_request` |
| worktree 与检查点 `internal/worktree` | ✅ | 每个任务一个 worktree + `paddock/<id>` 分支（`.paddock/` 自动加入 info/exclude）；检查点用临时 index 写到 `refs/paddock/checkpoints/<session>/<n>`，不动用户的 index / HEAD；diff、restore（先自动备份） |
| 会话管理 `internal/agentd` | ✅ | Agent 注册表（内置 Claude Code / Codex / Antigravity CLI / Gemini CLI（旧）/ OpenCode / Qwen Code，`agents.json` 可覆盖或新增，如 DeepSeek 原生 Agent）；会话独立于客户端运行；事件 JSONL + 索引落盘；审批队列（任意客户端回答）；附件按哈希存储；每轮前自动检查点；可恢复（session/load） |
| 本地 API | ✅ | `127.0.0.1:3536`，HTTP JSON + SSE 事件流，端点见下 |
| CLI | ✅ | `paddock agentd`、`paddock run`（agentd 在运行就挂到 agentd 上，断开不停；否则进程内运行）、`paddock sessions` |
| 实测 | ✅ | Claude Code（`@agentclientprotocol/claude-agent-acp` 0.115）与 Codex（`@agentclientprotocol/codex-acp` 2.13）各跑通一次：流式消息、工具调用、权限请求、写文件 |
| 终端 | ✅ | 会话的 PTY（Unix 用 creack/pty，Windows 用 ConPTY）：`agent`（Agent 自己的 TUI，在会话目录里接上同一段对话）和 shell（`$SHELL -l`，Windows 为 pwsh / powershell / cmd）。没人看时照常跑；任意多个观看者（可只读），后来的先收到最近 1 MiB 输出（按行截断）再收实时输出，接入时让全屏程序重绘；改大小通知其他观看者；断开不结束，`DELETE` 才结束。CLI：`paddock term <会话> [--shell] [--readonly] [--conversation]`（本机 agentd 或经已配对的 Hub，raw 模式，`Ctrl-]` 断开） |
| 对话 / 终端切换 | ✅ | `POST /v1/sessions/{id}/view {view: terminal}`：本轮没在跑时先打检查点，停掉 ACP 进程，用 resume 在 PTY 里启动原生 TUI（Claude Code `claude --resume <id>`、Codex `codex resume <id>`、Antigravity `agy --conversation <id>`、Gemini `--resume`、OpenCode `--session`、Qwen `--resume`；ACP 会话 id 就是 Agent 自己的会话 id），环境变量同 ACP 进程（经网关时 Codex 另加 `-c openai_base_url=…`）。`{view: conversation}` 或 TUI 自己退出时打检查点并用 `session/load` 回到 ACP。实测：Claude Code 两个方向都接上了同一段对话。限制见 CONCEPTS.md 第 7 节 |
| 审批与权限模式 | ✅ | 见下方"审批、规则、危险操作、权限模式"一节（CONCEPTS.md 5.5） |
| 待做 | ⬜ | WebSocket、终端输出实时推送、`agy` / OpenCode 实测（统一会话格式、团队总线、子 Agent 树见第 9 节） |

### agentd API

所有请求只接受回环地址的 Host，以及空或回环的 Origin。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/v1/agents` | Agent 列表：`id, name, icon（LobeHub 图标名）, command, args, installed`，`defaults`（该 Agent 的默认设置，见下） |
| GET | `/v1/defaults` | 每个 Agent 的默认设置（`defaults.json`，`paddock default` 管理）：`{agent: {model, mode, effort, direct, device}}` |
| PUT | `/v1/defaults/{agent}` | 替换一个 Agent 的默认设置（空对象即清除）→ 全部默认设置。新建任何会话（API、团队成员、`delegate` 的工作 Agent、换 Agent 的 Fork）时，没给的 model / mode / effort 取默认值；`direct: true` 让该 Agent（如 Claude Code）不经网关；没指定机器时放到 `device`（Fork / 交接 / 合并留在原会话的机器上，`node: "local"` 明确指 Hub） |
| GET / POST | `/v1/sessions` | 会话列表 / 新建：`{agent, dir, worktree, model, mode, effort, direct, env, auto_approve, title, prompt, node, id, mcp}` → Meta。**默认所有会话都经 Paddock 网关**（Claude Code 也一样），`direct: true` 才让 Agent 直连厂商（`paddock run --direct` / `paddock team start --direct`；旧的 `gateway` 字段保留但不再需要）。`node`：在哪台机器上跑（节点名、`auto` 按负载、空为本机，见第 10 节）；`id`、`mcp` 供 Hub 在节点上建会话时用 |
| GET | `/v1/sessions/{id}` | Meta：`id, agent, dir, repo, worktree, branch, model, mode（Agent 自己的 ACP 模式）, permission_mode（ask / edit / plan / bypass）, mode_grant（临时模式：{mode, previous, reason, until, approval, granted}）, status, turns, title, acp_session, view（terminal 时为终端模式）, checkout（主仓库检出）, remote（远程仓库地址）, created, updated` |
| POST | `/v1/sessions/{id}/prompt` | `{text, images:[{data(base64), mime_type} 或 {hash}], files:[相对路径], delivery}`。Agent 空闲时立即执行；一轮进行中时按 `delivery` 送达：`queue`（默认，排在本轮和已排队的之后）、`steer`（送进正在进行的这一轮，Agent 下一步就读到；仅 Meta `steer: true` 的 Agent，否则排到队首）、`interrupt`（停下本轮，接着执行这条，队列其余保留）。送进本轮的消息记为带 `steered: true` 的 `prompt` 事件，不另起一轮 |
| DELETE | `/v1/sessions/{id}/queue/{qid}` | 撤回一条排队中的消息 |
| POST | `/v1/sessions/{id}/queue/{qid}/send` | 立即发送一条排队中的消息：`{delivery: steer / interrupt}`，不给则能 steer 就 steer，否则 interrupt |
| POST | `/v1/sessions/{id}/queue/{qid}/move` | `{to}`：把排队中的消息移到第 `to` 位（0 为下一条） |
| POST | `/v1/sessions/{id}/queue/resume` | 让暂停的队列继续 |
| GET | `/v1/sessions/{id}/events?since=N` | SSE：`id: <seq>`，`data: Event`；先补发历史再推实时，支持 `Last-Event-ID` |
| POST | `/v1/sessions/{id}/cancel` · `/stop` · `/resume` | 取消当前轮 / 结束进程 / 重新拉起。`cancel` 不带请求体时清空队列（工作流、CLI 的用法）；`{keep_queue: true}`（界面的"停止"）保留队列并暂停：`queue` 事件和 Meta 带 `paused` / `queue_paused`，`queue/resume` 或下一条消息让它继续（那条消息先执行） |
| GET | `/v1/sessions/{id}/checkpoints` · `/checkpoints/{n}/diff` | 检查点列表 / 从 n 到现在的 patch |
| POST | `/v1/sessions/{id}/checkpoints/{n}/restore` | 恢复，返回自动备份的检查点 |
| GET | `/v1/approvals` | 待处理项（审批 / 模式申请 / 提问 / 工作流上限 `workflow_limit`），按时间排序，Approval 见下节 |
| POST | `/v1/approvals/{id}` | 回答一项：AnswerRequest（见下节） |
| POST | `/v1/approvals/answer` | 批量回答：`{ids?, select?, decision, reason?, …}` → `{answered, skipped, failed}` |
| GET | `/v1/approvals/events` | SSE：队列的实时变化（`snapshot / approval / resolved / mode / rule / rule_deleted`） |
| GET / POST | `/v1/rules` | 审批规则列表 / 新建（Rule） |
| GET / PUT / DELETE | `/v1/rules/{id}` | 单条规则 |
| GET / PUT | `/v1/guard` | 危险操作守卫：`{config: GuardConfig, checks:[{check, message}]}` / 替换配置 |
| POST | `/v1/guard/check` | `{tool_call, session? 或 dir?}` → `{facts, danger}`：试一下某个工具调用会不会被拦 |
| POST | `/v1/sessions/{id}/mode` | `{mode, duration?, reason?}` → Meta：切换权限模式（`ask / edit / plan / bypass` 或 Agent 自己的模式 id）；给了 duration 就是临时的（到期切回） |
| POST | `/v1/sessions/{id}/mode/request` | `{mode, reason, duration?}` → `{approved, mode, until, reason, approval}`：代 Agent 申请模式（同 `request_mode` 工具），阻塞到有人回答 |
| POST | `/v1/sessions/{id}/mode/revoke` | 立即收回临时模式 → Meta（`?cause=task_done` 表示任务结束，没有临时模式时不报错） |
| POST / GET | `/v1/attachments` · `/v1/attachments/{hash}` | 上传（原始 body + Content-Type）→ `{hash, mime, size}` / 下载 |
| POST | `/v1/sessions/{id}/checkpoints` | `{message}` → `{checkpoint, created}`：立即打一个检查点（和上一个相同时 `created: false`；节点会话在节点上打） |
| GET | `/v1/sessions/{id}/git` | `{repo, root, main, remote}`：会话目录所在的仓库、worktree 根、主检出、远程地址（节点会话在节点上查） |
| GET / POST | `/v1/sessions/{id}/terminals` | 终端列表 `[TermInfo]` / 启动 `{name?: agent \| shell \| 其他名字, kind?, cols, rows}` → TermInfo（已在跑就返回它）。TermInfo = `{session, name, kind, command, args, dir, pid, cols, rows, resumed, started, running, exited, exit_code, viewers}` |
| GET | `/v1/sessions/{id}/terminals/{name}/ws?cols=&rows=&readonly=1&no_create=1` | WebSocket：二进制消息是终端字节（双向），文本消息是 JSON 控制消息。服务端 → 客户端：先 `{t:"hello", terminal: TermInfo, readonly}`，然后最近的输出、实时输出、`{t:"resize", cols, rows}`（别的观看者改了大小）、`{t:"exit", code}`、`{t:"error", message}`；客户端 → 服务端：`{t:"resize", cols, rows}`。终端不存在时按 `name` 启动（`agent` 进入终端模式），`readonly` / `no_create` 时不启动；只读观看者的输入和改大小被忽略 |
| POST | `/v1/sessions/{id}/terminals/{name}/resize` | `{cols, rows}` |
| DELETE | `/v1/sessions/{id}/terminals/{name}` | 结束（`agent` 结束后回到对话模式） |
| POST | `/v1/sessions/{id}/view` | `{view: terminal \| conversation, cols?, rows?}` → Meta：在对话模式和终端模式之间切换 |
| POST | `/v1/checkouts` | `{url, dir?}` → `{path, remote, existed}`：在本机克隆仓库（默认 `~/paddock/<名字>`；已有同一远程仓库的检出就复用）。供 Hub 在节点上自动克隆 |

Event：`{seq, time, session, kind, data}`。status 取值：`starting / idle / running / waiting（等审批）/ terminal（终端模式）/ stopped / exited / error`。kind 与 data：

| kind | data |
|---|---|
| `session` | Meta |
| `ready` | `{agent, capabilities, acp_session, modes, models:[{value,name}], model}` |
| `prompt` | `{text, images:[{hash, mime, size}], files}` |
| `update` | ACP `session/update` 原文 `{sessionId, update:{sessionUpdate, ...}}` |
| `permission` | 同 `/v1/approvals` 的一项（审批、模式申请或提问） |
| `resolved` | Resolution：`{id, type, outcome: selected/cancelled/accept/decline/completed, option_id, kind, auto, by, rule, reason, answers, mode, until}` |
| `mode` | ModeEvent：`{permission_mode, agent_mode, previous, grant, cause: start/set/grant/expire/revoke/task_done/agent}` |
| `turn_end` | `{stop_reason}` 或 `{error}` |
| `status` | `{status, error}` |
| `checkpoint` | `{session, n, commit, tree, time, message}`；恢复时 `{restored, backup}` |
| `error` / `notice` | `{message}` |
| `terminal` | `{view: terminal \| conversation, terminal: TermInfo, resumed}`：进入 / 离开终端模式 |

| `bus` | 团队总线消息：`{direction: in/out, message: BusMessage}` |
| `deliverable` | 新的交付物版本：Deliverable |

磁盘：`$PADDOCK_HOME/sessions/index.json`、`sessions/<id>/{meta.json, events.jsonl, agent.log}`、`attachments/<sha256>.<ext>`、`paddock.db`（统一会话存储，见第 9 节）。

### 审批、规则、危险操作、权限模式（CONCEPTS.md 5.5）

实现在 `internal/agentd`（facts.go 解析请求、guard.go 守卫、rules.go 规则匹配、approvals.go 队列 / 批量 / 提问 / 实时流、modes.go 模式与申请、approvalsapi.go 端点），规则表在 `internal/store`（迁移 3 `approval_rules`），`request_mode` 在 `internal/team` 的总线。

**一个请求怎么处理**（`session/request_permission`、`elicitation/create`、`request_mode`）：
1. **读出要做什么**（Facts）：工具名（Claude Code 的 `_meta.claudeCode.toolName`）、ACP kind、标题、命令（`rawInput.command` 字符串或 argv，`bash -lc` 解包；没有时取标题里的命令）、拆开的子命令（`&& || ; |`、换行、`sh -c` / `eval` / `$(…)` / 反引号都拆出来，去掉 `FOO=1`、`sudo`、`env`、`timeout` 等前缀）、cwd、路径（locations、diff、`file_path` / `path` / `paths`、Codex 的 `changes` 和补丁头）、网址、是否只读（kind read/search/think/fetch，或全部子命令是已知只读命令，或 Codex 的 `parsed_cmd` 都是 read/list/search）。Claude Code 的权限请求只带 id、标题、输入，kind 和位置来自之前的 `tool_call` 更新，会话按 toolCallId 合并。
2. **分类**：选项不是允许/拒绝（或 `AskUserQuestion` 工具）→ 提问；kind `switch_mode` / `ExitPlanMode` / `EnterPlanMode` → 模式申请（按选项算出每个模式对应哪个选项）；其余是审批，先过**危险操作守卫**。
3. **自动处理**（只对普通审批）：拒绝规则先生效（危险操作也可以被拒绝规则拒掉）；守卫命中的永远问人；`plan` 模式下 Agent 没有自己的规划模式时，非只读请求自动拒绝；`bypass`（以及旧的 `auto_approve`）全部允许；`edit` 允许工作区内的编辑和只读请求；然后匹配允许规则。自动处理同样写 `permission` + `resolved`（`auto: true, by: rule/bypass/auto_edit/plan/auto_approve, rule`），所以会话里有记录，规则的 `hits / last_used` 累加。
4. 其余进队列等人回答（或本轮被取消）。

**外部条目**：不是会话请求的待办也能进同一个队列：`Manager.AddExternal(Approval, answer)`（type 不能是 permission / mode / question，必须带 options），`RemoveExternal(id, Resolution)` 撤回。它们和别的卡片一样出现在 `GET /v1/approvals`、事件流（因此有推送、手机端），用 `POST /v1/approvals/{id}` 或批量回答；回答时调用登记的回调（`decision` 换成所选选项的 id，"always" 当一次，不建规则）。只能由人回答：规则、模式（bypass / auto_edit / plan）不碰它们，`by` 不是 user / batch 的回答被拒；批量回答的选择器只有在 `select.type` 写明该类型时才会选中它们（拒绝也一样）。目前的外部条目是工作流引擎的 `workflow_limit`（见第 11 节）。

**Approval**（队列的一项）：`{id, session, type: permission/mode/question/workflow_limit, tool_call, options, created, agent, agent_name, node, project, project_name, team, task, task_title, name, permission_mode, tool, kind, title, command, commands, cwd, paths, urls, read_only, danger:[{check, message}], mode_request, question}`。分组字段由团队层（`ApprovalContexter`）补全。`mode_request = {mode, from, reason, duration, source: tool/agent, options}`；`question = {message, fields:[{key, title, question, type: single/multi/text/boolean/number, options:[{value, label, description}], other, required}], url, elicitation_id, choices, source: elicitation/permission}`。

**AnswerRequest**：`{decision, reason?, scope?, dir?, rule?, mode?, duration?, answers?, choice?, choices?, text?}`。
- `decision`：`allow_once / allow_always / reject_once / reject_always`、简写 `allow / always / reject(deny)`、optionId；提问用 `accept`（给了答案时默认）/ `decline` / `cancel`。
- **总是允许 / 总是拒绝**变成规则：`scope` = `command`（这条命令，默认用于命令）、`prefix`（这类命令：前一两个词 + `*`，如 `npm install *`）、`tool`（这个工具，默认）、`dir`（这个目录里的这类操作，默认取路径的公共目录）、`url`（这个域名，默认用于 fetch）、`session`（整个会话）；或直接给 `rule`。规则默认限定同一个 Agent、同一个项目（团队层的项目 id，没有时用主检出路径）。**Paddock 记规则，给 Agent 的回答是"允许一次"**，这样 Agent 自己不会记住，规则在设置里可见、可删；危险操作的"总是"只当一次，不建规则。没有规则库时（节点自己、没有团队层）照旧把 allow_always 交给 Agent。
- `reason`（拒绝时）：作为消息交给 Agent：Agent 空闲时立刻作为一轮提示发过去（`origin: approval`），忙时在本轮结束后发，或者附在下一条提示前面。
- 提问：`answers` 按字段 key 给（单选是值或标签，多选是列表），`choice / choices / text` 是第一题的简写（`text` 进它的"其他"框）。按 Agent 要的格式回：elicitation 回 `{action: accept, content}`（Claude Code 的 `question_N` / `question_N_custom`）、选项式回所选 optionId。
- 模式申请：`mode`、`duration` 可以改批准的模式和时长。

**批量**：`POST /v1/approvals/answer` `{ids}` 或 `{select: {all, session, agent, team, task, project, node, kind, tool, type, read_only}}` 加同样的回答字段。用选择器时：允许类回答跳过守卫命中的项、提问和模式申请（除非 `select.type` 点名）；拒绝类回答把提问当 decline。返回 `{answered, skipped:[{id, reason}], failed:[{id, reason}]}`。

**实时流** `GET /v1/approvals/events`（SSE，`event:` 为 kind，`data:` 为 `{seq, time, kind, session, data}`）：先 `snapshot`（待处理列表），然后 `approval`（新项）、`resolved`（被回答或撤回：各设备据此去掉卡片）、`mode`（模式变化：金色 bypass 标签）、`rule` / `rule_deleted`。节点会话的事件经 Hub 转发也进这个流。

**规则** Rule：`{id, decision: allow/reject, agent, project, device, session, team, task, tool, kind, command, dir, url, note, source: always/manual, approval, hits, last_used, created, updated}`；设置的字段都要匹配，空字段不限。`command` 是 glob（`*` 任意字符），**每个子命令都要匹配**（`npm install *` 不会放过 `npm install x && rm -rf y` 或 `$(…)` 里的命令），或者整行完全相同；`dir` 要求所有路径（和命令的 cwd）都在目录里；`url` 是域名（含子域名）或网址 glob；`project` 是项目 id 或路径。拒绝规则优先。新建的规则至少要有一个字段。

**危险操作守卫**（`guard.json`，`GET/PUT /v1/guard`）：内置检查（可用 `disable` 关掉）：
- `rm-outside-workspace`：递归删除（`rm -r`、`rmdir`、带通配的 rm、`find -delete` / `-exec rm`）的目标在工作区外（会跟踪 `cd`，`~` / `$HOME` 展开，其他变量和替换当作未知）；临时目录默认允许（`allow_delete` 可改）；
- `git-force-push`：`git push --force / -f / --force-with-lease / +refspec / --delete / :branch / --mirror`、`branch -D`、`filter-branch` 等，目标不是 Paddock 自己的分支（`private_branches`，默认 `paddock/*`）；
- `git-discard`：`reset --hard`、`clean -f`、`checkout -f`、`restore`，除非在会话自己的 Paddock worktree 里；
- `secret-files`：改动 `.env`、`.env.*`（`.env.example` 等模板除外）、`*.pem`、`*.key`、`id_rsa*`、`.npmrc`、`credentials*.json` 等（编辑类 kind，或会写它们的命令：重定向、`sed -i`、`cp`、`rm`…），`secrets` 可加；
- `credential-dirs`：任何访问 `~/.ssh`、`~/.aws`、`~/.gnupg`、`~/.kube`、`~/.config/gcloud`、`~/.config/gh`、`~/.docker/config.json`、`~/.codex/auth.json`、`~/.claude/.credentials.json`、钥匙串（含 `security find-*-password`）等，`protect` 可加路径；
- `paddock-home`：访问 Paddock 自己的目录（`$PADDOCK_HOME`）；
- `privileged`（sudo / doas / su）、`disk`（mkfs、`dd of=/dev/…`、`diskutil erase…`、`chmod/chown -R` 到 `/` 或 `~`）、`pipe-to-shell`（`curl … | sh`）；
- `patterns`：自定义 `{id, message, command（正则）, path（glob）, url（正则）, kinds}`。

**权限模式**：`ask`（每步询问）/ `edit`（自动允许编辑）/ `plan`（只读规划）/ `bypass`。别名：`default / manual → ask`、`acceptEdits / auto-edit → edit`、`bypassPermissions / yolo / full-access → bypass`；其他字符串当作 Agent 自己的模式 id。新建会话的 `mode` 字段两种都收（默认值仍来自 `defaults.json`）。每个 Agent 的映射在注册表的 `modes`（`agents.json` 可覆盖）：Claude Code `{ask: default, edit: acceptEdits, plan: plan, bypass: bypassPermissions}`，Codex `{ask: read-only, edit: workspace-write|auto, plan: read-only, bypass: agent-full-access|full-access}`；其他 Agent 按它报告的可用模式猜（plan/architect/read-only → plan，bypass/yolo/full → bypass，accept/edit/auto → edit，default/ask/code → ask）。
- **默认由 Paddock 执行 edit 和 bypass**：Agent 留在它"会问"的模式（Claude Code `default`、Codex `read-only`），每个请求仍到 Paddock，由 Paddock 按模式放行，守卫一直有效。原因：Agent 原生的 `bypassPermissions` / `full-access` 根本不发权限请求，`acceptEdits` 不问编辑，危险操作就拦不住了。`modes.native: true` 改为切到 Agent 自己的模式（更少的往返，但守卫只能看到 Agent 还会问的请求）。`plan` 总是用 Agent 自己的规划模式；没有的 Agent 由 Paddock 拒绝非只读请求。
- Agent 自己切换模式（`current_mode_update`，例如在别处批准了 ExitPlanMode）时，Paddock 把它映射回权限模式、清掉临时模式，Paddock 执行的模式下再把 Agent 切回"会问"的模式。

**模式申请**：
- `paddock` MCP 总线的 `request_mode(mode, reason, duration?)`（duration：分钟数或 `"30m"`、`"2h"`，不给就是到任务结束），队列里出现一张 `type: mode` 的卡（理由、时长、当前模式），工具调用一直等到有人回答（最多 15 分钟，超时撤回）。批准后切换（可以改模式和时长），返回 `Approved … until 15:04`；拒绝返回理由。
- Agent 自己的申请：Claude Code 的 ExitPlanMode（kind `switch_mode`，`rawInput.plan` 作为理由）也是一张模式卡；批准某个模式时，在 Paddock 执行的模式下选 Agent 的"手动批准"选项（`exit-plan-default`），由 Paddock 设成所选模式（不会选 `exit-plan-bypass` 让 Agent 自己放开）；选"继续规划"就是拒绝。
- **切回**：到期（`expire`）、任务结束（Agent `report` done/failed 时 → `task_done`）、`POST …/mode/revoke`（`revoke`）都切回申请前的模式。临时模式不跨进程：会话停止或 agentd 重启后回到之前的模式。危险操作在 bypass 期间仍然要问。

**提问**（Agent 的提问也走审批队列）：Paddock 在 `initialize` 声明 `elicitation: {form, url}`，Claude Code 适配器（0.115）因此启用 `AskUserQuestion`，把它作为 `elicitation/create`（form 模式：单选 `oneOf`、多选 `items.anyOf`、每题一个 `question_N_custom` "其他"框）发过来；MCP 服务器的 elicitation 同样经适配器转来；url 模式是"请打开这个链接"，Agent 发 `elicitation/complete` 时卡片自动消失。选项不是允许/拒绝的权限请求也当提问。提问不受规则、模式、bypass 影响，只能由人回答。

**节点会话**：**规则在 Hub 上评估**（规则存在 Hub 的库里，作用域引用只有 Hub 知道的项目 / 任务 / 团队；只有一份数据，撤销立即生效，不存在复制滞后）：Hub 收到节点转来的 `permission` 事件（以及轮询发现的、Hub 重启前就在等的请求）时用自己的规则和守卫判断，命中就经节点 API 回答（`by: rule`）。"总是允许"的规则也在 Hub 上建，节点收到的是"允许一次"。**模式和守卫在节点本地执行**：权限模式是会话状态，`/mode` 经 Hub 转到节点；Hub 把自己的守卫配置推给节点（连上时和变化后），所以节点和 Hub 断开时 bypass / edit 仍然照常自动放行、危险操作仍然拦下（规则要等重连后由 Hub 处理）。`request_mode` 对节点会话经 Hub 转到节点的 `/mode/request`。

**限制**：Agent 自己的设置（如 Claude Code `settings.json` 的 allow 规则）放行、不发请求的操作，Paddock 看不到；`native` 映射下同理。守卫基于命令行的静态解析：脚本文件里的命令、别名、复杂的变量拼接看不到（未知变量的递归删除按危险处理）。

---

## 9. M3 进度：跨厂商 Agent 团队

| 部分 | 状态 | 说明 |
|---|---|---|
| 统一会话存储 `internal/store` | ✅ | `$PADDOCK_HOME/paddock.db`（modernc.org/sqlite，WAL，`PRAGMA user_version` 迁移）：工作区 / 项目 / 任务 / 团队 / 会话（子 Agent 用 `parent` 挂在父会话下）/ 消息树（每条消息有 `parent`，会话的 `head` 指向当前叶子，分叉、回滚都不丢历史）/ 用量 / 附件（按哈希）/ 总线消息与收件箱 / 团队事件 / 交付物与版本。内容块是 Anthropic Messages 格式加 ACP 字段（tool kind、status、paths）；`StripVendor` 跨厂商时剥掉 thinking 签名、redacted thinking、Responses 加密 reasoning |
| 从 JSONL 导入 `internal/team` | ✅ | `events.jsonl` 仍是原始日志；存储由它生成：agentd 的每个事件实时导入（每轮一条 user + 一条 assistant 消息，工具调用合并为 tool_use / tool_result，记录轮前检查点号），启动时补导入没导完的会话（`imported_seq`） |
| 团队总线 `paddock` MCP `internal/mcpbus` | ✅ | 每个会话由 agentd 注入一个 stdio MCP 服务器（`paddock mcp-bus`，`session/new` 和 `session/load` 都带上），它只是代理：工具在 agentd 里执行（`POST /v1/bus/call`，按会话派生的 HMAC token 认证）。工具：`list_teammates`、`send_message`、`read_inbox`、`wait_for_message`、`delegate`、`consult`、`report`、`share`、`present`、`web_search`、`web_fetch`（这两个只给没有自带联网的程序：Claude Code、Codex 不给）、`generate_image`、`vision`、`request_mode`（申请权限模式，见第 8 节） |
| 消息投递 | ✅ | 持久化在 SQLite；`to` 可以是名字 / 角色 / 会话 id / `*` / `you`（人）。在 `wait_for_message` 的直接唤醒；空闲的 Agent 自动收到一轮提示（消息内容 + 附件复制到 `.paddock/inbox/`）；忙的在本轮结束后或下一轮提示前收到（`PromptPrefix`）；都出现在发送方和接收方的事件流（`bus`）与团队事件流 |
| 团队编排 | ✅ | `POST /v1/teams` 模板：`single`（单 Agent）、`lead_workers`（主控拿到团队提示，用 `delegate` 派活；`workers` 是建议名单）、`versions`（N 个 Agent 各做一版，主控等汇报后比较、挑选、合并）。`delegate` 在主仓库下新开 worktree（从委派者当前文件的检查点分出）、任意厂商、加入团队；完成用 `report` 汇报给委派者（同时抄送"你"）。`device` 可指定节点或 `auto`，`dir` 是该设备上的检出（见第 10 节）；不给 `dir` 时用项目在该设备上登记的检出，没有就按远程仓库自动克隆并登记 |
| 对话操作 | ✅ | Fork（从消息分叉：复制到该点的历史 + 从该点检查点建新 worktree + 新会话，可换 Agent / 模型；历史作为上下文交给新 Agent）、拆分（每项一个 Fork，原会话变主控并建团队）、交接（同一 Agent 且支持 `session/load` 时原生加载；否则历史作为上下文；或经网关用便宜模型写交接摘要）、回滚（恢复检查点 + 移动树指针，被撤销的支线保留，下一轮告知 Agent）、合并（给各分支打快照提交，交给主控 Agent 比较并合并） |
| Agent 名字（CONCEPTS.md 第 3 节） | ✅ | 每个 Agent（含子 Agent）都有好认的角色名，存储迁移 4：`sessions.name_source / delegated_by / task`。来源优先级：`user`（人在派活接口或建团队时给的名字、`PATCH /v1/sessions/{id}` 改名）> `delegate`（`delegate` 的 `name`，工具说明要求 2–6 字的角色名如 后端 / 测试 / 代码审查；厂商名、模型名、Agent id、会话 id 一律拒收，没给 `name` 时用不泛泛的 `role`）> `auto`（都没有时先用 `fallback` 的“工作 Agent N”，后台用便宜模型经网关从任务描述生成一次，生成的名字同样过滤厂商名；仍是 fallback 才替换）。内部子 Agent（Claude Code Task / Agent、Codex 子任务）按类型命名（如 Explore），通用类型（general-purpose）按描述，`name_source: subagent`；描述未到前先给 fallback。主控 / 合并 / Fork 的默认名为 `system`。名字在一棵树内唯一（团队；不在团队里则从根往下的整棵会话树），重名加“·2”“·3”；定下后不再变，只有人能改。改名（人改、自动名到达、子 Agent 名到达）发团队事件 `renamed {session, name, previous, name_source}`。API（团队看板成员、`/v1/teams/{id}/tree`、`/v1/sessions/{id}/tree` 节点、`PATCH` 返回的会话）带 `name, name_source, delegated_by`（委派者会话 id，人为 `you`）、`task`（交给它的任务原文） |
| 子 Agent 树 | ✅ | ACP 工具调用里的子 Agent（Claude Code 的 Task / Agent：`rawInput.subagent_type` 或 `_meta.claudeCode.toolName`；其他 Agent 的 spawn 工具）和 `subagent_update` 变成存储里的子节点（状态、标题、结果摘要）；`GET /v1/teams/{id}/tree`、`/v1/sessions/{id}/tree` |
| 交付物 | ✅ | 自动识别工具调用写出的 `.png/.jpg/.gif/.webp/.svg/.pdf/.html/.md`、工具结果里的图片（截图），每轮结束记录会话的 diff；`present` 主动交付；同一路径多次交付形成版本（内容哈希相同不加版本）；内容存附件库 |
| 测试 | ✅ | 假 ACP Agent（`acptest` 支持 `mcp [...]` 脚本：调 MCP 工具、写文件、子 Agent）跑通：主控派活给两个不同"厂商"的工作 Agent、互发消息、汇报、交付、子 Agent、合并；临时 git 仓库上的 Fork / 回滚 / 交接（load、摘要、历史）/ 拆分；能力工具对假网关；JSONL 导入 |
| 待做 | ⬜ | 公网分享链接（中继，M5）、网关请求头补全子 Agent 的完整对话、`screenshot` 工具、各 Agent 自己会话文件的导入、回滚时可选"新开 ACP 会话"彻底清除 Agent 侧上下文 |

### Library API（同一个 agentd，`internal/library/api.go`，经 `AddRoutes` 注册）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/v1/library` | `{dir, instructions, mcp:[{name, server, runs, source}], skills:[{name, description, source, edited}]}`；`source` 是来源（`kind, source, ref, path, scope, commit, hash, imported`），手写的条目没有；`edited` 表示导入后在库里改过 |
| GET | `/v1/library/sources?project=` | 可以导入的位置：`{mcp:[{agent, name, path, scope, key}], skills:{agent: 目录}}` |
| POST | `/v1/library/mcp/preview` · `/v1/library/mcp/import` | `{source:{text \| file \| url(+transport, headers, no_probe, name) \| agents:[id…或"all"](+project)}, options:{replace, env_refs, only:[名字]}}` → Plan。preview 不写任何东西 |
| POST | `/v1/library/skills/preview` · `/v1/library/skills/import` | `{source:{path(目录或 zip) \| url(git 或 zip 链接, +ref, subpath) \| zip(base64 上传) \| agents:[…]}, options:{replace, only}}` → Plan |
| POST | `/v1/library/update` | `{names:[…](空为全部), options:{dry_run, replace(覆盖库里的改动)}}` → Plan |
| DELETE | `/v1/library/mcp/{name}` · `/v1/library/skills/{name}` | 从库里删除（下次同步时从各 Agent 撤回）；没有时 404 |
| POST | `/v1/library/sync` | `{dry_run, agents:[…](空为本机检测到的全部)}` → `{Changes:[{Agent, Path, What}], Problems}` |

Plan = `{dry_run, mcp:[{name, action, reason, server, current, from, runs, binary, network, secrets, env_needed, oauth, notes, source}], skills:[{name, description, action, reason, files, bytes, scripts:[{path, kind, exec}], findings:[{kind, file, line, text}], network, notes, source}], problems}`；action 为 `add / replace / unchanged / conflict / duplicate / invalid / skip`。

### 团队 API（同一个 agentd，`127.0.0.1:3536`）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/v1/projects` · `/v1/tasks?project=` | 项目（按仓库）/ 任务 |
| GET | `/v1/checkouts?project=` · `/v1/projects/{id}/checkouts` | 项目在各设备上的检出 `[{project, device（local 为 Hub）, path, remote, source: session/manual/clone, updated}]`。会话一跑就自动记录（按主检出和远程仓库归到同一项目） |
| PUT / DELETE | `/v1/projects/{id}/checkouts/{device}` | `{path?, remote?, clone?}`：手动登记；`clone: true` 或不给 path 时在该设备上克隆项目的远程仓库 / 删除登记 |
| GET / POST | `/v1/teams` | 团队列表（每项是 TeamStatus）/ 新建：`{title, description, dir, template: single/lead_workers/versions, lead:{agent, model, mode, name}, workers:[{agent, model, name, role}], worktree, gateway, auto_approve}` → TeamStatus |
| GET | `/v1/teams/{id}` | TeamStatus：团队字段 + `task_info`、`state`（working / waiting / attention / done / idle）、`members:[会话行 + live_status, approvals, usage, subagents, machine, offline]`、`messages`、`unread_for_you`、`deliverables`、`approvals`、`machines`（见第 10 节“看板上的机器”） |
| GET | `/v1/teams/{id}/tree` | `[Node]`：主控 → 工作 Agent → 子 Agent；Node = `{session, kind: agent/subagent, role, name, agent, model, status, title, branch, origin, report, summary, children}` |
| GET / POST | `/v1/teams/{id}/messages` | 总线消息（`?since=<id>`，每项另有 `from_device, to_device, cross_machine`）/ 人发消息：`{to（名字 / 角色 / 会话 / "*"，默认主控）, text, attachments:[hash]}` |
| GET | `/v1/teams/{id}/events?since=N` | SSE：`id: <seq>`、`data: TeamEvent {seq, team, time, kind, data}`；kind：`team`、`member`、`message`、`report`、`status`、`waiting`、`subagent`、`renamed`、`deliverable`、`split`、`handoff`、`rewind`、`merge` |
| POST | `/v1/teams/{id}/delegate` | 以主控的身份派活：`{task, to?, agent?, model?, device?, dir?, name?, role?}`（这里的 `name` 算人起的名字，`name_source: user`） |
| PATCH | `/v1/sessions/{id}` | 人给 Agent 改名：`{name}` → 会话（重名自动加“·2”；空名 400）；发团队事件 `renamed` |
| POST | `/v1/teams/{id}/merge` · `/v1/merge` | `{sessions:[a, b], into?, agent?, model?, note?}` → `{session}`（团队接口默认合并到主控） |
| POST | `/v1/teams/{id}/stop` | 停止所有成员 |
| GET / POST | `/v1/inbox?unread=1` · `/v1/inbox/read` | 人的收件箱（汇报、发给"你"的消息）/ 标记已读 `{ids}` |
| GET | `/v1/sessions/{id}/messages?all=1` | `{session, head, messages:[Message]}`：当前分支（`all=1` 为整棵树）。Message = `{id, session, parent, role, content:[Block], agent, model, stop_reason, checkpoint, turn, seq_from, seq_to, origin, attachments, created}`；Block 类型：`text`、`thinking`、`tool_use {id, name, kind, status, input, paths}`、`tool_result {tool_use_id, content, is_error}`、`image {source:{type: attachment, hash}}`、`resource`、`context`（Paddock 在提示前附加的内容） |
| GET | `/v1/sessions/{id}/tree` · `/usage` | 会话及其下所有节点 / 用量 `{used, size, cost}` |
| POST | `/v1/sessions/{id}/fork` | `{message?（默认 head）, agent?, model?, mode?, prompt?, name?}` → `{session, branch, worktree, head}` |
| POST | `/v1/sessions/{id}/split` | 拆分（见下“拆分 API”）；旧写法 `{items:[...], agent?, model?, agents?:[{agent, model, name}]}` 仍可用，每项一条线 |
| POST | `/v1/sessions/{id}/handoff` | `{agent, model?, how: full/summary, note?}` → `{session, mode: load/history/summary}`；原会话停止并标记 `handed_off` |
| POST | `/v1/sessions/{id}/rewind` | `{message}` → `{head, restored, backup}`（用户消息：连同它一起撤销；助手消息：保留它） |
| POST | `/v1/sessions/{id}/attach` | `{parent}` → `{session, sessions, note}`：把已有的 agent（连同它下面的）挂到 parent 下；parent 无团队则成为新团队的 lead；不能挂到自己或自己的后代下；它领的整个团队随它移动，旧团队标记 `merged` |
| POST | `/v1/sessions/{id}/detach` | `{}` → `{session, sessions, note}`：离开团队，不再在任何 lead 之下；下面有 agent 时它领一个新团队 |
| GET | `/v1/deliverables?team=&session=` · `/v1/deliverables/{id}` | 交付物 `{id, team, session, path, url, title, kind: image/pdf/html/markdown/diff/url/file, published, latest, versions:[{n, hash, mime, size, source: auto/present/image/publish}]}` |
| GET | `/v1/deliverables/{id}/content?version=N` | 内容（HTML 带 `Content-Security-Policy: sandbox`） |
| POST | `/v1/bus/call` | 仅供 `paddock` MCP 服务器：`X-Paddock-Session` + `Authorization: Bearer <token>`，`{tool, arguments}` → MCP 工具结果 |

网关用到的模型：`PADDOCK_CHEAP_MODEL`（交接摘要）、`PADDOCK_ASK_MODEL`、`PADDOCK_VISION_MODEL`、`PADDOCK_IMAGE_MODEL`；不设时从网关的 `/v1/models` 按名字挑（便宜的选 haiku / mini / luna…，画图只选 Codex / OpenAI 账号）。

### 拆分 API（CONCEPTS.md §5.1，`internal/team/split.go`、`split_suggest.go`）

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/v1/sessions/{id}/split/suggest` | `{max?（2–5）, lang?, messages?, refresh?}` → `{session, head, lang, source: model/heuristic, model, cached, error, proposals:[{name, goal, kind, messages, files, decisions, questions, agent, model, device, why}]}`：便宜模型经网关读对话，严格 JSON 校验并重试，失败退回启发式；按已安装的 Agent、节点和网关额度推荐；按对话 head 缓存 |
| POST | `/v1/sessions/{id}/split/preview` | SplitRequest → `{session, from, packs:[ContextPack]}`：可编辑的上下文包，密钥已遮盖（`masked` 按类计数） |
| POST | `/v1/sessions/{id}/split` | SplitRequest `{packs?（预览后编辑过的）\| lines?:[{name, goal, messages, ranges, items, files, decisions, questions, agent, model, device, mode, prompt}] \| messages/ranges/files/name/goal（一条线的简写）, from?（从历史某条消息的检查点开始）, parent_mode: lead（默认，原对话成为这些线的主控）/plain}` → `{split, lines:[SplitLine], card}`；原对话里留一条 `split_out` 消息 |
| GET | `/v1/sessions/{id}/splits` | `[SplitLine {session, split, parent, name, goal, agent, model, device, parent_mode, from, base, branch, worktree, card, status: working/blocked/done/failed, summary, result, rejoined, created, live, turns, edge}]` |
| POST | `/v1/sessions/{id}/rejoin` | `{lines?（默认未合回的全部）, code: merge/none, conversation: summary/none, agent?, model?, note?}` → `{lines, merge:{session}, digest, source, message}` |

ContextPack = `{name, goal, excerpts:[{message, role, text}], items, decisions, files, diff, questions, agent, model, device, mode, prompt, masked}`。事件：`split_suggested`、`split`、`split_line_status`、`split_result`、`rejoin`；树里 `Node.edge = split`。客户端：`client.Live` 实现 `Splitter`（`app/client/live_split.go`），预览时记下 agentd 的包，人改过的字段（目标、摘录、决定、文件、未决问题）连同 agentd 生成的 diff / 遮盖一起交回。

### 对话记录 API（CONCEPTS.md §5.4，`internal/team/records.go`）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/v1/conversations?q=&project=&agent=&device=&model=&status=active/archived/deleted/all&state=&kind=agent/subagent/all&team=&imported=&since=&until=&cursor=&limit=` | `{conversations:[ConvRow], next}`；`q` 走 FTS5 trigram 全文搜索（消息、标题、名字），命中处给 `snippet` |
| GET | `/v1/conversations/{id}?all=1` | `{conversation, head, messages}` |
| POST | `/v1/conversations/{id}/detach` · `/move` · `/attach` | `{project}` / `{project}` / `{parent}`：拆成独立的树、换项目、挂到别的节点下；对话本身不变 |
| POST | `/v1/conversations/{id}/archive` · `/unarchive` · `/restore` | `{archived?, tree?（默认整棵子树）}`；归档的不上看板，仍可搜索 |
| POST | `/v1/conversations/{id}/continue` | 用某个 Agent 接着这段对话 |
| DELETE | `/v1/conversations/{id}?purge=1` | 删除（默认先进回收站，`purge_at` 后清除） |
| GET | `/v1/conversations/{id}/export?format=markdown/json/html&tree=1&mask=1&envelope=1` | 导出；`envelope=1` 回 `{name, mime, text}` |
| GET | `/v1/conversations/importable?source=&refresh=&limit=` | Agent 自己的本地历史（Claude Code、Codex、Gemini CLI、OpenCode…）：`[{id: "<source>:<id>", source, path, dir, title, size, updated, imported, changed}]` |
| POST | `/v1/conversations/import` · `/import/preview` | `{ids?, paths?, data?+name?, all?, sources?, source?, project?}` → ImportPlan `{dry_run, items:[{source, external_id, title, messages, action, session}], created, updated, skipped, problems}` |

客户端：`client.Live` 实现 `Conversations`（`app/client/live_convs.go`）；agentd 的会话索引不知道归档，看板从工作区里去掉归档的会话（最多 30 秒读一次，操作后立刻重读）。

CLI：`paddock team start --lead claude --lead-model haiku --worker codex "任务"`、`paddock team list | show | messages | watch <id>`。

---

## 10. M4 进度：多台机器（节点）

实现在 `internal/nodes`（Hub 端 + 节点端），agentd 只加了一个路由接口 `agentd.NodeRouter`。设计见 [DISTRIBUTED.md](../DISTRIBUTED.md)。

| 部分 | 状态 | 说明 |
|---|---|---|
| 设备登记 | ✅ | `$PADDOCK_HOME/nodes.json`：`name, kind（ssh / dial-in）, host 或证书指纹, added`；在线信息由节点上报：OS/架构、agentd 版本（二进制 SHA-256 前 12 位）、CPU 数、负载、在跑会话数、Agent 程序（agentd 注册表 + `internal/agentcfg` 检测的版本）、是否连得到 Hub |
| SSH 节点 | ✅ | `paddock node add ssh <host>`：读 `~/.ssh/config`（Host 通配与 `!` 排除、Include、HostName/User/Port/IdentityFile/ProxyJump，Match 块跳过）、ssh-agent 和私钥文件、`known_hosts` 校验（未知主机返回指纹，用户确认后写入 known_hosts；主机密钥变了直接拒绝）。首次连接用 `uname`（Windows 用 `%OS%`）判断平台，上传对应的 `paddock` 到 `~/.paddock-node/bin/paddock-<版本>`，以 `agentd --node --detach` 启动（Unix 为 setsid 新会话，Windows 为 DETACHED_PROCESS + 脱离作业对象；断开 SSH 不影响）。版本不同且没有会话在跑时自动升级，有会话时保留旧版并标记 outdated |
| agentd 二进制来源 | ✅ | 依次：`$PADDOCK_HOME/bin/paddock-<GOOS>-<GOARCH>[.exe]`（发布包）→ 平台相同用自身 → 从源码交叉编译（`PADDOCK_SRC` 或当前目录所在模块，`CGO_ENABLED=0`，缓存到 `bin/`） |
| 主动连入节点（NAT 后） | ✅ | Hub：`paddock agentd --nodes-listen :3537`，`paddock node invite`（= `node add dial-in`）生成一次性配对码（60 位，10 分钟）。节点：`paddock node join <hub> <code>`。TLS 1.3 双向证书（自签名 ed25519，按指纹固定）；配对时双方用 HMAC(配对码, 两端证书指纹) 互相证明知道配对码，中间人拿不到能通过的证明。之后节点（`paddock agentd` 发现 `node.json` 即以节点模式运行）一直保持连接，断线指数退避重连 |
| 一条连接、两个方向 | ✅ | 两种节点底下都是 SSH 连接：SSH 节点 Hub 是普通 ssh 客户端；连入节点在它打开的 TLS 连接上跑一个内置 SSH 服务端。Hub → 节点 API：direct-tcpip；节点 → Hub（"uplink"）：SSH 节点用反向转发（`tcpip-forward` 到节点回环的随机端口），连入节点用 `paddock-uplink` 通道 |
| 网关隧道 | ✅ | 节点 agentd 自己监听 `127.0.0.1:3535`（`--gateway-listen`，被占用时换端口），会话的网关地址就是它；每个连接经 uplink 送到 Hub：`/v1/bus/call` 交给 Hub 的团队总线，其余反向代理到 Hub 的网关（加 `X-Paddock-Node`）。凭证不出 Hub |
| 汇总视图 | ✅ | 节点会话在 Hub 的 agentd 里以 `<节点>_<id>` 出现（审批 id 同样带前缀，经隧道到网关的请求头 `X-Paddock-Session` 也是）：列表、Meta（`node`、节点断开时 `offline`）、SSE 事件、提示（按哈希引用的图片转成数据带过去）、取消 / 停止 / 恢复、审批、检查点列表 / diff / 恢复全部经 Hub。事件逐条复制进 Hub 的会话库（`sessions/<节点>_<id>/events.jsonl`，序号不变）并交给团队层导入，所以看板、消息树、交付物和本机会话一样 |
| 团队 | ✅ | 会话在节点上时，Hub 预先选好 id，把 `paddock` MCP 总线（经 uplink，令牌按带前缀的 id 计算）随建会话请求带给节点，节点上的 `paddock mcp-bus` 调回 Hub。`delegate(device=节点 \| auto, dir=该设备上的检出)`、建团队时 `lead.device / lead.dir`、`workers[].device` 都可以把 Agent 放到任意节点；不写 device 时，节点上的 Agent 派的活留在它自己的机器上。交付物文件、`share` 的附件、收件箱附件、`generate_image` 的输出都经节点 agentd 读写（限制在会话目录内） |
| 节点上的对话操作 | ✅ | Fork / 拆分 / 交接 / 回滚 / 合并对节点会话照样可用：检查点、worktree、新会话都经 agentd 的通用接口（`NodeRouter.API`）在会话所在的机器上完成；合并要求各分支在同一台机器上（合并 Agent 也在那台机器上跑），跨机器的需要先推送分支 |
| 检出映射与自动克隆 | ✅ | `checkouts` 表（存储迁移 2）：项目 × 设备 → 路径；会话一跑就记录（节点会话用节点名），也可手动登记。`delegate` / 建团队把 Agent 放到别的设备而不给 `dir` 时，用该设备上的检出；没有就在那台机器上 `git clone` 远程仓库（`POST /v1/checkouts`，非交互：`GIT_TERMINAL_PROMPT=0`、ssh BatchMode）并登记 |
| 终端 | ✅ | 节点会话的终端、终端模式切换经 Hub 代理（Hub 上的 WebSocket 接到节点 agentd 的 WebSocket）；远程设备经 `term` 流服务（见 DISTRIBUTED.md 10.4） |
| 断线 | ✅ | 节点和 Hub 断开时：会话照常跑，事件在节点的 `events.jsonl` 里，重连后 Hub 从最后一个序号补齐；Hub 显示节点离线、会话 `offline: true`，对它的操作返回"节点离线"；Agent 的模型请求在节点上**暂停等待**（默认最多 15 分钟）重连后继续。SSH 每 15 秒 keepalive |
| 托管模式 | 📝 | 文档化、未实现：节点断开期间临时下发一组受限 Key，让 Agent 直接请求厂商（见 DISTRIBUTED.md 第 3 节） |
| 测试 | ✅ | 进程内 SSH 测试服务端（`internal/nodes/sshtest`：exec、direct-tcpip、tcpip-forward）+ 进程内节点：未知主机 / 信任 / 主机密钥变更、ssh_config 解析、会话放到节点、Hub 上审批、网关和总线经隧道、交付物经 Hub 取回、断线（离线状态、节点缓存、模型请求暂停、重连补发）、`delegate(device=…)`、连入节点配对（错码、一次性、证书不符被拒）。端到端（`TestE2E`）：真实的 Hub `paddock agentd` 进程经 SSH 部署并启动第二个真实的 `paddock agentd --node`（独立 HOME / 端口），在上面跑假 ACP Agent、在 Hub 上审批、验证网关反向隧道和节点上真实的 `paddock mcp-bus`。`PADDOCK_DOCKER=1` 时再测 Linux 容器节点（交叉编译 + 上传 + 会话）。跨机器团队（`TestCrossMachineTeam`）：Docker 可用时 Hub 是真实的 `paddock agentd` 进程、节点是 Linux 容器（否则用进程内 SSH 节点）；本机主控用 `delegate(device=节点)` 把实验 Agent 放到服务器上、再派两个本机工作 Agent，服务器和本机互发消息（`send_message` / `wait_for_message`）、`list_teammates` 的 device、`share` / `report` / 交付物回到主控、节点上的审批在 Hub 上回答；回合中途和空闲时各断一次连接：看板显示离线、消息排队、重连后恰好送达一次；看板的机器和跨机器连线字段 |
| 待做 | ⬜ | 连入节点走 WebSocket（现在是 TCP 上的 TLS，穿不过只放行 HTTP 的代理）；跨机器合并（自动推送分支）；节点上的 Agent 一键安装；Windows 节点和 ConPTY 实测 |

### 节点 API（Hub 的 agentd，`127.0.0.1:3536`）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/v1/nodes` | `[Status]`，第一项是 Hub 自己（`kind: hub`）。Status = `{name, kind, host, fingerprint, added, status: online/connecting/offline, error, info: Info, outdated, last_seen, latency_ms}`（`latency_ms`：在线时经连接测得的往返时间，每 3 秒一次）；Info = `{hostname, os, arch, version, pid, cpus, load, mem_used（0–1，已用内存比例，未知为 0）, mem_total（字节）, sessions, gateway, agents:[{id, name, installed, version, acp}], uplink}` |
| POST | `/v1/nodes` | 加 SSH 节点 `{kind: "ssh", host, name?, trust?}` → Status。主机不在 known_hosts 时返回 409 `{error, host, fingerprint}`，确认后带 `trust: <fingerprint>` 重发 |
| POST | `/v1/nodes/invite` | `{name?}` → `{code, expires, fingerprint, listen}`（连入节点的一次性配对码） |
| GET | `/v1/nodes/{name}` | Status |
| DELETE | `/v1/nodes/{name}?stop=1` | 移除（`stop`：先让节点的 agentd 退出）；它的会话副本留在 Hub |
| POST | `/v1/nodes/{name}/reconnect` | 断开重连（SSH 节点必要时重新部署） |
| GET | `/v1/nodes/{name}/logs?lines=N` | 节点 `agentd.log` 末尾（文本） |

节点自己的 agentd（`paddock agentd --node`）多出 Hub 用的端点：`GET /v1/node/info`、`POST /v1/node/uplink {addr}`、`POST /v1/node/sessions/{id}/publish {kind, data}`、`GET|PUT /v1/node/sessions/{id}/file?path=`、`GET /v1/node/logs`、`POST /v1/node/shutdown`。它们和其余 API 一样只接受回环请求，Hub 经 SSH 通道访问。

### 看板上的机器（团队 API 里的跨机器字段）

看板读 `GET /v1/teams/{id}`（和 `GET /v1/teams` 的每一项）与 `GET /v1/teams/{id}/messages`，不用另外合并 `/v1/nodes`：

- 成员（`members[]`）：`device`（存储里的设备，Hub 为空或 `local`）、`machine`（规范化的机器名，Hub 为 `local`）、`offline`（所在机器断开时为 true：节点变灰、显示"离线，重连中"）。
- `machines:[Machine]`：Hub（总是第一项，`this: true`）和成员用到的每台机器。Machine = `{name, kind: hub/ssh/dial-in, hostname, os, arch, this, online, status: online/connecting/offline, error, last_seen, latency_ms, cpus, load, mem_used, mem_total, sessions（这台机器上所有在跑的会话）, agents（本团队在这台机器上的 Agent 数）}`。来自节点层（`team.Hub.SetMachines(nodes.Hub.Machines)`）；没有节点层时只根据成员的设备和 `offline` 给出最少的信息。
- 消息（连线）：`/v1/teams/{id}/messages` 的每项和团队事件 `message` 的数据在总线消息字段之外多 `from_device`、`to_device`（机器名；人和发给 `*` 的为空）、`cross_machine`（两端在不同机器上；发给 `*` 时只要有一个队友和发送方不在同一台机器上即为 true）。
- 断线时的消息：发给离线节点上 Agent 的消息留在 Hub 的收件箱里不被取走（空闲时不唤醒、等待中的调用已断开时不标记已读、唤醒失败时退回未读），节点重连后由回合结束或每 2 秒的清扫送达，恰好一次。

CLI：`paddock node add ssh <host> [--name N] [--trust FP] [--yes]`、`paddock node invite [名字]`、`paddock node join <hub[:3537]> <code> [--name N] [--detach]`、`paddock node list [--json]`、`paddock node status <名字>`、`paddock node remove <名字> [--stop]`、`paddock node logs <名字> [-n 200]`、`paddock node reconnect <名字>`；`paddock agentd [--nodes-listen ADDR] [--node --gateway-listen ADDR] [--detach]`。环境变量 `PADDOCK_NODE_PORT`（节点 API 端口，默认 3546）、`PADDOCK_NODE_GATEWAY_PORT`（默认 3535）。


---

## 11. 工作流引擎（`internal/workflow`）

CONCEPTS.md 2.2 的工作流表全部实现：每次启动工作流就在项目的森林里种一棵树（存储里的一个团队），引擎记录这次运行（run）和它的每一步（轮次 / 评审轮 / 阶段 / 事件）。agentd 只用了已有的扩展点：`Manager.AddRoutes` 加路由，团队层的 `CreateTeam` / `Fork` / `delegate` 长节点。引擎自己的状态在 `$PADDOCK_HOME/workflows.db`（独立的 SQLite，WAL，单连接，自带迁移，不动 `internal/store` 的迁移序号；运行按 id 指向存储里的团队和会话）。

| 部分 | 状态 | 说明 |
|---|---|---|
| 内置工作流 | ✅ | `single` / `lead_workers` / `versions` 直接交给团队模板（`team.CreateTeam`），主控 `report(done/failed)` 时运行结束（`single` 没有简报叫它汇报：它这一轮结束就结束，有 report 时取 report 的结论）；内置项的运行以目标命名，保存的模板以模板名命名；`loop`、`review`、`pipeline`、`watch` 见下。`GET /v1/workflows` 列出内置项和保存的模板 |
| 循环直到完成 `loop` | ✅ | 每轮一个子节点：第 1 轮是新树（单 Agent 团队），之后每轮从上一轮的最新检查点 Fork（文件 + 对话，`Parent` = 上一轮），新节点成为团队主控（它的汇报直接给人），上一轮的进程停掉。停止条件：`command`（shell 退出 0，在该轮的 worktree 里跑）、`tests`（同上，不给命令时按 go.mod / Cargo.toml / package.json / pyproject / Makefile 推断）、`judge`（经网关 `127.0.0.1:3535/v1/messages` 问裁判模型 DONE / CONTINUE，模型取 `stop.model` → `PADDOCK_JUDGE_MODEL` → 网关模型列表里挑）、`report`（Agent 自己 `report(status=done)`）。没满足时把原因（命令输出末尾 / 裁判理由）交给下一轮。默认最多 10 轮 |
| 实现 + 评审 `review` | ✅ | 作者节点是树根，一直是同一个会话；评审节点挂在作者下面、共用作者的 worktree（不另开），必须是另一个厂商的 Agent（`same_vendor` 才允许同一个）。作者写一轮 → 评审回复，最后一行 `VERDICT: APPROVE` / `VERDICT: CHANGES`（没有时看它的 report：done = 通过）→ 打回就把评审意见作为下一轮的提示交给作者。`max_rounds` 默认 5 |
| 流水线 `pipeline` | ✅ | 有序的阶段，每段自己的 Agent / 模型 / 模式和提示（每段都被告知所有阶段的顺序、只做自己这一段的部分）；下一段从上一段的检查点 Fork（文件 + 对话作为上下文，`{{previous}}` 是上一段的结果），即自动交接；某段 `report(failed)` 时整条失败。内置模板：规划 → 实现 → 测试 → 评审 |
| 盯守 `watch` | ✅ | 根节点是一个长期的盯守 Agent；引擎盯着来源，有事件就以根节点的身份 `delegate` 出一个帮手 Agent（自己的 worktree），等它这一轮结束再继续。来源：`pr`（GitHub PR：检查失败、有人 request changes → 帮手；合并 / 关闭 → 结束）、`ci`（某个 ref 的检查：失败 → 帮手；全部成功 → 结束）、`deploy`（定期在项目目录里跑一个命令：退出 0 或输出匹配 `until` → 结束；失败输出 → 帮手）。同一个事件只处理一次；间隔默认 60 秒（最少 30 秒，服从 GitHub 的 `X-Poll-Interval`），请求带 ETag，没变化时 304 不占额度 |
| 自定义模板 | ✅ | 任何类型的工作流都能存成模板（成员组合、各段 Agent、停止条件、上限……），CRUD；内置项不能覆盖。提示模板变量：`{{goal}}`、`{{iteration}}`、`{{round}}`、`{{previous}}`、`{{feedback}}`、`{{stage}}`、`{{event}}`、`{{event.<字段>}}`、`{{scheduled_for}}` 和启动时给的 `vars`（目标本身也可以用这些变量） |
| 上限与审批 | ✅ | `limits: {max_iterations, max_duration, max_cost}`：每步开始前检查轮数 / 花费 / 时长；时长到了还会取消当前这一轮。超出时运行变成 `waiting`，生成一张审批项（`type: workflow_limit`，写明哪个上限、用了多少），经 `AgentdSink`（`agentd.AddExternal`）进 agentd 的统一审批队列，和审批、提问卡片在一起：`GET /v1/approvals`、事件流、推送、手机端、批量回答（`select.type: workflow_limit`）都有；`tool_call.title` / `title` 是说明，`name` 是运行名，选项 `continue`（allow_once）/ `stop`（reject_once），回答经回调进引擎。规则和 bypass 永远不会自动回答它。`GET /v1/workflows/approvals` 只是这些条目的过滤视图（带 limit / used / max）。回答 `continue` 把该上限再加一份（或 `add_iterations` / `add_duration` / `add_cost`）并继续，`stop` 结束。花费是这次运行所有会话的用量（ACP `usage_update` 的 cost，存储里的 per-session usage）；网关只按账号 / 模型累计用量（没有按请求或按会话的记录），所以暂不从网关取 |
| 权限模式 | ✅ | 定义的 `mode`（`ask` 默认 / `edit` / `plan` / `bypass`）是这次运行每个 Agent 的权限模式，成员自己的 `mode` 优先；`auto_approve` 照旧。App 的“权限”选项：询问 → `ask`，自动编辑 → `edit`，全自动 → `auto_approve`。Agent 在等人回答时（它的模式不允许的编辑、命令，模式申请，提问），运行仍是 `running`，但 `GET /v1/workflows/runs[/{id}]` 和看板的每项带 `asking: [{id, session, type, kind, title, created}]`（这次运行的会话和团队里的待办，不含上限项）；App 把它显示为“等待审批：…”。定时和触发的运行同样如此：没人在时它们就停在这里，直到有人在审批队列里回答，所以无人值守的定义应选“全自动” |
| 暂停 / 继续 / 停止 | ✅ | 暂停：当前这一步做完后停（`now: true` 立即取消当前轮）；继续：从记录的步骤接着跑（等待中的轮按提示里的标记 `[Paddock workflow <run> · <步骤>]` 在事件流里找到它的结束）；停止：取消当前轮并停掉这次运行的所有会话。agentd 退出时正在跑的运行记为暂停，下次启动自动继续；中途被打断的那一轮会被提示"接着做"（团队类运行提示主控）。运行停止或失败时，正在做的那一步一起结束（`stopped` / `failed`）；定时、触发和盯守的运行结束时停掉它的所有会话，人启动的运行留下最后一个 Agent 供继续对话。时长上限项的 `used` / `max` 是秒 |
| 定时 | ✅ | cron 五段式（`*`、范围、步长、列表、月份 / 星期名，`@daily` 等，`CRON_TZ=` 前缀）+ 时区（IANA）。夏令时：固定钟点的任务在跳过的那一小时里，在跳过结束时跑一次；回拨时固定钟点只跑一次，小时为 `*` 的按真实时间每小时都跑。整个调度只有一个计时器，定在最早的下次运行；没有轮询。机器睡眠时单调时钟停走，所以计时器最长 15 分钟（`MaxTimer`）醒一次核对墙上时钟。错过的运行（睡眠、agentd 没开）：`missed: skip`（默认，跳过）/ `once`（补跑一次）/ `all`（每次都补，最多 5 次）。`overlap: skip`（默认）上一次还没结束就不启动新的。每次运行是一棵新树，团队设置里带 `workflow.schedule`，看板把它们归到这张定时卡片下 |
| 事件触发 | ✅ | `git`：fsnotify 盯住仓库公共 git 目录里该分支的松散 ref 所在目录和 `packed-refs`（任何 worktree 里的提交、收到的 push、fetch 下来的远程分支 `refs/remotes/...` 都能看到），去抖 300ms，事件带新旧提交和 `git log`；agentd 没开期间的新提交在启动时补发。`files`：fsnotify 递归（跳过 `.git`、`.paddock`、`node_modules`、`vendor`、隐藏目录；新目录自动加入；最多 4096 个目录），glob 过滤（`**` 跨目录），去抖默认 2 秒，一阵改动只触发一次。`github`：`pr_opened`、`ci_failed`，用户已有的登录（`GH_TOKEN` / `GITHUB_TOKEN` / `gh auth token`），因为 Hub 没有公网 webhook，只能低频轮询：默认 5 分钟、最少 1 分钟，ETag 条件请求（304 不计额度），出错指数退避到 30 分钟；第一次只记基线不触发。`webhook`：`POST /v1/hooks/{id}`，只接受回环（同 agentd 其他接口），需要触发器的 token（`Authorization: Bearer`、`X-Paddock-Token` 或 `?token=`）；以后经中继转发 GitHub webhook 就可以停掉轮询。所有触发器都有 `overlap`（默认 skip）和 `cooldown`。目标里没写 `{{event}}` 时，引擎在目标后面附上“这次运行由什么触发”和事件本身，让 Agent 知道改了哪些文件 / 哪些提交 / webhook 的内容 |
| 看板 | ✅ | 每棵工作流树的团队设置里有 `workflow: {run, kind, badges, schedule, trigger, iteration, status}`（`TeamStatus` 原样带出）；`badges` 是语义图标键的数组（不是字符）：`loop` 循环 / 评审循环，`schedule` 定时，`trigger` 触发，`watch` 盯守，客户端按自己的图标表映射。`GET /v1/workflows/board`：最近的运行（每步状态和结论）、定时卡片（下次运行时间、上次结果）、触发器、待审批、全局下次运行时间；`GET /v1/workflows/events` 实时推送 |
| 资源 | ✅ | 空闲时没有 goroutine 在转：调度一个计时器，git / 文件触发器阻塞在 fsnotify，GitHub 轮询和盯守用计时器睡眠；数据库只在状态变化时写；事件流在内存里只留最近 512 条 |
| 测试 | ✅ | 真 agentd + 团队层 + 假 ACP Agent（两个"厂商"）：循环按命令条件停、到上限 → 审批 → 继续、按 report 停、按裁判（假网关）停；评审循环收敛和封顶；流水线交接（每段换 Agent，文件一路带下去）；single / versions 模板。假运行时 + 假时钟：cron 下次运行（含纽约 / 伦敦夏令时两个方向）、单计时器、补跑 vs 跳过、重启后补跑、花费 / 时长上限、暂停 / 继续 / 重启续跑、fsnotify 文件触发去抖、git 触发（含另一个 worktree 的提交）、webhook token、GitHub 触发（ETag / 304）、PR 盯守到合并。调度、上限、触发器、盯守和带真实 Agent 的流水线测试都检查全部停止后 goroutine 回到基线；`go test -race -count=3` |
| 待做 | ⬜ | 网关按会话的花费（网关需要先记按会话的用量）；GitHub webhook 经中继推送（替代轮询）；盯守帮手并行处理多个事件；post-receive / post-commit 钩子安装器（现在只用 fsnotify）；App 端的工作流页面 |

### 工作流 API（同一个 agentd，`127.0.0.1:3536`）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET / POST | `/v1/workflows` | 内置 + 保存的工作流 / 保存模板（Definition） |
| GET / PUT / DELETE | `/v1/workflows/{id}` | 一个工作流 / 改模板 / 删模板 |
| POST | `/v1/workflows/{id}/start` · `/v1/workflows/start` | StartRequest `{workflow, definition（覆盖设置）, project, dir, goal, title, vars, limits}` → Run |
| GET | `/v1/workflows/runs?workflow=&schedule=&trigger=&status=&team=&project=&limit=` | 运行历史（新的在前） |
| GET | `/v1/workflows/runs/{id}` | Run `{id, workflow, kind, name, badges, project, dir, goal, status: running/paused/waiting/done/failed/stopped, reason, team, root, schedule, trigger, event, limits, iteration, steps:[{n, kind: iteration/author/review/stage/event/lead, name, session, agent, model, status, verdict, summary, cost, started, ended}], cost, elapsed, approval}` |
| POST | `/v1/workflows/runs/{id}/pause` · `/resume` · `/stop` | `pause {now?}` |
| GET | `/v1/workflows/approvals` | 待审批的上限项（`/v1/approvals` 里 `workflow_limit` 的过滤视图，也可在那里回答）`{id, type: workflow_limit, run, run_name, kind, team, project, limit, used, max, message, options}` |
| POST | `/v1/workflows/approvals/{id}/answer` | `{decision: continue/stop, add_iterations?, add_duration?, add_cost?}` → Run |
| GET | `/v1/workflows/board` | `{runs:[{run, team, kind, badges, name, status, iteration, limit, cost, steps, schedule, trigger, approval}], schedules, triggers, approvals, next_run}` |
| GET | `/v1/workflows/events?since=N` | SSE：`{seq, time, kind, data}`；kind：`run`、`step`、`approval`、`resolved`、`schedule`、`trigger`、`workflow`、`deleted` |
| GET / POST | `/v1/schedules` | Schedule `{id, name, workflow, definition, project, dir, goal, vars, limits, cron, tz, missed: skip/once/all, overlap, paused, next_run, last_run, last_run_id, runs, skipped}` |
| GET / PUT / DELETE | `/v1/schedules/{id}` | |
| POST | `/v1/schedules/{id}/run` · `/pause` · `/resume` | 立即运行（不改时间表）/ 停用 / 启用 |
| GET / POST | `/v1/triggers` | Trigger `{id, name, kind: git/github/files/webhook, workflow, definition, project, dir, goal, vars, limits, branch, repo, events, interval, watch, patterns, debounce, token, overlap, cooldown, paused, last_fired, last_run_id, fired, last_error}` |
| GET / PUT / DELETE | `/v1/triggers/{id}` | |
| POST | `/v1/triggers/{id}/fire` · `/pause` · `/resume` | 手动触发（body 是事件）/ 停用 / 启用 |
| POST | `/v1/hooks/{id}` | Webhook：token 见上；body（JSON 或文本）和 `X-GitHub-Event` 等头放进事件 |

CLI：`paddock workflow list | start [--agent A --model M --reviewer B[:M] --until tests|command|judge|report --cmd C --stage name=agent[:model]=prompt --max-iterations N --max-cost USD --max-time 2h --project P --dir D --yes] WORKFLOW "目标" | runs | show RUN | stop|pause|resume RUN | continue|end APPROVAL`；`paddock schedule add --cron "0 9 * * 1-5" [--tz Zone] [--missed skip|once|all] WORKFLOW "目标" | list | rm ID | run ID`；`paddock trigger add --kind git|github|files|webhook [--branch B --repo o/r --events pr_opened,ci_failed --patterns 'src/**/*.go' --debounce 2s --interval 5m] WORKFLOW "目标" | list | rm ID`。
