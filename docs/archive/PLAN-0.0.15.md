# v0.0.15 执行计划（当前最主要的事）

> 状态：**代码已完成、全量回归通过，待真机验收后发版**，分支 `release/0.0.15`。
> 本页是 0.0.15 唯一的执行清单；换 Agent、换对话都从这里接着做。路线总图见 [PLAN.md](PLAN.md)，总览与日程的设计见 [PLAN-总览与日程.md](PLAN-总览与日程.md)。
> 来源：2026-12-10/11 的 Antigravity 规划对话（会话 `a74d958b-091c-4602-88b1-8ecdbe222e7f`），加上使用中新报的问题。

## 0. 做事的规矩

- **不求快，求稳。** 先把控件和状态同步打牢，再做功能。
- **一件事一个原子提交**，提交前必过 `go vet` 和 `go test -short`。`v0.0.14..v0.0.15` 保持线性，不带 `before turn …`、`delegate to …` 这类检查点提交。
- **并行只在包路径不重叠时用**，每一路由主控审阅、跑测试、压成干净提交后才合入。
- **派子 Agent 要让人在面板上看得见**：有团队工具时用 Paddock 的 `delegate`；没有时用程序自带的子 Agent，前提是 Paddock 能认出它（见 P0-2）。
- **不需要人工管琐事**：日常运维自己收敛，「需要我」只放审批、解不了的冲突或缺材料、赶不上截止、成品验收。

## 1. 现在的进度

| 项 | 状态 |
|---|---|
| Wave 0：收口历史分支、落盘计划、合并 `zh_native` 并删旧文件、5 层架构测试 | 已完成 |
| P0-1：表单同步原语（含 IME）、控件分层、桌面布局/跨夜重置时间、iOS 双修 | 已完成 |
| P0-2：识别 Antigravity `invoke_subagent`/`swarm`、子 Agent 显示规则统一与重放/折叠修复 | 已完成 |
| P0-3：程序能力表统一、`SessionLaunch`、Antigravity 网关实测、主力审批矩阵 | 已完成 |
| P0-4 & P0-5：掉线与 429 耗尽恢复、Goal/Droid/派活模型/Qwen/Copilot 小 Bug | 已完成 |
| 交付物、流式/Range 音视频、二进制防乱码、文件路径链接不跳兜底页 | 已完成 |
| Worktree 全自动收敛、Claude 桥 `--resume` 省额度、中继地址动态下发与离线兜底 | 已完成 |
| Graph 唯一蓝色「＋ 新建」、公共 `FolderPicker`、自定义/保存模板 | 已完成 |
| `app/client` 65 个小接口收拢为 7 个领域接口 + 清理 6 条废弃 HTTP 路由 | 已完成 |
| 全量回归（`go vet`、`go test -race`、`app/` 测试、WASM 构建、`relay` 28 测试） | 全绿通过，待真机验收后切回 `main` 打 `v0.0.15` |

## 2. P0：先做这五件（按顺序）

这五件都是「用着用着就坏」的问题，排在所有新功能前面。

### P0-1 控件与状态同步基线

根因（`app/nui/pages/board/graph/drafts.go`）：

- `saveDraft` 在 `PutDraft` 返回之前就把 `e.base = d`，下一帧拿 Workspace 的旧快照把编辑态写回去：开关回弹。
- 700ms 的防抖只在第一个按键记一次时间，之后不重置：中文输入法选词到一半就被保存，输入框被重置、光标回到开头，「DG负责人」变成「负责任DG」。

要做：

