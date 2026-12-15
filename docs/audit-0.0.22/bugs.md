# 审计 6：Bug 与健康清单（2026-12-14，分支 paddock/paddock-053d0b）

## 一、检查结果
- `go vet ./...`：根目录和 app/ 都没有 vet 发现（输出里只有 gctrace 噪音）。
- `go test -short ./...`：根目录 53 个包 ok，1 个失败；app/ 23 个包全部 ok。
- 唯一失败：`internal/claudebridge` 的 `TestCloseRemovesRunFolders/print`（`tempdirs_test.go:44`，"folder left after Close: <nil>"）。
  - 单独重跑 `-run` 一次通过，整包 `-count=1` 又跑 2 次，已完成的一次通过，两次都通过（127.7 秒、128.6 秒）。判定为偶发，不稳定。
  - 疑点：`b.Close()` 返回后文件夹还在。可能是关闭过程异步删除，也可能 Close 没等后台读取结束，测试没有等。
  - 另外：claudebridge 整包要 126 秒，比其他包慢很多。
- docs 里已知的不稳定测试（HANDOFF 第 9、98 行）这次没有复现：`TestRunnerFiresDueEventsOnce`（0.0.21 新增，30 次失败 2 次）、`TestNoFreezeHubGone`、quotas `-race`、acp `TestTerminalWatcher`、nodes `TestNodeApprovalsAndModes`、team `TestConsultLate`、quotas `TestJoinedOldHub`。PLAN 的"后端3"里还点名了 `TestThinkingOff`。

## 二、去重后的 Bug 清单

「PLAN」列：是=docs/PLAN-0.0.22.md 已覆盖，部分=只覆盖了一部分，否=没有。

