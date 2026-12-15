# 代码结构（定稿，2026-12-12）

界面以 `docs/SPEC-界面.md` 和原型 `design/prototype-v4/` 为准；本文说代码怎么组织、按什么顺序改。
原则：**界面重写，后端按新结构逐块替换**。每一步测试全过、行为不变；被替换的旧代码在同一个提交里删掉，最后不留适配层。

## 一、现状（2026-12-12 盘点）

- "一个 Agent"有很多种表示：`agentd.Meta/Session`（活进程）、`store.Session`（持久化，带 `Kind`）、`team.MemberState`、`team.Node`、`team.Teammate`、`team.OverviewAgent`、`team.SideThread`、`AdvisorStatus`、`SecretaryState`、`workflow.Step/Node`，到了 App 又合成 `client.Agent`。
- **状态被算了大约 23 次**：服务端约 12 处（`setStatus`、`ingest`、`liveStatus`、`Hub.node`、`TeamStatus.State`、`Attention`、秘书/顾问/旁支各抄一份、子 Agent 的 `settledStatus`……），App 端约 11 处（`mapStatus`、`mapSubStatus`、`teamTaskStatus`、`outageStatus`、`Summarize`、`stateOf`、看板列再覆盖一次、总览和托盘各数一遍……）。"waiting"有两种意思：agentd 的"等审批"和团队里的"需要你"。
- 侧栏树、看板、总览都来自同一个 `Live.Workspace` 快照，但各自重新推导，所以数字对不上。
- "Node"一词有三个意思（`team.Node`、`workflow.Node`、设备节点）。`workflow.Member` 与 `team.MemberSpec` 重复。
- 依赖方向本身是对的：`workflow → team → store → agentd`，`app/client` 主要走 HTTP，但并不只走 HTTP：它还直接引用 17 个内部包（`agents`、`subagent`、`permmode` 等纯函数和类型包，也有 `team`、`workflow`、`agentcfg`、`providers`、`gateway`、`claudebridge`、`pairing`、`signinimport` 等；App 外壳 `app/*.go` 另外引用 `agentd`、`nodes`、`hubserve`、`remote`、`relay`、`signin`、`tempfiles` 等，用来在本机跑 Hub）。目标是页面只用 `app/client`，`app/client` 逐步收窄到类型包。

## 二、目标模型：项目 → 任务 → Agent

新包 **`internal/agents`**：纯类型和纯函数，不引用任何 `paddock/internal/*`（和 `internal/subagent` 一样），所以服务端和 App 用的是同一份代码。

```go
type Role string   // lead, worker, reviewer, helper(程序自己开的子 Agent), resident(长期: advisor/secretary), side, history
type Life string   // task(随任务结束), resident(长期存在)
type State string  // starting, running, needs_you, idle, done, error, stopped

type Agent struct {
    ID, Task, Project, Parent string // Parent: 谁开的它
    Role    Role
    Life    Life
    Name, Program, Model, Device string
    Dir, Worktree, Branch        string
    State   State
    Waiting int    // 等你处理的条数（审批、提问、验收）
    Doing   string // 一句话：在做什么
    Since   time.Time
}
type Task struct{ ID, Project, Title string; Lead string; State State; Step, Of int; Since time.Time }
type Project struct{ ID, Name, Repo string }

// 唯一的状态推导：所有页面、计数、托盘、秘书工具都调用它。
func StateOf(in Signals) State
func TaskState(members []Agent, accepted bool, done bool) State
```

- `Signals` 收集现在散在各处的输入：agentd 的进程状态、Outage、待审批数、`ReportStatus`、子 Agent 的工具调用结果、是否已交接。`StateOf` 的单元测试把现在 23 处的行为逐条写成用例，先保证结果一致，再删旧代码。
- `agentd` 和 `store` 不改名不搬家：`agentd` 管活进程，`store` 管持久化。它们是 `agents` 模型的**来源**，不再是页面直接读的东西。
- **Hub 侧只建一次快照**：`team/snapshot.go` 从 agentd + store 组装 `[]agents.Project / Task / Agent`，`GET /v1/snapshot` 返回它。`TeamStatus`、`TeamTree`、`Attention` 改为在快照上做的视图，然后删掉各自的状态推导。
- **App 侧不再推导**：`client.Live` 读快照；`mapStatus`、`mapSubStatus`、`teamTaskStatus`、`outageStatus`、`Summarize` 里的状态部分、`stateOf`、看板列的覆盖、各计数点的 `Status ==` 判断，全部换成 `agents` 的字段或函数。旧 Hub 没有 `/v1/snapshot` 时，用同一个 `agents` 包在 App 里组装一次（只有这一处兼容）。
- 名字统一：`team.Node` → `agents` 树视图；`workflow.Node` → `workflow.Seat`；`workflow.Member` 合并进 `team.MemberSpec`。`team.Teammate`、`OverviewAgent`、`SideThread.Status`、`AdvisorStatus.Status`、`SecretaryState.Status` 直接用 `agents.Agent`。

