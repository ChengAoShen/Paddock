# 代码

两个 Go 模块：根目录的 `paddock`（服务、`cmd/paddock`、`internal/*`），和 `app/` 里的 `paddock/app`（基于 MyGo 的桌面和手机 App）。中继是 `relay/` 里的 Cloudflare Worker；官网和下载镜像在 `deploy/` 和 `site/`。

## 五层

每一层可以用它前面的层，不能用后面的。

| # | 层 | 包 |
|---|---|---|
| 1 | 模型和厂商 | `internal/modelinfo`、`providers`、`pool`、`gateway`、`claudebridge`、`codexcat`、`poollend`（局域网借额度）、`signin`（登录）、`signinimport`（搬登录）、`llm`（团队层自己经网关调模型：摘要、看图、生图） |
| 2 | Agent 程序的适配 | `internal/agentcfg`、`acp`、`native/*`、`agentd`（启动、接入）、`mcpbus`、`library`、`browser`、`profile` |
| 3 | Paddock 自己的功能 | `internal/team`（团队的核心，和它下面的几个部分，见下）、`checkout`（项目在各设备上的位置、工作目录的一生、自动清理和存储上限）、`workflow`（规则）、`planner`（按截止时间排期的事件）、`store`（`paddock.db`：概念模型、对话树、总线；大的消息压缩存放，见 `pack.go`）、`convimport`（导入其他程序的对话历史） |
| 4 | App 的数据层 | `app/client` |
| 5 | 界面 | `app/nui/**`、`app/*.go` |

- 界面只通过 `app/client` 读数据。示例工作区（开发时的 `dev.sh sample`、官网演示、截图测试、手机的「先看看」）在 `app/client/sample`：它像一个 Hub 一样实现同样的接口（`sample.New`、`sample.NewEmpty`、`sample.NewSoak`），不编进 `app/client` 本身。App 外壳（`app/*.go`）还直接引用一些 `internal/*` 包（日志、配对、配置、临时文件、更新等，见下），那是外壳自己的事，页面不这样做。
- 某个程序的格式只出现在它自己的适配代码里。
- 模型资料只放一处：`internal/modelinfo`，它不引用任何程序，也不引用网关。

这几层下面还有不涉及任何功能的支撑包（只用别的支撑包）：`config`、`netproxy`（代理）、`translate`（三种请求格式）、`pricing`、`masking`、`worktree`、`websearch`（web_search 和 web_fetch 的搜索和网页正文）、`checkcmd`、`shellenv`、`subagent`、`agents`（Agent 的统一模型和状态推导，Hub 和 App 都用，不引用任何 paddock 包）、`convfold`（把会话的 agentd 事件整理成对话：条目、计划、改过的文件、排队的消息等；Hub 整理好经 `/v1/sessions/{id}/items` 发给 App，只有旧 Hub 才由 App 自己整理）、`applog`（磁盘日志）、`claudeauth`（读 Claude 的登录：哪个账号、哪个目录、有哪些模型、套餐用量；谁都可以用）、`claudetui`（在伪终端里驱动 Claude Code 的交互模式：终端、进入提示符、粘贴消息、省额度失败后的退避；网关的 Claude 桥和直连的 Claude Code 驱动都用它）、`tempfiles`（临时文件清理）、`memtrim`（进程安静时把空闲的堆还给系统）、`changed`（“数据变了”的通知：写的一方通知，等着的循环醒来再看一次，不用定时轮询本进程自己产生的数据）、`proc`（子进程）、`relver`（版本比较）、`permmode`（权限模式名的唯一一张表）、`approvalrule`（审批规则这份数据：`agentd` 匹配，`store` 保存）、`hubtext`（Hub 写进对话和团队消息、App 再读回来的那些话：目标说明、汇报开头、分支行，只有一份），以及设备连接（`mux`、`secure`、`relay`（也有 `remote.json` 的设置）、`pairing`，以及压缩和发差异用的 `zdelta`）。

### 团队层（`internal/team`）