1. 写一个通用的表单同步原语：按最后一次输入重置的真防抖，加 `inFlight` 版本锁；聚焦或有未落库的改动时，绝不用旧快照覆写本地值；**IME 组合态（preedit）期间暂停防抖计时**，避免选词停顿超过防抖时间被打断。
2. 全仓巡检并切换：Graph 草稿、新建任务、设置、规则、路由分组、资料库、交付物重命名、审批队列。
3. 回归测试：模拟「打字或拨开关的中途，Workspace 推回旧快照」。
4. `app/nui/widgets*.go` 分清基础控件层和业务显示辅助层；逐个控件过焦点与 IME、点击热区、窄屏截断。
5. 一并修掉的界面问题：
   - 选完文件夹后画布跳飞（重排时锚定选中的卡片，不重置缩放）；
   - 草稿树头压在卡片上；
   - 右栏标签「团队消息」被截成「团队」；顶栏、会话头被裁切；
   - 「发送中」和排队气泡同时出现；
   - 问题卡：可选的自由回答留空时无法提交；
   - Markdown 表格横向滚动（用 MyGo `markdown.Options.Block` 拦截表格块，外面包 `nui.ScrollX`）；
   - **额度重置时间跨夜容易误会**：合并 `app/nui/pages/quotas/quotas.go` 与 `app/nui/widgets_board.go` 里重复的 `resetText`/`nui.ResetText`，改按**本地自然日**分段——今天显示 `15:50 重置`，跨过零点且 7 天内带周几（`周六 03:00 重置` / `resets Sat 03:00`），超过 7 天显示日期；Tooltip 显示完整日期 + 周几 + 时分；同步放宽订阅卡时间列固定的 `Width(86)`，避免加上周几后截断。

6. 手机上（iOS，owner 2026-12-11 截图报的）：
   - **「关闭所有空闲」点了没反应**（看板团队卡，`app/nui/pages/board/board.go` 两处 → `App.ReclaimMembers` → `client.Live.CloseIdleMembers`）。待查，按这个顺序排除：按钮在毛玻璃卡里手指点不中（热区或被团队卡头的点击吃掉）；请求经中继被拒或 Hub 版本旧，但 Toast 在手机上没显示；请求成功但只有主控一人、没有可关的成员时什么都不说。修完后三种情况都要有回应：关了几个、没有可关的、失败原因。`reclaim_test.go` 补手机布局下的触摸点击。
   - **输入框下面那排按钮互相压住**（`app/nui/pages/session/composer.go` 手机分支）：程序、模型、模式、思考、更多这几个药丸放在一个 `Shrink(1).Clip()` 的行里，「排队」按钮一出现，药丸被压到比自己的内容还窄，边框和箭头叠在一起。改成药丸本身不缩（`Shrink(0)`），放不下时从右往左收进「…」菜单；回归测试用 375pt 宽 + 运行中状态断言药丸两两不相交。
   - 看板大标题下面内容滚上来时穿过标题区，一并看。

### P0-2 子 Agent 的识别与显示规则

现状：

- `internal/subagent/subagent.go` 只认 `spawn_agent`、`spawn_subagent`、`subagent`，以及带 prompt 的 `task`/`agent`；输入字段只认 `subagent_type`、`agent_type`。**Antigravity 的 `invoke_subagent`（字段 `TypeName`、`Role`、`Prompt`）认不出来**，所以它开的子 Agent 在 Graph 和侧栏都没有节点。
- 显示规则写在多处：`internal/team/ingest.go`、`bgreconcile.go`，`app/client/live_team.go`（运行中的进侧栏，结束的进 `EndedSubs`）、`fold_subagents.go`，`app/nui/nav.go`、`widgets_lists.go`、`pages/session/subagent.go`、Graph 的 `graphkids.go`。
- **界面有时突然把所有子 Agent 一起显示出来**：根因待查。先查三个方向：结束的子 Agent 被重新判成运行中（事件重放、重连后重建树、`bgreconcile` 改状态）；Graph 折叠状态被重置；重连/全量快照替换时折叠状态所绑定的 Key 不稳定导致丢状态。

要做：

1. `subagent` 包认 `invoke_subagent`（顺手核查 Antigravity 的 `swarm` `action: "add"` 是否也需要识别），在共用的 `testdata/calls.json` 里加用例（三处测试共用这份）。
2. 把规则写成一处、写进文档，各处照它显示：
   - **运行中**：侧栏在父 Agent 下面一行；Graph 上一个节点。
   - **结束**：侧栏不留行，结果在父对话的卡片里；Graph 上变淡并折叠成「N 个已结束」。
   - **折叠状态只由人改**，刷新、重连、切换数据源都不动它。
   - 子 Agent 的状态只由它自己的事件决定，父会话恢复或重放不能把结束的改回运行中。
3. 复现并修掉「一起显示」，配回归测试（重放同一段事件两次，结果不变）。

### P0-3 切换 Agent 与额度池：一处规则