依赖层（`internal/layers_test.go` 加上）：`agents` 是不涉及功能的支撑包，谁都能用，它不能用任何人。

## 三、界面结构

```
app/nui/
  kit/            共用控件：Card, CardHead, Row, Pill, Chip, QuotaBar, Avatar(程序 logo / 秘书 Bot),
                  Empty, Segmented, Popover, Drawer, Sheet；面（surface.go）：Well, Field, Frost,
                  DialogPanel, Fill——页面里有自己底色和圆角的元素都经过它们
  kit/approvals/  审批卡片和审批队列：看板右栏、对话、总览、汇报页共用（0.0.22 从 pages/board 搬来）
  deliverview/    交付物的查看器、菜单、改名、分享、批注：交付物页和对话的侧栏共用（不是页面）
  kit/grid/       总览网格的纯计算：Arrange(快照, id, x, y, w, h)、Compact、FirstFree；不画任何东西
  pages/home      总览：只负责网格、编辑模式、组件库；不画业务内容
  pages/plan      计划（日历 | 规则）。合并旧 pages/rules + pages/schedule，旧包删除
  pages/quotas    额度
  pages/routing   路由（请求去向、分组抽屉、最近的请求）
  pages/board     团队看板：只换外观、去掉 Bot 标签页
  pages/session   对话：输入框固定底部、状态只显示一次、⋯ 菜单贴按钮
  pages/<其他>    agents(Agent 程序)、devices、library(扩展)、deliverables、settings：只换成 kit
```

- 每个页面包导出 `Widgets() []nui.WidgetKind`：`Kind`、名字、图标、`Sizes`、`Draw(c, w, h)`、点组件去哪。总览从注册表拿。
- 页面之间不互相 import，跳转只走 `App.Go`。
- **守卫测试**（`app/nui/kit_guard_test.go`）：
  1. `pages/**` 里同一个元素上同时出现 `.Background(` 和 `.Radius(` 就报错（卡片只能用 `kit.Card`）；
  2. `pages/A` import `pages/B` 就报错（0.0.22 起白名单为空：几个页面共用的东西放进 `kit/…`、`deliverview`、`newmenu`、`quotaview` 这类非页面包）；
  3. 原地展开：页面里出现"一个布尔开关决定是否在列表中间插入详情"的写法时，代码审查按 SPEC 0.3 退回（测试做不到的部分靠审查）。
- 总览布局存到 `Settings.Overview{Desk, Phone []Placement}`；旧的 `HomeGrid` 只在读取时转换一次。

## 四、顺序（每一步一份任务书、一次合并、原型与真实截图对照）

| # | 内容 | 依赖 |
|---|---|---|
| U1 | `kit` 全套 + 守卫测试；所有"展开后挤动布局"改成 Popover/Drawer（额度页第一个）；⋯ 菜单贴按钮 | — |
| B1 | `internal/agents`：类型、`StateOf`、`TaskState`，用例覆盖现在 23 处行为；层测试 | — |
| U2 | 外壳与侧栏：工作/资源两组、秘书 Bot 固定一行（黑白 Paddock 标志）、去掉"更多"和 Hub 行、设备红点 | U1 |
| U3 | `kit/grid` + 总览重写：6/2 列网格、编辑模式、组件库、各页 `Widgets()` | U1 |
| U4 | `pages/plan`（删 rules、schedule） | U1 |
| U5 | 额度、路由（分组抽屉、为什么走这里、账号浮层） | U1 |
| B2 | Hub 快照 `/v1/snapshot`，`TeamStatus/TeamTree/Attention` 改为视图 | B1 |
| B3 | App 读快照，删掉 App 端全部状态推导；侧栏/看板/总览/托盘计数统一（托盘角标用 Counts.Waiting，数待处理的事；NeedsYou 数的是成员）；秘书 Bot 开关用 SecretaryState.subscription 决定灰不灰 | B2，U2、U3 合并后 |
| U6 | 对话页（页头按钮和 ⋯ 菜单按 SPEC §4 整理：拆分进 ⋯、去掉对话/终端切换、立即压缩按条件出现）、团队看板（去 Bot 标签页、换外观）、其余资源页换 kit；分屏多个对话时各栏头部固定同一高度（项目名行有无都一样高），聚焦栏不改头部底色，正文顶边和状态行左右对齐；小字按 SPEC §11.3 逐页清理 | U1 |
| U7 | 手机：五个标签、看板页标题、计划两行（分段铺满整行、空日子合成一行）、底部面板；1×1 小组件文字：「件等你验收」不在词中间断行，「剩 周窗口」改顺；手机总览不放输入框，秘书 Bot 2×2 只显示最近一条回复、点进对话（SPEC §11.2） | U2–U6 |
| B4 | 删除重复类型和改名（Teammate、OverviewAgent、workflow.Node/Member…） | B3 |

完成标准：`go vet` 和 `go test -short` 在两个模块都过；每页 1440 / 1000 / 手机三张截图和原型并排给 owner 看过。