核心是 `internal/team`：团队和成员、位置（`seats.go`，记录在 `internal/store/seats.go`，交接后经 `Hub.Current` 找到现在的对话）、总线工具（消息、派活、汇报）、交接、分叉、回退、合并（只有 `merge.go` 的 `mergeInto` 一个函数）、快照、「需要你」、汇报、跨团队、计划事件、导入导出、成果。别的功能是它的「部分」（`team.Part`），各在自己的包里，核心不引用它们，只留几个小接口给它们接上（`parts.go`：`HandleRoutes`、`HandleCalls`、`OnStart`、`OnClose`、`OnStatus`、`OnReport`、`OnForget`、`HandleArchive`，和顾问用的 `Advising`）：

| 包 | 做什么 |
|---|---|
| `internal/team/secretary` | 秘书 Bot：设置、它自己的工具、目标、提议队列、中控、定时简报 |
| `internal/team/advisor` | 顾问（咨询、完成前的审查关）和审查（谁来审、审查卡片、退回）；它们在团队设置里存的样子和发给 Agent 的说明留在核心（`advising.go`） |
| `internal/team/split` | 拆分一段对话：建议、预览、开出几条线、合回 |
| `internal/checkout` | 项目在各设备上的位置（`GET /v1/checkouts`）、一个项目的工作目录和准备命令、归档 / 删除 / 固定、自动清理的规则和存储上限、定时整理（也把停了一小时以上的会话记录压缩成 `events.jsonl.zst`）。在某台设备上克隆项目（`POST /v1/checkouts`）仍由那台设备的 agentd 回答，因为没有团队层的节点也要能回答 |
| `internal/team/parts` | 列出全部部分；`localhost` 组装 Hub 时用它 |
| `internal/team/teamtest` | 团队层和各部分共用的测试台：假的 Agent、假的网关、API 的帮助函数 |

部分之间也不互相引用；秘书要审查时走核心的 `Hub.Review`。网页搜索和网页正文在 `internal/websearch`，经网关调模型（摘要、看图、生图）在 `internal/llm`。agentd 对秘书和顾问只知道 `grants.go` 里它们那一行（能做什么、谁来回答、Agent 看到的称呼）。

最上面是运行和组装这些层的服务，可以用所有层：`remote`（设备 API）、`hubserve`（设备用的 Hub）、`nodes`、`selfupdate`、`poollend/link`（把局域网借额度接到网关，网关只认它的接口），以及 `localhost`：把它们组装成一个 Hub 的唯一一处（桌面 App、`paddock hub start`（和它的老名字 `gateway`、`agentd`、`hub`）都调 `localhost.Start`，只是起的部分不同）。`cmd/paddock` 是覆盖全部的命令行。

## 每个程序的代码在哪

- **目录和接入**：`internal/agentcfg` 里一个程序一个文件，以它的 id 命名（`claude.go`、`codex.go`、`kimi.go`、`opencode.go`……）：怎么找到和安装它、配置在哪、怎么说 ACP、怎么把它的配置指向网关、只告诉它的那些话、它的能力记录（`Can`），以及 agentd 怎么把它当对话跑（启动命令、权限模式对照 `Modes`、终端界面 `TUI`、自带驱动 `Native`（有它就只经它跑）、启动环境；类型在 `launch.go`）。`catalog.go` 放类型和列表，`wirings.go` 放接入的总表和共用部分。`version.go` 放版本比较和各程序的最低版本检查（`Agent.Min`，开对话前由 `agentd` 调用，见 AGENTS.md）。程序清单只有这一份：`agentd.Builtins` 是从它读出来的，agentd 自己不再列程序。见 [AGENTS.md](AGENTS.md)。
- **Paddock 自己的驱动**（对外是 ACP）：`internal/native/claude`（Claude Code：订阅账号默认「省额度」，在伪终端里跑它真正的交互模式，审批经 hooks 回到 Paddock，`tui.go`；「兼容」跑 `-p` stream-json；`caps.go` 按版本决定用哪些新参数，`catchup.go` 补上 Paddock 关着时跑完的内容；选哪种、退回和退避在 `runmode.go`；量两种的用量用 `tools/measure/claude-modes.sh`）和 `internal/native/codex`（Codex 的 app-server）。这两个程序的对话只经它们跑，没有适配器（原因见 [AGENTS.md](AGENTS.md)）。
- **Codex 的模型目录**：`internal/codexcat`。**Claude 订阅**：`internal/claudebridge`（把 Claude Code 当成模型来源，只给经网关的请求用，只有 `gateway` 和 `providers` 能引用它，`layers_test.go` 检查）和 `internal/providers/claude*.go`。读 Claude 的登录在 `internal/claudeauth`。
- **厂商**：`internal/providers` 里一个订阅厂商一个文件（`claude.go`、`codex.go`、`copilot.go`、`google.go`、`grok.go`），API Key 的预设在 `presets.go`。

