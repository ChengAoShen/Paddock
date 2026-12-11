# 计划

只写还没做的与当前已定路线。Paddock 是什么、怎么工作，见 [CONCEPTS.md](CONCEPTS.md) 和它链接的各页。旧版规划归档在 [archive/](archive/)，已完成并发布的 `v0.0.15` 执行记录见 [PLAN-0.0.15.md](PLAN-0.0.15.md)。

总原则：**Be the boss, not the supervisor（不需要人工管琐事也很好用）**。**代码按整骨与功能域稳步推进，与版本号解耦**——何时发版由稳定节点决定，不再为了赶版本号往脆弱骨架上硬塞新功能。

## 做事的红线

- **先写设计、不变量与反例红线，再写第一行代码**：每块改动前先明确「全链路经过哪几处」与「绝对不能发生的事」，避免局部单测通过但真实场景炸锅。
- **单一真相源**：同类能力（媒体/SVG 解码、表单同步、链接路由、额度格式化、程序能力表、「需要我」队列）全仓只保留一份实现，禁止页面包自己另写第二套。
- **严格审查**：派队友协助时显式指定模型（绝不留空掉进黑箱自动路由），合入前逐文件审阅 diff + 核查全链路同类入口 + 跑通 `go vet` / `go test -race` / `app` 测试。

---

## 第一阶段：整骨与护栏（先换掉最易生 Bug 的底座，再加新功能）

### 整骨 A：UI 状态层与公共渲染层重建（Layer 5 `app/nui`）
- **消灭页面包级全局变量**：将 `app/nui/pages/` 下散落的 161 个包级 `var` 收进挂在 `App` / `Page` 生命周期上的显式状态容器（切 Hub、重连、切设备一键清干净）。
- **公共原语唯一化**：
  - 统一图片/SVG/媒体解码入口（把 `app/nui/pages/session/files.go` 的 `DecodeBitmap` 迁到公共 `nui` 解码层，与 `deliverables` 共用 `ui.DecodeImage`，根治对话内联 SVG 变灰框）；
  - 统一表单同步（`FormSync`）、链接路由、弹窗/抽屉开关闭环组件。
- **拆分千行巨型 UI 文件**：将 `approvals.go`、`nodes.go`、`items.go`、`nav.go`、`view.go`、`seatpick.go` 按「状态 / 布局 / 绘制」拆清。
- **CI 护栏**：在 `app/nui/layers_test.go` 守卫禁止 `app/nui/pages/` 新增包级可变全局变量，并追踪大文件上限。

### 整骨 B：拆解上帝对象与修发布竞态（Layer 2–3 `internal/team`, `internal/agentd`, `.github/workflows`）
- **拆 `internal/team.Hub`**：参照 `deliverablesSvc` 拆出独立子服务 `secretarySvc`、`reviewSvc`、`splitSvc`，`api.go` 按域拆清。
- **拆 `internal/agentd.Manager`**：将审批队列/规则、会话生命周期与掉线恢复、节点转发拆成独立子模块。
- **修 `release.yml` 1 秒竞态**：查 `CI` 状态为 `missing` 时等待重试 60 秒再失败，防止同时推 `main` 和 tag 时误报。

---

## 第二阶段：6 大功能域分类落位（每域独立边界，随时可切稳定节点发版）

### 域 1：路由、Prompt Cache 与异构额度大脑（Layer 1 `internal/gateway`, `internal/pool` + Layer 3 规划视图）
- **核心红线**：开工前选定、开工后死守 Prompt Cache、同程序原生亲和优先、绝不静默打爆紧上限模型。
- **强粘性护缓存**：删掉 `route.go` 中「强弱排名覆盖粘性」的逻辑；会话第 1 轮落地 `(模型, 账号)` 后全程锁定，仅报错/耗尽（≥98%）时切换；只有独立无状态杂务（起标题/压缩/摘要）分流去轻模型。
- **同程序亲和（Harness Affinity）**：Codex 默认走 Codex 原生主力（`sol` 等），Claude Code 走 Claude 主力（`sonnet`/`opus`），Antigravity 走 Gemini 主力（`neon`/`pro`）；跨厂商借额度仅作为显式选择或 Fallback。
- **四层成本阶梯 + 硬保护阀**：快过期周期订阅（按「剩余额度 ÷ 距重置小时数」打分；**拿不到精确重置时间的账户降级不参与快过期加权**）→ 闲时折扣（[QUOTAS.md](QUOTAS.md) 时段系数）/常规周期订阅 → 按量 API / 超额 Credits → 本地模型；周窗 ≥85% 自动保护阀；顶级稀缺模型（`fable`/`mythos` 等）默认隔离出自动首选；低阈值并发错峰（活跃会话差 ≥2 即分散）。
- **策略与 Group 重排**：订阅页/路由页两套策略合并为路由页唯一 4 选 1（智能省额度 / 均匀续航 / 严格顺序 / 轮询）；内置组与自定义 Group 改为「主力候选 + 备用 Fallback + 护栏开关 + 当前落点实时预览」。
- **Bot 实时余量视图 + 捡漏信号**：给主控 / 综合 Bot / `delegate` 暴露池子实时余量摘要（开工前选型），并向 `internal/workflow` 和排期器发出「闲置快过期额度」信号。