## 五、矛盾清单（B1，2026-12-12）

现有各处推导对同一输入给出不同结果。`internal/agents` 每条选了一边（倾向 App 端用户看到的行为），用例在 `internal/agents/state_test.go`，对照测试在 `app/client/agents_parity_test.go` 和 `internal/team/agents_parity_test.go`，编号与测试注释一致。**标"待主控定"的，B1 只记录，B2/B3 前要拍板。**

| # | 矛盾 | 各处现状 | agents 的选择 |
|---|---|---|---|
| 1 | 空状态和未知字符串 | `mapStatus`（live.go:359）原样透传 `""`；`teamTaskStatus`（live_team.go:61）→ idle；`runStatus`（live_workflows.go:140）→ stopped；`mapSubStatus`（live_team.go:301）→ running | Agent 的 `""`/未知 → **idle**（活着、不忙；刚建的行不闪"已停止"）；子 Agent 的 `""` → running；工作流 `RunState` 保持 stopped |
| 2 | starting 算不算在忙 | `Summarize` busy、`stateOf`、graph/nodes.go:83 算；frame.go:652、tray.go:50、home/widgets.go:135、composer.go:239、dock.go:29 不算 | `Busy` = starting 或 running。**decided 2026-12-12**：计数里 starting 算在忙（`Counts.Busy`；`TestCount`） |
| 3 | 后台任务 | summary.go:173 空闲 + 后台 = 进行中；托盘、topCounts、`active()` 不管后台；composer 不能算（否则输入框显示停止） | `StateOf` 保持 idle；另给 `Working(state, background)`，看板/`TaskState`/`Count` 用它。**decided 2026-12-12**：空闲 + 后台 = 进行中，但只在该会话 `agents.ProcessAlive` 为真时（`agents.BackgroundOf`，Hub 和 App 共用）；已退出、残留 running 后台任务的会话不让团队 working（`TestBackgroundOf`、`TestSnapshotBackgroundNeedsLiveProgram`） |
| 4 | 审批数压过 stopped/error | live_team.go:138 任何状态有审批就 waiting；solo 路径没有这条 | 照 App：有审批 → needs_you。副作用：已停止但审批数残留的 Agent 一直显示"需要你" |
| 5 | 运行中报 blocked/failed | team_status.go:110 标 attention；attention.go:222 和 `Summarize` 不管运行中的 | 照 App/Attention：运行中不算需要你。看板可能出现"团队 attention 但需要你列里没有"，B2 随 TeamStatus 一起消掉 |
| 6 | 已交接的成员 | TeamStatus/Attention 按库里 `handed_off` 跳过；`Hub.node`、`liveStatus`（bus.go:135）在会话还在时显示活状态；Attention 的独立循环会把已交接的出错会话报出来 | 交接 → stopped（`Signals.HandedOff` 或 `handed_off`）；App 角色为 history |
| 7 | 单人任务空闲即完成 | live.go:609 solo 任务 idle 且 Turns>0 → done，Agent 仍 idle；团队任务没有这条 | `SoloDone(signals)` 作为 `TaskState` 的 done 传入；Agent 状态不变 |
| 8 | 任务 done 与"需要你"谁先 | team_status.go:119 主控报 done 最先；summary.go:229 Needs 最先 | 照 App：needs_you → error → 在忙 → done/accepted。**decided 2026-12-12（部分）**：成员真实的待办项（`Agent.Waiting` = `agents.ItemsOf`：审批和提问，agentd 都列为审批；程序 waiting 但没列出的算一项）压过主控 done/已验收；成员出错、因故障停下或报 blocked 而没有待办项的，不压过 done，完成的团队不因成员崩溃显示 attention（`TestTaskState` 矛盾8 各例、`TestItemsOf`、`TestSnapshotFields`） |
| 9 | 子 Agent waiting/idle | applyTeams 只把 running 当活的，waiting 子 Agent 进 EndedSubs；别处 waiting 算活跃 | 子 Agent 的 waiting → needs_you、idle → idle（经进程状态映射）。**decided 2026-12-12**：waiting（needs_you）的子 Agent 不进 EndedSubs；其余不在运行的照旧进（含 idle）（app/client/live_team.go `subEnded`；`TestSubEnded`） |
| 10 | terminal | TeamStatus 不计入任何类；reclaim.go 算忙；secretary `live()` 算活；side/agentd `isLive` 不算活 | terminal → idle（活着、没有回合） |
| 11 | 计数范围 | `Summarize.Working` 只数成员；frame.go topCounts、tray.go 数全部（含子 Agent、顾问、历史、计划中的） | **decided 2026-12-12**：`Count(as)` 的状态计数只数成员（lead、worker、reviewer；`agents.Member`），去掉 Scope/All；待办项 `Waiting` 对除 history 外所有 Agent 求和，子 Agent 的审批不丢（`TestCount`） |
| 12 | "活着"的定义 | agentd `isLive`、side.go:123：starting/idle/running/waiting；secretary.go:384 `live()`：除 stopped/exited/error/"" 外都活（含 handed_off、未知）；bgreconcile 只把 stopped/exited/error 当已死 | `Alive` = starting/running/needs_you/idle |
| 13 | "需要你"的来源 | 看板列（columns.go:44）由服务端 attention 列表驱动，覆盖 `Summarize.Needs`；`Summarize` 还有 sign-in、merge-waiting 两类 attention 没有 | 纯函数统一不了，只记录。B2 的快照要把 attention 项作为 `Agent.Waiting`/任务的需要你一并给出 |
| 14 | 离线机器 | graph/nodes.go:83 离线时不算运行/等待；别处不管 | `Signals` 不含 Offline（不影响状态）；离线是设备字段，界面另外显示 |
| 15 | 审批数 | tray.go 徽标用 `len(w.Approvals)`；topCounts 用 `pendingFor` 按 Agent | **decided 2026-12-12**：托盘的需要你数项不数 Agent，用 `Counts.Waiting`（项数）；`Counts.NeedsYou` 仍是需要你的成员个数，两个都保留（`TestCount`） |
| 16 | 未读消息 | attention.go 的 review 用全部发给人的未读；`UnreadForYou`、overview 用 `forPerson` 过滤 | 不属于状态推导，只记录给 B2 |
| 17 | 库里的状态与活状态 | `store.ConvFilter.State` 按库里的 `s.status` 精确匹配；重启后库里仍是 running、活状态已是 exited | **0.0.22 解决**：库里不再存 agentd 会话的状态，筛选读 agentd 的（见第六节） |
| 18 | 非 agent 行的状态来源 | `Hub.node`（team_status.go:177）只对 agent 行用活 meta，顾问/秘书/旁支行用库里的值；`advisorStatus` 却是活 meta 优先 | B2 统一为 `process()`（snapshot.go）：除子 Agent 外一律活 meta 优先，否则库里的值。树里顾问/秘书/旁支节点的 status 因此不再是过期的库值 |
| 19 | 子 Agent 算不算团队在忙/出错 | `TaskState`（B1）把 helper 算进去；旧 TeamStatus（team_status.go:100-116）完全不看子 Agent。库里卡在 running 或失败的子 Agent 行不会消失 | **decided 2026-12-12**：子 Agent（以及常驻、旁支）从不影响团队或任务的在忙/出错/活着；`TaskState` 只让成员算这些（`TestTaskState` 矛盾19 各例；`TestTeamStatusIgnoresSubagents`、`TestSnapshotFields`） |