| id | 现象 | 证据 | 严重度 | 区域 | PLAN |
|---|---|---|---|---|---|
| B01 | 中继令牌 15 分钟过期，Hub 被踢后重连，手机跟着断线并重新全量拉取 | 日志 115 条 ERROR `relay refused the hub`（12-12/13/14 各 36/31/48 条 ERROR）；其中 84 条 err 为 `StatusCode(4001)`；`internal/relay/hub.go:205`；`relay/src/token.ts:22` | major | 中继、远程 | 是 H1 |
| B02 | 当天中继消息超过 20000 条上限；设备页提示"额度用完"是错的，中继并没停 | 日志 3 条 WARN `room passed its daily share` count=20001；`relay/src/room.ts:249` | major | 中继、设备页文案 | 是 H2、C |
| B03 | mux 心跳太密（15 秒一次，一次 4 条消息），闲置设备一天 2.3–4.6 万条 | PLAN H2；`internal/mux/mux.go:62`、`remote/client.go:240`、`remote/server.go:409` | major | 远程流量 | 是 H2 |
| B04 | 整份工作区被反复拉取：一次 20–66 个请求，没有增量、没有压缩；对话流式回复时每 200ms 刷新详情 | PLAN H3；`live_session.go:182,264,310`、`live.go:466-598`、`remote/client.go:155` | major | 手机、远程客户端 | 是 H3 |
| B05 | 子 Agent 进入 plan 模式后常要求换回自动模式；团队模式创建时记成旧值，之后不更新（17 个团队都是 `ask`） | PLAN I，实测 30 个对话里出现 ExitPlanMode 或 request_mode；`team_spawn.go:89,162`、`team_delegate.go:172-184`、`agentd/modeswitch.go:458-510` | major | 团队、权限 | 是 I、K |
| B06 | **安全**：总览小组件"全部允许（低风险）"会连模式请求（包括免审批）一起批准；服务端批量批准不检查危险和类型 | `app/nui/overview_widget.go:207-221`；`internal/agentd/approval_batch.go:75-87` | blocker（发布前必须修） | 审批 | 是 A1 |
| B07 | 审批逻辑只整理一半：转派、秘书、通知、计数、模式名各一套；`/routed` 和 `/approvals` 两次请求有竞态；`routed.go` 没接到界面（分支 ui-0022 半成品） | PLAN A2–A8 | major | 审批、界面 | 是 A |
| B08 | 跟进 d：批准列表不显示批准交给了哪个 Agent；批准条缺"Runs in:"一行 | TODO-整修.md:225 | minor | 审批界面 | 是 A2 |
| B09 | 看板漏项目：睡着/停止的 Agent 默认隐藏；按项目筛选只认 TaskID→ProjectID，单独对话、子 Agent、没挂项目的任务被过滤；交接历史折叠把接手的人一起折掉 | PLAN E；`graph/prefs.go:27`、`widgets_board.go:93-97`、`board.go:~140,~686` | major | 看板 | 是 E |
| B10 | 新增菜单："打开文件夹"选完目录只填表单，还要再点"添加"；图上工具栏菜单不认 `NewAt.Pane/Project`，两个入口落点不同 | `newmenu/menu.go:553-604`；`graph/newmenu.go:86,129` | minor | 新建菜单 | 是 B |
| B11 | 非 Hub 端（手机、连远程 Hub 的电脑）显示错误：存储卡片写"本机"、`~` 用了本机家目录、远程 Hub 地址写死 127.0.0.1、手机主机名为空显示 This Mac、只读设备点 localhost 链接打不开、`IsHere` 判断不统一 | `settings/storage.go:35`、`session/filelinks.go`、`deliverables/menu.go:53`、`kit/imageviewer.go:517`、`toolrun.go:192`、`client/live.go:695,359`、`session/forward.go`、`widgets_board.go:105`、`graph/format.go:133` | major | 远程客户端 | 是 D |
| B12 | 缓存没有上限：`sessions/<id>`、`attachments/`、远程 Hub 工作区缓存（`app/wscache.go`）、`agentd.log`、`update.log`；纯客户端启动不跑 `tempfiles.Sweep` | PLAN F | major | 存储 | 是 F |
| B13 | 秘书只复述事实、不做事（简报只列新事件、说明写"你不做事"、工具只读） | PLAN G；`secretary_brief.go:26-70` | major | 秘书 | 是 G |
| B14 | 秘书范围不明：TODO 第 144 行"本来不是看全局的吗"，没有汇报说明 | TODO-整修.md:144（未开始）；报告 `docs/REPORT-秘书范围-0.0.22.md` 工作树里没有，需确认 | minor | 秘书 | 部分（只读工具分支 secretary-0022） |
| B15 | 只有 API 密钥的用户打不开秘书 | TODO-整修.md:260 | major | 秘书 | 是（界面3） |
| B16 | 跟进 a：改思考强度后的重启被记成"一次性提问已回答"，启动原因日志不按会话记 | TODO-整修.md:222；`caller.go` 的 `startReason`/`recentStops` | minor | claudebridge | 是（后端3） |
| B17 | 跟进 b：Claude Code 2.1.346 没有加载 tap，交互模式改思考强度仍要重写一次对话 | TODO-整修.md:223；日志 16 条 WARN `interactive mode stalled on a tool call; the turn runs again as claude -p`（svc=gateway，version=2.1.346，for=1m0s） | major | claudebridge | 部分（PLAN 写"Claude Code 换思考强度不重开一轮"，没提 tap 原因；停住回退为 `claude -p` 日志没有 owner） |
| B18 | 额度休眠：账号 `c…@catvinci.com` 的 `claude-fable-5-2` 因额度休息 2h54m，出现 8 次 | 日志 8 条 WARN `account resting` why=quota | minor（正常行为，但说明需要换号） | 路由 | 是 J（默认直连 + 自动换号） |
| B19 | 睡着的工作目录里有未合并工作，超过上限（13 个 > 12），清理被卡住 | 日志 4 条 WARN `housekeeping: too many sleeping worktrees hold work` count=13 cap=12 | minor | 工作目录清理 | 否 |
| B20 | 向已停止的会话发总线提醒或顾问消息失败 | 日志各 1 条 WARN `bus nudge` / `advisor message`：`session ... is not running; resume it first` | minor | team bus | 否 |
| B21 | 设备断开日志 `read: operation timed out`（手机经局域网直连，10.0.0.178） | 日志 12-14 00:00 `device disconnected`，INFO 级 | minor | 远程 | 部分（H） |
| B22 | `session/files.go` 有并发冲突 | PLAN"后端3"一项 | major | 会话文件 | 是（后端3） |
| B23 | 流式或时间类测试不稳定：`TestRunnerFiresDueEventsOnce`、`TestThinkingOff`（及旧的 `TestNoFreezeHubGone` 等）；新发现 `TestCloseRemovesRunFolders/print` | HANDOFF.md:9,98；本次 claudebridge 失败 | minor | 测试 | 部分（前两个在后端3；`TestCloseRemovesRunFolders` 没有） |
| B24 | 总览截图没拍（组件库弹窗、组织结构选"全部"、1×1/2×2/4×2） | TODO-整修.md:197,262 | minor | 总览 | 否 |
| B25 | 看板整修与 SPEC §0.2"不重画"冲突，U6 要决定保留多少；新建页名字栏没了；从看板添加后离开看板 | TODO-整修.md:50,271,272 | minor | 界面 | 否（等 owner） |
| B26 | iPhone 真机验证、Chrome 真实浏览器没试过 | TODO-整修.md:119,226 | major（发布风险） | 手机、Chrome 扩展 | 部分（商店材料在，没有真机验证项） |
| B27 | "项目直达"入口一直没答；秘书"×"退役、新建任务截止时间、秘书作为总控 | TODO-整修.md:74,75,86,145 | minor | 产品决定 | 部分（截止时间是；总控留到 0.0.23） |
| B28 | 子 Agent 完整记录后端是否存了 | TODO-整修.md:163 | minor | 后端 | 否（留到 0.0.23） |
| B29 | 清理类杂项：本地杂物（`.wrangler/`、`app/app`、`t9.mjs`）、截图测试已提交（`routing/u5shots_test.go`、`quotas/popshot_test.go`）、mygo 补丁要不要提上游 | TODO-整修.md:179,274,276 | minor | 仓库整理 | 否 |
| B30 | 宣传文字和站点 demo 过时（等 v0.1.0） | TODO-整修.md:232 | minor | 市场 | 否 |