现状：同一批判断散在五层，各写一套。

- 界面：`app/nui/seatpick.go`（916 行：`SeatModels`、`SeatPickModel`、`SeatPickProgram`、`ApplySeat`、`SeatInPlace`）。
- 客户端：`app/client/defaults.go`（`PoolModelsFor`、`PoolModelInPlace`）、`switches.go`。
- 配置：`internal/agentcfg/settings.go`（`PoolModel` 靠「名字里有斜杠」判断；`TakesPoolModels` 只有 claude 和 codex）、`route.go`（`PoolOverrides`、`DirectOverrides` 只写了 claude 和 codex）。
- 运行：`internal/agentd/setup.go`（`switchKinds`、`poolRef`、`Follow`、`gatewayFor`）。
- 团队：`internal/team/ops.go`（`Handoff`、`handoffMode`）、`handoff.go`。

要做：

1. 在 `internal/agentcfg` 定一张表，每个程序一行：能不能用额度池的模型、怎么接到网关（启动参数、环境变量、临时配置目录/配置文件隔离方式）、换模型能不能原地换还是要交接、直连时要剥掉什么。其余各层只读这张表，删掉斜杠判断和各处的 `case "claude", "codex"`。
2. `agentd` 启动会话只走一条路（`SessionLaunch`）：统一应用 `LaunchEnv` 和会话级覆盖；直连时剥离网关的环境变量；不改用户的全局配置。`paddock env`、`use`、`restore`、`agents` 用同一份定义。
3. ID 统一成一个（`agy` / `antigravity`），去掉成对的 `case`；改掉 `agy.go` 里「网关还没有 Gemini 入口」的旧注释。
4. 打通 Antigravity → 网关 `/v1beta/models/…` 并做实测；优先对 3 个主力程序（Claude Code、Codex、Antigravity）跑通假上游审批拦截矩阵，再扩展到 Kimi、Qwen、OpenCode、Copilot；没实测的标「实验性」。
5. 交接（换程序）时界面讲清楚三件事：换到了谁、对话带过去了多少、原来的那个去了哪。

### P0-4 掉线的 Agent 找得回来

现状：Antigravity 的会话或进程掉了之后，在界面上找不到它。根因待查，从 `internal/agentd` 的会话生命周期和诊断查起：进程退出后会话行是否还在、状态写成了什么、Hub 重连后是否重新列出、侧栏和 Graph 是否把它当成已归档而藏起来。

要做：

1. 进程掉了的会话必须留在原位，标「已断开」和原因，把底层会话 ID / resume 句柄持久化到数据库（Hub 重启后也不丢），给「恢复」（程序支持 resume 时接着原对话）和「交接给别的 Agent」。
2. 额度用完是单独的一种状态：检测同时覆盖**进程异常退出**和**输出/事件流内的 429 / quota 报错**（含子 Agent 报 429 传回父会话导致停住的场景）；写明哪个账户、什么时候恢复，可以直接换模型或换程序继续。
3. 配回归测试：杀掉假 Agent 进程，会话仍可见、可恢复。

### P0-5 报过的小 Bug

- 发消息会误把 Goal 暂停。
- Droid 登录卡死；派活的模型名记错位；Qwen 的无用后台请求没关；Copilot 取消时错记累计用量。

## 3. 0.0.15 其余内容

### 交付物

- 只有写、改、生成类的工具才自动记录，读文件绝不扫（`internal/team/ingest.go`）。
- 对话主卡片、折叠轮次外、Graph 卡片只显示 `present` 的正式成品；自动记下的文件归到交付物页的「其他文件」，不向对话广播。
- `present` 只用于最终成品，不交计划、笔记、中间稿；队友之间传文件用 `share`。
- 取消 Workspace 每次轮询的全量 `os.Stat`。
- 交付物逻辑从 `team.Hub` 拆成子模块。
- 卡片和查看器上：发给某个 Agent、导出、复制。