## 已知还没分开的地方

- **网关里针对某个程序的代码**（`internal/gateway`）：Claude 登录的直通（`passthrough.go`）和运行模式状态（`claude_mode.go`）；Codex 的网页搜索路由（`search.go`）和它"额度用完"的报错写法（`allowance.go`：`usage_limit_reached`、`x-codex-promo-message`）；Gemini CLI 的接口（`gemini.go`）；各 Agent 自己的会话请求头（`request.go`），以及难度打分要跳过的杂务提示和附加内容（`difficulty.go`）。
- **agentcfg 里点名程序的共用表**：`settings.go`（`TakesPoolModels` 和各程序的设置）、`route.go`（Claude Code 或 Codex 的对话怎么固定走额度池或走它自己的登录）、`wirings.go`。
- **Agent 拿到的 `paddock` 工具**：工具定义和两套工具在 `internal/mcpbus/tools.go`（`ToolsOf`、给一人对话用的 `team`），浏览器的 `browser` 在 `browser.go`；用哪套由 `internal/team/toolset.go` 定，一个对话定下就不变（agentd 的 `Meta.Bus`），保住模型的提示缓存。大小由 `mcpbus` 的 `TestToolBudget` 量。
- **界面里按程序分的表**：`app/nui/newmenu/member.go`（各程序的推理强度）；`mcpbus.OwnWeb`（哪些程序自己搜网页）。
- **页面级的全局变量**，跨帧保存状态，而不是放在页面或 App 上：随 0.0.15–0.0.17 界面整理逐步收进页面 `State` 结构体。
- **`internal/` 与 `app/nui` 分层守卫**：`app/nui/layers_test.go` 锁死界面层不直接引用 `paddock/internal/*`；`internal/layers_test.go` 给 `internal/` 下每个包（含子包）定一层（`layerOf`，新包不写就失败），并检查直接和间接的引用：没有包经任何一条路引用到更高的层。`app/*.go` 负责在本机托管 Hub，引用服务包是有意的。

## 一个词一个意思

代码里同一个词只指一样东西。路由、JSON 字段、KV 键、配置键和数据库表都保留原来的名字，只改了 Go 里的名字。

- **规则**：审批规则（「总是允许」）是 `approvalrule.Rule`，agentd、store 和 App 里叫 `ApprovalRule`（`/v1/rules`、表 `approval_rules`）。自动规则是 `workflow.AutoRule`，秘书拿到的是 `secretary.AutoRules`。完成后审查是 `team.ReviewRule`。工作目录的自动清理叫清理条件：`team.CleanupConditions`（JSON 里仍是 `"rules"`）。从关系图启动的 Agent 上人设的东西是 `seatSettings`，存在它的位置上。
- **share**：借出额度池给局域网里的别的机器是 `internal/poollend`（路由仍是 `/paddock/share`）。把别的机器上的登录搬进 Hub 的额度池是 `internal/signinimport`。成果的公开链接是发布：`team.Publish`、`Publication`（路由仍是 `/v1/deliverables/{id}/share`）。队友之间传文件的 MCP 工具仍叫 `share`。界面上借额度说「共享」，链接和传文件说「分享」。
- **events**：按期交付的日程是 `store.Deadline`（表仍叫 `events`，路由仍是 `/v1/events`）。agentd 的 `events.jsonl` 和团队总线的 `team_events` 不变。
- **native**：只指 Paddock 自己的驱动（`internal/native`，`agentcfg.Agent.Native`）。直连时用程序自己的模式是 `ModeMap.OwnModes`；程序本身就说 ACP 是 `ACPBuiltin`。
- **seat**：只指团队里的位置（`store.Seat`）。网关里一个目标的一个账号是 slot（`GroupSlot`、`TrySlot`；JSON 仍是 `"seats"`）。