### 域 2：统一「需要我（`Attention`）」分诊中枢（Layer 3 `internal/team` + Layer 4 `app/client` + Layer 5）
- Hub 统一生成单一 `Attention` 队列，只放 4 类真正要老板拍板的事：高危审批、解不了的冲突/缺材料/阻塞、赶不上截止预警、成品验收/待回复。
- 看板右栏、Graph 气泡、侧栏红点、手机与通知全部切换消费这一份。

### 域 3：界面收口与交互整理（Layer 5 `app/nui`）
- **订阅并入「额度与路由」页**：流向图最右列账户原地展开管理（显示当前成本层级与重置时间），无流量账户不变淡，底部放「＋ 添加订阅」；手机版流向图收成摘要、账户置顶；`/quotas` 重定向到 `/routing`。
- **全界面开关闭环与入口大整理（桌面 + 手机）**：逐页、逐面板、逐弹窗/抽屉排查——每个功能能否顺手打开且有明确关闭/返回方式、去掉多头重复入口和过深嵌套，产出核查清单并补交互回归测试。
- **侧栏精简为 7 项**：总览、日程、对话、Graph、交付物、额度与路由、资料库（规则和机器收进设置）。

### 域 4：审查、回退安全与对外分享（Layer 3 `internal/team`, `internal/worktree` + `relay/` + Layer 5）
- **Diff 逐行批注**：行内增删改批注，一次汇总发给对应 Agent。
- **检查点回退前内容预览**：回退前展示将被撤销的文件清单、增删行数与 diff 预览，确认后再回退。
- **交付物安全对外分享链接**：经中继生成带过期时间、可选访问码、可撤销的对外分享链接。

### 域 5：总览工作台、日程与按时交付（详见 [PLAN-总览与日程.md](PLAN-总览与日程.md)）
- **守住本体**：日程是规则引擎的一种「何时」（`deadline`），排期器是订阅池扩展，总览是 Workspace 的一层分诊显示，绝不另建脱离团队和 Graph 的任务系统。
- `internal/store` 新增 `Event` 表并透传 `event_id`；`internal/workflow` 新增 `deadline` 触发；项目主页落 `.paddock/MEMORY.md`。
- 新增 `internal/planner` 排期器：结合域 1 额度大脑在空闲/快过期窗口提前开工、留验收缓冲，赶不上截止提前进域 2 `Attention` 预警。
- 新增 `/home` 分诊优先总览（综合 Bot、固定「需要我 + 今天」、正在跑、新交付物、项目卡片、底部状态栏；先放开关后试用）与 `/schedule` 日程周历页。

### 域 6：移动端补齐、浏览器扩展与储备项
- **手机端收尾**：手机端总览单列 + 遗留 6 项（大标题收起、Android 跟随系统字号与主题标签栏颜色、相机权限赋予后扫码页刷新、真实空看板引导与 Android 配对引导、iPad 布局、手机看 PDF/本地 loopback 解密代理）。
- **浏览器扩展升级**（`internal/browser`）：受控页边框、「停止」按钮、点击效果、可选模拟真人操作。
- **全平台压测与文档演示同步**。
- **远期储备**：备用 Hub 自动接替、Claude Code 自带顾问与 Paddock 顾问并存评估、Hermes Agent MCP、Codex ACP 适配器上游修复跟踪。

## 不做
- 在对话里内联预览 HTML（owner 决定不做）。