**线上和库里的字符串 B1 一个不改。** 新旧对照（转换放在边界，B2/B3 做）：

| 现有值 | agents |
|---|---|
| agentd `waiting`、团队 `waiting`/`attention` | `needs_you`（attention 里的 error 成员是 `error`） |
| 团队 `working` | `running` |
| `exited` | `stopped`（有 Outage 且不在跑 → `error`） |
| `handed_off` | `stopped`，角色 `history` |
| `terminal` | `idle` |
| 子 Agent `completed`/`finished` | `done` |

角色对照：现有 `subagent` → `helper`；`advisor`、`secretary` → `resident`（Life `resident`）；`side` → `side`；交接后的成员 → `history`；`lead`、`worker`（含 `version*`）、`reviewer` 不变。

补充（边角审计）：直发给人的未读消息独立显示，广播只进入消息记录，两者均不参与任务状态推导。Hub 在快照中区分等待委派人和等待人类的审批，只有后者计入待处理项。

## 六、数据归谁：会话记录只留一份（0.0.22，结构整理第 6 步）

以前同一个会话有两份记录：agentd 的 `sessions/<id>/meta.json` 和 `events.jsonl`，以及 `team/ingest.go` 导进 `paddock.db` 的那一份。两份都有状态。agentd 被杀掉、或者最后一条状态事件没导进来时，库里还写着 running，进程早就没了。启动时的 `reconcileEnded` 只补了其中一种情况（agentd 说 exited）。

### 每类数据只有一个来源