## 测试

    go vet ./... && go test -short ./...                  # 服务
    cd app && go vet ./... && go test -short ./...         # App

### CI 什么时候跑什么

- **每次推送到 main 和每个 PR**（`.github/workflows/ci.yml` 的 `test`，macOS）：上面这两行。
- **每晚和在 Actions 页手动**（`nightly`，Linux）：根目录的完整测试（不带 `-short`，有 Docker 时多机测试在 Alpine 容器里跑一个节点）；服务包的竞态检测 `go test -race ./internal/... ./cmd/...`（不含 `app/nui`：它的测试器在同步模式下有一个不是产品问题的竞态）；官网演示的 wasm 构建；中继的测试。App 的布局测试不在 Linux 上跑（字体不同）。失败不挡推送，第二天看。
- **打标签发布**（`release.yml`）：第一个任务 `ci` 查这次提交在 main 上推送触发的最近一次 CI；还在跑就等（最多半小时），通过了才往下构建，否则报 "CI for <提交> is <状态>" 并停下。所以先把提交推到 main、等 CI 绿了（或者和标签一起推），再打标签。

在本机跑一样的：

    go test ./...                                   # 夜间的完整测试，要几分钟
    go test -race ./internal/... ./cmd/...          # 竞态检测
    cd app && GOOS=js GOARCH=wasm go build ./cmd/paddock-web
    cd relay && npm ci && npm test

Linux 上的结果用 Docker 看：把源码挂进 `golang` 镜像（版本和 `go.mod` 一致）里跑同样的命令；要跑多机测试，再挂上 `/var/run/docker.sock`、用 `--network host`，并让 `TMPDIR` 在容器内外是同一个路径（测试会把临时目录挂进节点容器）。

App 的测试在 MyGo 的测试器里用示例数据驱动真实页面。**截图测试**输出 PNG 供人看：

    cd app && NUI_SHOTS=<目录> go test ./nui -run TestPageShots   # 桌面每一页：中文 1440 和 1000 宽，英文 1440 宽
    NUI_SHOTS_ONLY=<页面> …                                       # 只拍一页

其他截图测试用同一个变量（`TestTreeShots`、`TestConvOrgShots`，以及 `app/nui/pages/*` 下各页的），没设置时跳过。布局测试按 macOS 的字体写。

## 内存

目标：日常使用时 Paddock 自己（桌面 App 加它托管的 Hub，同一个进程）的物理占用（`vmmap --summary` 的 Physical footprint）在 100 MB 以内，峰值也不能冲高。Agent 程序自己的进程不算。

**下限**（2026-12，Apple M 系列，macOS 27）：空的 Go 程序 2.6 MB；打开 modernc sqlite 3.9 MB，查一次 2000 行 12 MB；只有一个窗口的 MyGo 程序 28 MB（峰值 65 MB，是 Metal 和 AppKit 启动）。所以 App 做不到 10–30 MB；单独的 Hub 可以。

**怎么量**

- 物理占用：`vmmap --summary <pid> | grep "Physical footprint"`（含峰值）。RSS 会把已经还给系统的页也算进去，不准。
- Go 堆：daemon（`paddock hub`、`agentd`、`gateway`）和 App 都认 `PADDOCK_PPROF=<端口>`，只在 127.0.0.1 上开 pprof：`go tool pprof http://127.0.0.1:<端口>/debug/pprof/heap`；`curl '…/debug/pprof/heap?debug=1' | tail -30` 是 `runtime.MemStats`。
- 整个 Hub：`PADDOCK_HOME=<开发目录> paddock hub --all --agentd 127.0.0.1:<N+1> --listen 127.0.0.1:<N+2> --nodes-listen off --relay off --no-mdns`，`gateway.json` 里写 `127.0.0.1:<N>`。真实数据可以从正在用的 Hub 只读复制：`sqlite3 -readonly … ".backup <开发目录>/paddock.db"` 加 `sessions/`，不要复制 `hub.json`、`devices.json`、账号。
- 两个预算测试，超了就失败：`internal/localhost` 的 `TestLoadedHubMemoryBudget`（62 个对话、两个各 40 MB 日志的 Hub：启动时和打开长对话时活堆峰值各不超过 16 MB，之后不超过 8 MB）；`app/nui/pages/session` 的 `TestAppHeapBudget`（示例数据加长对话：一个 16 MB，19 个 32 MB）。`HEAP_TEST=1` 还有逐个对话的测量（`TestHeapPerConversation`、convfold 的 `TestConversationHeap`）。