- **视频和音频能播**（手机截图：一个 1080p MP4 被当成代码打开，满屏乱码）：
  - `internal/team/deliverables.go` 的 `deliverableKinds` 加 `.mp4 .mov .m4v .webm` → `video`，`.mp3 .m4a .wav` → `audio`；老的 `file` 行按扩展名在读取时归类，不用迁库。
  - **Hub 端流式与 Range**：当前 `DeliverableContent` 把整份文件读成 `[]byte`，且 `MaxAttachment = 32MB` 会跳过大视频副本。改成按文件句柄 `http.ServeContent` 支持 `Range`（大文件直接回源磁盘文件不整块进内存），保存按钮同步改为流式保存。
  - **桌面端**（已实现 `nui.WebViews` / `nui.FileURLs`）：`app/nui/pages/deliverables/viewer.go` 加 `mediaBody`，用 `<video controls playsinline>` 指向交付物 URL。
  - **手机端（iOS）**：当前手机端没有 `nui.WebViews` / `nui.FileURLs`，且经 E2EE 中继连 Hub（WKWebView 不能直接解密中继流）。方案二选一：优先在移动端起轻量 loopback 解密 + `Range` 代理供内置播放（可顺带为手机看 PDF/HTML 铺路）；若为控工期，0.0.15 手机端先做「流式落临时文件 + 调用系统播放器 / QuickLook 打开」，不阻塞发版。
  - **任何二进制都不再当文本画**：`textBody` 先判断是不是合法 UTF-8（含 NUL 即否），不是就显示一张「这个文件无法预览」的卡，带大小、保存、打开。

- **对话里的文件路径链接不再跳到「尚未原生化」**（桌面截图：点 `/Volumes/Extend1/…/maoyuan-battle-doro.mp4`，出来一个标题是 Paddock 的空页）：
  - 原因：`app/nui/pages/session/items.go` 的 `openLink` 把所有以 `/` 开头的链接都当成应用内页面去 `p.Go`，文件路径的第一段 `Volumes` 被当成页面名；`app/nui/page.go` 找不到这个页面就画 `placeholder`。
  - `openLink` 只在第一段是已注册页面（`nui.Lookup`）时才跳转。
  - 其余的绝对路径和 `file://` 当文件处理：对得上交付物的（任何类型，不只图片，把 `imagelinks.go` 的 `imageDeliverable` 放宽）打开 `/deliverables/<id>`；对不上的，本机给「在访达中显示 / 打开」，远程和手机给一句提示加「复制路径」。
  - 路由兜底改掉：不认识的页面显示「没有这个页面」并带返回，不再出现「尚未原生化」这句话。
  - 查一遍其他会把外来字符串交给 `p.Go` 的地方（侧栏对话 `side.go`、交付物查看器、秘书、审批卡），owner 说别处也出现过。
  - 测试：点绝对路径永远不落到兜底页；点一个 MP4 路径打开的是视频查看器。

### Worktree 全自动收敛（`internal/team/housekeep.go`、`internal/worktree`）

现在的五个漏洞：只读会话也建 worktree；`CleanAfter` 是 7 天；主控的永远不清；删目录不删分支；不扫孤儿目录。

- 只读角色（顾问、调研、纯对话）不建（落地主仓库时明确保留只读约束，防写出临时文件污染主工作区）。
- 子成员干净合入后，确认其进程已退出且无未归档交付物/主控引用，再立即删 worktree 和分支；有冲突先交主控 Agent，解不了才进「需要我」。
- 空分支（0 提交且干净）休眠 1 小时删。
- 主控或单对话：提交都已进主干且工作区干净，休眠 24 小时删。
- 每天扫一遍孤儿目录；每个仓库对不活跃的 worktree 设软上限。

### Graph 新建与模板

- 工具栏只留一个蓝色「＋ 新建」。
- 公共 `FolderPicker`：系统原生的文件夹弹窗，加 Hub 远端浏览。
- 模板可以自定义、编辑、从 Graph 存成模板。

### 中继、接口、省额度

- 中继地址由 Hub 下发（`internal/remote/server.go`、`client.go` 已做到八成）：补客户端的热更新、断线后连新地址、端到端测试；同时明确**手机离线期间 Hub 换中继**的断连兜底（旧中继跳转 / 局域网发现 / 引导重配对）。
- `app/client` 的 62 个小接口收成 6–8 个领域接口（Workspace、Session、Team、QuotaRouting、Library、Node、Settings）；清掉 `internal/team`、`agentd`、`gateway` 里废弃的 HTTP 接口。
- Claude 桥：会话挂起与 `--resume`；整段重发时界面上看得到。