| 数据 | 来源 | 另一边怎么拿 |
|---|---|---|
| 程序的状态（starting、idle、running、waiting、stopped、exited、error、terminal） | **agentd**（`Meta.Status`；进程不在了，`Manager.Session/Sessions` 自己报 exited） | 团队层只在一处读：`team.process`（`snapshot.go`）。库里**不存**。 |
| 对话的原始事件 | **agentd** 的 `events.jsonl`（会话停下、一小时没写之后，定时整理把它压进 `events.jsonl.zst`，见 `agentd/logarchive.go`；读的时候先读压缩的历史再读 `events.jsonl`；写的进程（agentd、`paddock run`）写时拿 `events.lock` 的共享锁，压缩挪走尾巴时拿独占锁，所以哪一行都不会写进正被挪走的文件，见 `agentd/loglock.go`） | 团队层导入时经 `Store.ReadEvents` 读（`ingest.go`），只往库里写下面几行的数据。 |
| 程序、模型、目录、仓库、分支、标题、机器、创建时间 | **agentd** 的 meta | 库里留一份**索引**：只由导入从 agentd 写入，从不回写 agentd，用来做对话列表的筛选和搜索（SQL 读不了 meta 文件）。这些值只随事件改变，事件都会导入，所以不会像状态那样在进程死掉时漏掉。团队给的标题和名字（`TitleKept`、`name_source`）归团队层。 |
| 团队、任务、成员关系、角色、谁派的活、交接（`handed_off`）、合并、汇报、消息、交付物、用量、归档和删除 | **paddock.db**（团队层） | agentd 不知道这些。 |
| 位置（`seats`）：现在坐着的对话、上级、休眠方式、能不能派活、完成后审查 | **paddock.db** `seats` 表（迁移 15） | 交接只改 `current`；旧的 kv `node/<会话>` 和 `delegate_once` 里的休眠方式都搬到这里。 |
| 任务（就是团队）：项目、标题、说明、分支、主控的结果、验收时间 | **paddock.db** `teams` 表（迁移 16） | `tasks` 表只留着让 0.0.22 以前的任务 id 找到团队；kv `accepted/<团队>` 搬进 `teams.accepted`。状态只由 `agents.TaskState` 算。 |
| 子 Agent 的状态 | **paddock.db**：团队层从父对话的工具调用跟出来（`subagentNode`、`backgroundSubagent`），agentd 没有它的会话 | — |
| 导入的历史对话（`imported`） | **paddock.db**：没有 agentd 会话 | — |
| 对话的消息（`messages` 表，带全文索引） | 由事件导入得到，是**搜索、导出、分叉和 `/v1/conversations/{id}` 的索引**，随时可以从 `events.jsonl` 重建 | 见下面「事件整理成对话」。大的消息压缩存放（迁移 17，`store/pack.go`）：`body` 是整条内容的 zstd，`content` 只留一份给 SQL 看的缩略：文字和图片来源完整，工具名、输入和结果只留前 256 字节。读消息的都经 `scanMessage` 拿回原样的内容。全文索引里工具名和输入也只留前 256 字节。库开着 `auto_vacuum = INCREMENTAL`，每天的清理把空出来的页还给磁盘（`Store.Reclaim`）。搜索不因此少找：索引和缩略没有的部分（工具的完整输入和输出），由搜索时补上（`store/searchscan.go`）：先查索引；小消息的完整内容就在 `content` 里，用 SQL 的 LIKE 挑出来再核对；压缩的消息只看还没找到、还可能进这一页的对话，从新到旧一条条解压（一个缓冲区反复用，一个协程），这一页满了就停，搜索被新的搜索取代时随请求取消。人看得到的文字里有这个词，就找得到这个对话。应用里的搜索框停顿 300 毫秒才搜（`App.Settle`），新的搜索取消旧的（`LoadLatest`）。 |

### 为什么是 agentd

- 只有 agentd 知道进程在不在。它重启时已经把没在跑的会话报成 exited（`session_lifecycle.go`），节点上的会话由节点路由报（`nodes/router.go`）。库里的副本只能更旧，不会更准。
- 团队层要的「这一行在不在跑」，读一次 `Manager.Sessions()` 就有全部（它有缓存，节点的也在里面），对话列表 500 行也只读一次。
- 反过来让库当来源，就要 agentd 每次改状态都同步写库，崩溃时一样会漏；而且 agentd 是更下面的层，不该依赖团队层的库。

### 代码里怎么做到

- `store.OwnStatus(kind, status)`：库里只存团队层自己的状态：子 Agent 的、`handed_off`、`imported`。`putSession` 写行时，别的状态一律丢掉，所以以后谁再写进来也存不下。
- 迁移 13：`UPDATE sessions SET status = '' WHERE kind != 'subagent' AND status NOT IN ('handed_off', 'imported')`。只清这一列，别的列和 `updated` 不动；可以重复跑。用主人真实库的副本试过：204 行里清掉 155 行（agent 150、顾问 3、秘书 1、旁问 1），留下 11 行 `handed_off` 和 38 行子 Agent；打开加迁移 7ms。
- 退回旧版也安全：旧版读到空状态，按「空闲」显示，下一条状态事件又会写进去。
- `team.process(row, meta)` 是读状态的唯一一处：子 Agent 读行；其他读 agentd 的 meta；agentd 不认识的会话（文件没了）读行里团队层的状态，没有就是 exited。`team.shownStatus` 给交出去的行用（对话列表、`/v1/conversations/{id}`、团队成员、改名的回答）：`handed_off`、`imported` 照旧，其余同 `process`。
- 对话列表：`ConvFilter.Live`（`Hub.liveStatuses()`，一次 `Sessions()`）和 `Absent`（exited）。按状态筛时，SQL 只在团队层自己的状态上比库里的值；agentd 会话按 `Live` 里的 id 比。旧版留在库里的值不会被读到。
- 删掉 `ingest.go` 里 `fromMeta` 和 `EventStatus` 写状态的两处，以及 `hub.go` 的 `reconcileEnded`。状态事件仍然发团队事件、触发 `statusChanged` 和子 Agent 的收尾。
- 一个变化：状态改变不再更新行的 `updated`，所以单纯停下不会把对话顶到列表最上面。发消息、一轮结束仍然会。
- 测试：`TestRestartNeverShowsAGoneProgramLive`（Hub 重启后，再往库里写一个过期的 running，列表、筛选、单个对话、团队成员、快照都不显示它在跑；旧代码在这个测试上错 5 处），`TestMigrationDropsAgentdStatus`（真实库的各种形状），`TestConvFilterStateMatchesAgents`、`TestConvLiveAbsentAndOwn`。测试里只有行、没有程序的会话，用 `putLive` 让「agentd」报它的状态（`Hub.fixtures`，只有测试会设）。