## 三、Go 代码里的 TODO/FIXME/XXX
- 全仓共 8 处匹配，**没有一处是真正的待办**：6 处是测试数据或产品文案里的字样（例如默认自动规则文案"取下一件没做完的事"，`app/nui/zh_native_rules.go:48`、`pages/plan/rulelist.go:263`；`claude_test.go:482`、`readonly_test.go:32`、`convui_test.go:76` 的测试输入），另 3 处是注释里对 `docs/TODO-整修.md` 的引用。
- 按包计数：`app/nui` 2、`app/nui/pages/plan` 1、`app/nui/pages/session` 3、`internal/agentd` 1、`internal/native/claude` 1。

## 四、docs 里其他未完成项（TODO-整修.md 摘要）
- 总数：136 项，完成 75，进行中 8，未开始 36，待 owner 定 17。
- 进行中的：未合入分支 `6c17cd06467d`（快照/B3）、`8a06de4e0edd`（看图）；"查剩余没做的整修项"；完成标准"两个模块 vet 和 test 全过、每页三张截图与原型并排"逐页进行。
- 0.0.21 notes 里没有"known issues"一节（只在 TODO 的"0.0.21 跟进 a–d"里）。`release/` 不在 git 里，在主仓库根目录读取。
- REPORT-边角.md 是状态规则说明，没有未决 bug；REPORT-branches-0.0.21.md 是分支整理，没有待办 bug。

## 五、日志 ERROR/WARN 前几名（12-12 到 12-14，共 148 条 ERROR+WARN）
| 次数 | 级别 | msg | 含义 |
|---|---|---|---|
| 115 | ERROR | relay refused the hub | 中继令牌过期被踢（见 B01），约每 15 分钟一次 |
| 16 | WARN | claude bridge: interactive mode stalled on a tool call; the turn runs again as claude -p | 桥接的交互模式 1 分钟内无进展，退回一次性模式（B17） |
| 8 | WARN | account resting | 账号额度用完，休眠约 3 小时（B18） |
| 4 | WARN | housekeeping: too many sleeping worktrees hold work | 13 个 > 上限 12（B19） |
| 3 | WARN | relay: room passed its daily share | 当天超 2 万条（B02） |
| 1 | WARN | bus nudge | 目标会话没在运行（B20） |
| 1 | WARN | advisor message | 同上（B20） |
- 只有 7 种消息；各日 ERROR/WARN：12-12 36/11，12-13 31/16，12-14 48/6。

## 六、建议的优先级
1. B06（安全，blocker）要在 0.0.22 发布前修，PLAN 已列为 A1。
2. B01–B04 的中继流量问题一起做（PLAN H）。日志里的 115 次踢线是现成的验收数据。
3. B17（交互模式卡住）和 B19、B20 没有人负责，建议补进后端3。
4. B23 的 `TestCloseRemovesRunFolders` 建议让测试等 Close 完成，或在测试里重试。