## 4. 顺序与提交

有 Paddock 团队工具时，包路径不重叠的项用 `delegate` 并行推进，每一路由主控审阅、跑测试、压成干净提交后合入；全部 16 项统一在 `v0.0.15` 完成。

| 序 | 提交 | 备注 |
|---|---|---|
| 1 | 删掉 52 个旧 `zh_native_*.go` + 清理 3 个空 `subagent-*` worktree + 落盘最新计划 | Wave 0 收尾 |
| 2 | `subagent` 认 `invoke_subagent`（及核查 `swarm`） | P0-2 第 1 步，小 |
| 3 | 表单同步原语（含 IME 组合态防打断）+ Graph 草稿切换 + 回归测试 | P0-1 |
| 4 | 其余表单巡检切换；控件库分层 | P0-1 |
| 5 | 录屏里的布局与气泡问题；问题卡；表格横滚；额度重置时间跨夜带周几 | P0-1 |
| 5b | 手机：「关闭所有空闲」有回应；输入框药丸不重叠 | P0-1 第 6 条 |
| 6 | 子 Agent 显示规则统一 + 「一起显示」的修复 | P0-2 |
| 7 | 程序能力表（含会话级配置隔离）+ `SessionLaunch` + ID 统一 | P0-3 |
| 8 | Antigravity 网关实测 + 主力 3 程序审批矩阵（其余先标实验性） | P0-3 |
| 9 | 掉线与 429 耗尽会话可见、可恢复（持久化 resume 句柄） | P0-4 |
| 10 | Goal 误暂停；Droid、派活模型名、Qwen、Copilot | P0-5 |
| 11 | 交付物（先审阅 `subagent-Deliverables` 的 8 文件改动）；流式/Range 音视频；二进制不当文本；文件路径链接不跳空页 | 可并行 |
| 12 | Worktree 自动收敛 | 可并行 |
| 13 | Claude 桥省额度；中继下发收尾（含离线换址兜底）；补齐其余 4 个程序审批矩阵 | 可并行 |
| 14 | Graph「＋ 新建」、`FolderPicker`、自定义模板 | 依赖 4 |
| 15 | `app/client` 接口收敛；废弃接口清理 | 放最后，后端定型之后 |
| 16 | 全量回归，切回 `main`，打 `v0.0.15` | 见下 |

## 5. 发版门槛

- `go vet`、`go test`（含 `-race`）、WASM 构建、relay 测试、`TestPageShots` 截图回归全过。
- `git log --oneline v0.0.14..HEAD` 每一条都是一件事。
- owner 在真机上试过：中文打字（含 IME 选词停顿）、开关、额度跨夜重置时间显示、切换 Agent、子 Agent 显示、杀掉或 429 停掉一个 Agent 再找回来。
- owner 在 iPhone 上试过：关闭所有空闲、运行中时输入框那排按钮、打开一个 MP4 交付物并播放（内置或系统播放器）、打开一个二进制文件不乱码。
- owner 在桌面上试过：点对话里的文件路径（MP4、图片、普通文件各一个），都不出现「尚未原生化」。
- fast-forward `main`，打标签，再清理历史的 `paddock/*` 分支和旧 worktree。

## 6. 之后

0.0.15 发完后做 0.0.16 的代码，然后从 0.0.16 拉分支做 0.0.17。内容见 [PLAN.md](PLAN.md)。

0.0.16 的额度引擎已定的设计：

- 四层成本阶梯，自动排序：快过期的周期订阅（按「剩余额度 ÷ 距重置的小时数」打分；**拿不到精确重置时间的账户降级不参与快过期加权**，只按普通阶梯排）→ 闲时折扣与免费额度（[QUOTAS.md](QUOTAS.md) 里的时段系数）→ 按量 API 与超额 Credits → 本地模型。
- 5 小时窗与周窗一起看：快重置又剩得多的先用；周窗用过 85% 时，轻活绕开，留给重活。
- `group/auto` 的轻、标、重三档跟账户的稀缺度联动。
- 向规则和排期器发「有闲置、快过期的额度」信号。
- 账户卡片上写明它现在处在哪一层。