### 事件整理成对话：页面看的那份只在 Hub 上整理（0.0.22）

- **整理只有一份代码**：`internal/convfold`（支撑包，只引用 `subagent`）。输入是 agentd 的事件，输出是页面上的条目（`Item`）和旁边的东西（计划、改过的文件、命令、模型、选项、模式、排队的消息、后台任务、目标、登录和额度等待，合起来是 `View`）。原来在 `app/client/fold*.go` 等文件里，整个搬过来，测试也一起搬；App 里的类型名用别名（`app/client/convfold.go`），页面不用改。
- **Hub 整理，App 只收结果**：agentd 新加两个接口。
  - `GET /v1/sessions/{id}/items?since=&lang=`：服务端推送的事件流，每条是一个 `convfold.Patch`。Hub 从头整理到 App 手里那份的位置（`since`），然后只发变化：新的或改过的条目、正在写的回复只发新加的字（`Append`）、旁边的东西变了才发、窗口放掉了哪些（`First`、`Dropped`）。第一条一定马上发，表示过去的都到了；之后最多每 150ms 一条（`PatchEvery`）。`since=0` 时第一条是整个窗口（`Full`）。`Ends`、`Wake` 告诉 App 一轮结束了、状态或审批变了（用来重读用量、叫醒工作区）。
  - `GET /v1/sessions/{id}/items/older?before=&limit=&lang=`：窗口放掉的旧条目，也在 Hub 上整理。
  - 语言：整理时写进对话的几句话（允许一次、已停止、检查点……）按 `lang` 出（`convfold.ZhText`，App 的中文表也从它取）。图片的地址由 App 自己填（`FillURLs`）。
- **App**：0.0.22 的 App 用 `convfold.Mirror` 保存 Hub 发来的结果（`live_session.go` 的 `followItems`），断了以后从自己的位置接着收。连到 0.0.22 之前的 Hub（`/items` 回 404）时，照旧收原始事件、用同一份 `convfold` 在 App 里整理（`followRaw`、`replayBefore`），写在 `oldhub.go`。
- **旧 App**（0.0.21 及以前）连新 Hub：`/v1/sessions/{id}/events` 一点没改，照旧用原始事件。Chrome 扩展的侧边栏也还用它。
- **前后一样**：`internal/convfold/testdata/convs/` 里录了几段真实形状的对话（`TestRecordConversations` 用假程序录：工具和终端、检查点和恢复、子 Agent、允许和拒绝、排队；再加一段每种事件都有的手写对话），加上一段比窗口长的。
  - `TestFoldGolden`（app）：搬家前录下的整理结果，搬家后中英文都逐字相同。
  - `TestMirrorEqualsFold`：不管事件怎么分成几批、中途断了重连，每收一批后 Mirror 都和 Hub 上的整理逐字相同。
  - `TestServe`、`TestServeItems`（真的 agentd 会话）、`TestItemsEqualRawFold`（App 经 `/items` 和经原始事件，看到的完全一样，旧条目也一样）。
- **流量**（`app/client/traffic_test.go`，同一台机器上前后各跑一次；`TRAFFIC_RAW=1` 模拟旧 Hub）：

  | 场景 | 原始事件 | 整理后 |
  |---|---|---|
  | 闲置一小时（前台） | 139 条 | 139 条 |
  | 流式回复一分钟 | 100 条（92/分钟），对话的流 119.7 KB | 96 条（89/分钟），27.5 KB |
  | 流式回复加每 10 秒一个审批 | 134 条，122.9 KB | 135 条，29.4 KB |

  条数由中继的批处理决定，基本不变（每次跑上下差 2–3 条）；字节少了四分之三。

**还没合成一处的**：服务端 `team/ingest.go` 把事件整理成 `store.Message`（`messages` 表：搜索、导出、分叉、交接的上下文、`/v1/conversations/{id}`）。它和页面的整理输出不一样：保留工具调用的原始输入（`rawInput`）、工具结果单独一块、每条消息记着它来自哪几条事件（`SeqFrom/SeqTo`）、轮次和检查点；导入时还顺带做团队的事（子 Agent 行、交付物、用量、计划进度）。改成从 `Item` 写，会丢掉导出和分叉要用的这些字段，也会让新旧两种行混在同一张表里。要合，得先给 `Item` 补上这些字段、让导出和分叉改读新格式，并给已有的库做迁移或重建；这件事单独做，不放进 0.0.22。两边已经共用 `internal/subagent`（认子 Agent）。