**规则**

- 会话日志一行一行读（`agentd.Store.EachEvent`、`EachEventOf`、`TailSeq`，团队层 `Hub.EachLog`），不整个读进内存。0.0.21 启动时把每个日志整个读一遍（真实数据峰值约 390 MB），App 打开长对话时 Hub 也把整个日志放在内存里。
- 每个缓存都要有上限：`nui.Load` 的缓存 384 个键（30 秒内显示过的不删）；对话页的状态，最近 4 个以外的不显示 5 秒就放掉绘制缓存；解码的图片桌面 32 MB、手机 16 MB；图片按显示大小解码，key 里带版本时用 `nui.KeepPrefix`，工作区变化不重新下载解码。
- 对话的整理：App 最多留 3 个不在跟随的对话，2 分钟没人看就停止跟随。一个已经停下的对话，流结束后 App 等的时间从 2 秒翻倍到 1 分钟，工作区里这个会话有变化（`Updated`）就马上再问（`kickConvs`）。Hub 收到 `since` 正好是日志末尾、会话又没在跑的请求，不整理日志，直接结束（`caughtUp`）；以前开着一个停下的长对话，Hub 每 2 秒把整个日志整理一遍（约 1/3 个核，每秒 200 MB 分配）。工具调用的 diff 最多留 64 KB（整行）；`Differ` 只记哈希，不再存一份 JSON。
- sqlite 每个连接的页缓存 1 MB（`store.Pragmas`）。
- GC：桌面和 daemon 用 GOGC=50，软上限 1 GB 只是兜底；`internal/memtrim` 在一阵工作过后、进程安静时（每秒分配不到 1 MB）把空闲的堆还给系统。降低 GOGC 或者把软上限压到 24 MB 量下来没有用（差别在测量误差内）。

## 开发环境

开发用的机器可能同时是某人正在用的 Hub：装好的 Paddock，数据在 `~/.paddock`（0.0.8 以前在 `~/.config/paddock`，第一次启动时搬过去，旧路径留一个链接），端口 3535（网关）、3536（agentd）、3537（设备）、3538（节点拨入）。开发绝不碰它们：

- **每次开发运行都有自己的 `PADDOCK_HOME` 和自己的端口。** 不带 `PADDOCK_HOME` 运行编译出来的 `paddock`，会在装好的 App 的数据和端口上起一个网关：绝不要这样做。
- **测试也一样。** 不设 `PADDOCK_HOME`、`HOME` 又不在临时目录下的测试一解析数据目录就 panic（`internal/config`）；用到数据目录的测试包在 `TestMain` 里调 `hometest.Run(m)`（`internal/config/hometest`），给整个测试进程一个临时的 `PADDOCK_HOME`。
- 一个不在 git 里的开发脚本（`release/scripts/dev.sh`）编译一份代码，在它自己的数据目录和三个端口上起网关和 agentd（默认 `~/.config/paddock-dev`、4535–4537；第二份或某个 worktree 用 `PADDOCK_DEV_HOME`、`PADDOCK_DEV_PORT`、`PADDOCK_DEV_ROOT`），拒绝使用装好的 App 的数据目录（`~/.paddock` 和 `~/.config/paddock`）；再在这些服务上起桌面 App（`PADDOCK_AGENTD` 让 App 不自己起服务），或者用示例数据起。
- 开发网关能看到和装好的那个一样的 Agent 登录（它们在 `~/.codex`、钥匙串……里）：真跑一次就花真额度。优先用测试和假的上游。
- 对正在用的 Hub，只能为排查做只读的 `GET`。
