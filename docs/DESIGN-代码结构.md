# 代码结构（定稿，2026-12-12）

界面以 `docs/SPEC-界面.md` 和原型 `design/prototype-v4/` 为准；本文说代码怎么组织、按什么顺序改。
原则：**界面重写，后端按新结构逐块替换**。每一步测试全过、行为不变；被替换的旧代码在同一个提交里删掉，最后不留适配层。

## 一、现状（2026-12-12 盘点）

- "一个 Agent"有很多种表示：`agentd.Meta/Session`（活进程）、`store.Session`（持久化，带 `Kind`）、`team.MemberState`、`team.Node`、`team.Teammate`、`team.OverviewAgent`、`team.SideThread`、`AdvisorStatus`、`SecretaryState`、`workflow.Step/Node`，到了 App 又合成 `client.Agent`。
- **状态被算了大约 23 次**：服务端约 12 处（`setStatus`、`ingest`、`liveStatus`、`Hub.node`、`TeamStatus.State`、`Attention`、秘书/顾问/旁支各抄一份、子 Agent 的 `settledStatus`……），App 端约 11 处（`mapStatus`、`mapSubStatus`、`teamTaskStatus`、`outageStatus`、`Summarize`、`stateOf`、看板列再覆盖一次、总览和托盘各数一遍……）。"waiting"有两种意思：agentd 的"等审批"和团队里的"需要你"。
- 侧栏树、看板、总览都来自同一个 `Live.Workspace` 快照，但各自重新推导，所以数字对不上。
- "Node"一词有三个意思（`team.Node`、`workflow.Node`、设备节点）。`workflow.Member` 与 `team.MemberSpec` 重复。
- 依赖方向本身是对的：`workflow → team → store → agentd`，`app/client` 只走 HTTP（另外引用纯函数包 `internal/subagent`）。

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
                  Empty, Segmented, Popover, Drawer, Sheet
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
  2. `pages/A` import `pages/B` 就报错；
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
| B3 | App 读快照，删掉 App 端全部状态推导；侧栏/看板/总览/托盘计数统一 | B2，U2、U3 合并后 |
| U6 | 对话页、团队看板（去 Bot 标签页、换外观）、其余资源页换 kit | U1 |
| U7 | 手机：五个标签、看板页标题、计划两行、底部面板 | U2–U6 |
| B4 | 删除重复类型和改名（Teammate、OverviewAgent、workflow.Node/Member…） | B3 |

完成标准：`go vet` 和 `go test -short` 在两个模块都过；每页 1440 / 1000 / 手机三张截图和原型并排给 owner 看过。