## 附录：迁移表（B2/B3 用）

| 现有推导 | 位置 | 换成 |
|---|---|---|
| `Session.setStatus` / `final` | internal/agentd/session.go:318、339 | **保留**（agentd 是来源）；`final` 的集合与 `agents.Ended` 对应 |
| `isLive` | internal/agentd/session_lifecycle.go:128 | 保留在 agentd（判断进程），对外用 `agents.Alive(StateOf(...))` |
| `fromMeta`、`EventStatus` 写库 | internal/team/ingest.go:125、256 | **0.0.22 起不再写库**（第六节）；读的一侧由快照调用 `StateOf` |
| `settledStatus` / `subagentEnded` | internal/team/ingest.go:594 | `agents.Settled` / `agents.Ended` |
| `subagentNode`、`backgroundSubagent`、`bgreconcile` 的状态映射 | ingest.go:540、609；bgreconcile.go:23 | 写库值不变；显示用 `StateOf(Signals{Sub: true, SubStatus})` |
| `Hub.liveStatus` | internal/team/bus.go:135 | 快照里填 `Signals.Process`（活 meta 优先，否则库） |
| `Hub.node` | internal/team/team_status.go:177 | 快照的 `agents.Agent.State` |
| `TeamStatus` 计数和 `State` | team_status.go:100-129 | `agents.Count` + `agents.TaskState`（done 传主控报 done） |
| `Attention` 的 blocked/error 判断 | internal/team/attention.go:222、342 | `StateOf(...) == NeedsYou/Error`；条目本身仍由 attention 生成（矛盾 13） |
| secretary 工具 `overview` 的 Status | internal/team/secretary_tools.go:185 | `agents.Agent.State` |
| `live()` | internal/team/secretary.go:384 | `agents.Alive(StateOf(...))`（矛盾 12） |
| `advisorStatus` | internal/team/advisor.go:211 | 快照里的 resident Agent |
| `liveStatus(string) bool` | internal/team/side.go:123 | `agents.Alive(StateOf(...))` |
| `store.ConvFilter.State` | internal/store/conversations.go:113 | 保留（SQL）；0.0.22 起 agentd 会话的状态由 `ConvFilter.Live` 传入（第六节），`convstate_test.go` 保证与 `StateOf` 一致 |
| `mapStatus`、`endError` | app/client/live.go:359、380 | 读快照的 `State`；旧 Hub 兼容时 `StateOf(Signals{Process})` |
| solo `idle && Turns>0 → done` | app/client/live.go:609 | `agents.SoloDone` 传给 `TaskState` |
| `progressOf` | app/client/live.go:714 | 由 `agents.State` 算（done 1，Busy/needs_you 0.5） |
| `outageStatus` | app/client/outage.go:83 | `Signals.Outage/OutageRunning` |
| `applyTeams` 的审批覆盖、交接 | app/client/live_team.go:138、145 | `Signals.Approvals`、`Signals.HandedOff`；角色 history |
| `teamTaskStatus` | app/client/live_team.go:61 | 快照的 `Task.State` |
| `mapSubStatus` | app/client/live_team.go:301 | `StateOf(Signals{Sub: true, ...})`；EndedSubs 用 `agents.Ended`（矛盾 9） |
| `runStatus` | app/client/live_workflows.go:140 | `agents.RunState` |
| `Summarize` 的 busy/working/live/Phase | app/client/summary.go:173、180、228 | `agents.Working`、`agents.Alive`、`agents.PhaseOf(TaskState(...), accepted)` |
| `stateOf` | app/client/summary.go:315 | `Busy` → working，needs_you → waiting，idle/done → idle，其余 asleep |
| 看板列覆盖 | app/nui/pages/board/columns.go:44 | `PhaseOf` + 快照里的需要你（矛盾 13） |
| `topCounts` | app/nui/frame.go:650 | `agents.Count(as, scope)`（矛盾 2、11、15） |
| 托盘 | app/tray.go:46 | 同上 |
| `active()` | app/nui/pages/home/widgets.go:135 | `Busy(s) \|\| s == NeedsYou`（删掉 `"stuck"`） |
| 图节点 running/waiting | app/nui/pages/board/graph/nodes.go:83 | `Busy` / `NeedsYou \|\| Waiting>0`，离线另判 |
| 对话 dock working | app/nui/pages/session/dock.go:29 | `Busy` + 后台另判（不用 `Working`，见矛盾 3） |
| composer working/stopped | app/nui/pages/session/composer.go:239 | `Busy` / `Ended` |

### B2 完成情况（2026-12-12）

- `internal/team/snapshot.go`：`Hub.Snapshot()`、`GET /v1/snapshot`（`version` 字段，0.0.22 起为 2：多了「需要你」列表 `attention` 和它的数 `needs_you`）；状态一律 `agents.StateOf` / `TaskState`。所有来源选择走 `process()`，输入收集走 `signals()`。
- `TeamStatus.State` 只数成员（不含子 Agent，矛盾 19），由 `teamState`（`agents.TaskState` → 旧词 working/waiting/attention/done/idle）求得；`MemberState.Live`、`Node.Status`、各 `Status` 字段仍是原始字符串（旧 App 在读），另加 `state` 字段（`OverviewAgent`、`AdvisorStatus`、`SecretaryState`、`SideThread`）。
- `Attention` 的在忙/出错判断用 `agents.Busy` / `StateOf == Error`；条目 id 与种类不变。
- `side.go liveStatus` 和 `secretary.go live()` 合并为 `agents.ProcessAlive`（矛盾 12：terminal 算活；handed_off、未知字符串不算活）。
- `store.ConvFilter.State`：`internal/store/convstate_test.go` 用 `agents.ProcessesOf` 保证筛选与 `StateOf` 一致（0.0.22 起按 agentd 的状态筛，见第六节）。

### B2 后续（2026-12-12）

- 快照：单人对话有 Project（与对话列表同一 `projectExpr`，`store.SessionProjects`）；`Agent.Doing` = 最近一次工具调用标题，否则报告摘要首行；`Task.Step/Of` = 团队在跑的工作流（流水线阶段 / 轮次 of 上限，`workflow.Engine.Progress` 经 `Hub.SetProgress`，不查库），否则主控的计划（ACP plan 条目完成数 of 总数，`planNow`）。
- `store.Sessions()` 不含已归档、已删除的行（`TestSessionsLeavesOutHidden`）；整理类调用（worktree 清理、交接整理、后台子 Agent 对账）改用 `AllSessions()`。
- 每次构建快照的查询数固定为 7（projects、tasks、teams、sessions、会话项目、hidden、accepted kv），与团队数无关：`TestSnapshotQueries` 断言 1 个和 20 个团队查询数相同；`BenchmarkSnapshot` 留作记录。
- 旧 App 读 `TeamStatus.State`：矛盾 3、8、19 的决定会改变它的值（团队完成后成员崩溃仍是 done；子 Agent 不再让团队 working/attention；已退出会话的残留后台任务不再算 working）。
- 秘书 Bot（SPEC-界面 §8）：默认关闭；额度池没有订阅账号（billing_kind plan）时 `SetSecretary` 拒绝打开（409，`ErrNoSubscription`）；`SecretaryState.subscription` 给 App 灰掉开关；已打开后账号全删不自动关（`TestSecretaryNeedsSubscription`）。
- `/v1/snapshot` 的权限与 `/v1/teams` 一致：agentd 只认本机 Host/Origin（`TestSnapshotLocalOnly`），设备看的权限即可读、写需完全权限（`remote/policy_test.go`），App 托管的 Hub 提供此路由（`localhost_test.go`）。

### App 只读快照（0.0.22，结构整理第 3 步）

- App 的状态（每个 Agent 的 `State / Waiting / Background`、每个任务的 `State`）只从快照来（`app/client/states.go` 的 `applyStates`）。快照里还没有的行（两次读取之间新开的）先没有状态，圆点显示程序自己的状态，下一次读取补上。读快照失败时沿用上一份，不管多旧，不在 App 里推导。
- 「需要你」列表和数也从快照来（第 2 版）；每一项是否算「需要你」由 Hub 标出（`needs_you`），App 只数。
- 旧 Hub 的兼容只在一个文件：`app/client/oldhub.go`。`MinHubRelease = "0.0.16"`：更旧的 Hub 仍然尽量读，但工作区会提示更新，也不再为它保留任何兼容。0.0.16 到 0.0.21 缺什么、App 怎么做，写在文件开头：
  - 0.0.20 之前没有快照：`DeriveStates` 用同一个 `internal/agents` 推导状态（示例数据也用它，它扮演 Hub）。
  - 0.0.22 之前快照不带「需要你」：单独读 `/v1/attention`，按种类标出 `needs_you`。
  - 缺路由（404/405）一律是 `ErrOldHub`（`oldHub`、`doNew`、`missingRoute`）。
- 去掉了为 0.0.16 之前的 Hub 留的兼容：逐页读已归档对话（0.0.9 前）、规则路由的旧 404（0.0.6 前）、无团队层时逐个建会话、旧式拒绝（0.0.6 前没有 `X-Paddock-Refusal`）、旧的节点邀请路径。
- 前后对照：`app/client/testdata/hubs/` 里录了 0.0.19、0.0.21、0.0.22 三种 Hub 的回答和 App 据此得到的工作区（`TestRecordedHubs`），以及示例数据的状态和数字（`client/sample` 的 `TestSampleStates`）。改动前录下，改动后除了每项多出的 `needs_you` 外完全一样。
