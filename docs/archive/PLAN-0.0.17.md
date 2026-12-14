# 计划（0.0.17 周期，已归档；现行计划见 ../PLAN.md）

只写还没做的与当前已定路线。Paddock 是什么、怎么工作，见 [CONCEPTS.md](CONCEPTS.md) 和它链接的各页。

已完成并发布的阶段文档已归档至 [archive/](archive/)：
- `v0.0.15` 执行记录：[archive/PLAN-0.0.15.md](archive/PLAN-0.0.15.md)
- `v0.0.16` 整骨与 6 大功能域（路由与护缓存、统一 `Attention`、订阅并入额度与路由、审查预览/批注/外链分享、`/home` 总览与 `/schedule` 日程排期、专用 Chrome 受控层与移动端收尾、全局一键休眠与 Graph 默认隐藏休眠节点）：[archive/PLAN-总览与日程-2026-12.md](archive/PLAN-总览与日程-2026-12.md)
- 早期历史规划：[archive/PLAN-旧版.md](archive/PLAN-旧版.md)
- 2026-12-12 整修计划（目标与面板决定已进 [SPEC-界面.md](SPEC-界面.md)，当前批次见 [PLAN-0.0.20.md](PLAN-0.0.20.md)）：[archive/PLAN-整修.md](archive/PLAN-整修.md)
- 界面目标 v2（背景，已被 SPEC 取代）：[archive/DESIGN-界面目标-v2.md](archive/DESIGN-界面目标-v2.md)

总原则：**Be the boss, not the supervisor（平时不用管琐事，想管时一手掌控）**。代码推进与发版解耦，先写不变量与红线，再写第一行代码；单一真相源；合入前逐行审 diff 并全量验证。

---

## 当前周期：5 大模块（面向 `v0.0.17` — 已全部实现并验证，待发版确认）

### 模块 1：Chrome 日常浏览器 MV3 扩展 + `Paddock` 标签组 + CDP 透明桥接（已完成）
- **目标**：免重新登录、复用日常 Chrome 的 Cookies 与登录态，同时把 AI 控制的标签页严格隔离在专属彩色 Tab Group 里。
- **硬红线与不变量**：
  - **严格标签组隔离**：扩展使用 `tabGroups` API 创建并维护蓝色 `Paddock` 标签组；Agent **只能列举、查看和操作 `Paddock` 标签组内的标签页**，组外用户隐私标签页对 Agent 完全不可见、不可操作。
  - **显式授权入组**：Agent 新开的标签页自动进入 `Paddock` 组；用户日常已登录的页面只有在扩展弹窗中主动点「加入 Paddock 组」后才移入该组接受控制。
  - **强认证回环桥接**：本地 WebSocket 桥接仅监听 `127.0.0.1`，强制校验每安装随机 32 字节配对 Token + `chrome-extension://` Origin，拒绝任何普通网页跨站连接。
  - **急停与可视化**：受控页注入 Shadow DOM 蓝色边框 + 点击波纹 + 页内「停止」按钮；点击页内 / 扩展弹窗 / Paddock App 任一「停止」，立刻 `chrome.debugger.detach` 组内所有标签页并将标签组切为灰色 `Paddock (Stopped)`，后续 MCP 工具调用全部被拦截直到恢复。
  - **全 Agent 零改动兼容**：`internal/browser/extbridge.go` 将扩展的 `chrome.debugger` 通道透明封装为标准回环 CDP 端点（`/json/version`、`/json/list`、`/devtools/page/<tabId>`），Claude Code / Codex / Antigravity / OpenCode 通过既有 Playwright MCP 直接驱动；浏览器页支持在「日常 Chrome（扩展接管）」与「专用独立 Chrome」之间一键切换，并提供一键释放扩展目录 + 拉起 Chrome 安装引导。

### 模块 2：上下文占用与 Prompt Cache 命中分析（已完成）
- **目标**：与 `v0.0.16` 的强粘性护缓存形成可观测闭环，一眼看出缓存命中率、省了多少 Token，以及上下文里到底是什么（对话正文 / 工具调用与输出 / 思考与附件）撑满了窗口。
- **落点**：`app/client/context_stats.go` + `app/nui/pages/session/context_card.go`（会话 Changes 侧栏可折叠分析卡片，零额外网络轮询，展开时按需计算，工具占比超过 50% 时温和提示可压缩上下文）。

### 模块 3：快过期闲置额度主动提醒（已完成）
- **目标**：把 `v0.0.16` 后端已有的 `IdleExpiring` 信号接到前端，避免订阅额度悄悄清零浪费。
- **落点**：`app/nui/pages/home/quota_nudge.go`（严格以网关 `IdleExpiring` 为单一真相源，在 `/home` 顶部展示温和提示条，提供一键跳 `/schedule` 或 `/new`，支持本次会话关闭不轰炸）。

### 模块 4：配置一键导入（CC Switch / Claude Code / Codex）（已完成）
- **目标**：降低新用户与老用户的配置迁移成本。
- **硬红线**：严格只读扫描本机已有配置（CC Switch、`~/.claude/settings.json`、`~/.codex/config.toml` 与 `auth.json`），**绝不修改或删除原工具文件**；预览接口绝不返回明文 Key 且过滤本机回环地址；用户勾选确认后原子写入 Paddock 网关配置。
- **落点**：`internal/gateway/import_external.go` + `app/client/import_external.go` + `app/nui/pages/routing/import_external.go`（「从其他工具导入…」弹窗）。

### 模块 5：高频工作流闭环收口（已完成）
1. **秘书 Bot 结构化确认卡片**：`app/nui/pages/home/confirm.go` 在 `/home` 秘书 Bot 输入栏识别中英文结构化日程与周期规则请求，弹出内联确认卡片（标题、时间/Cron、项目一目了然，支持 Escape 取消或改为直接发给 Bot），点「确认创建」才调用 `CreateEvent` / `SaveAutoRule` 落库。
2. **Graph 右键「完成后自动执行…」快捷建规则**：`app/nui/pages/board/graph/node_actions.go` 预填当前 Agent 作为 `WhenDone` 触发源，一键跳到 `/rules` 编辑器。
3. **检查点回退可选「同时开启新会话（清空 Agent 上下文）」**：`app/nui/pages/session/rewind.go` + `internal/team/ops.go`（新增 `how="fresh"` 零历史交接），默认不勾选；勾选后先恢复文件，再在原工作树开启全新会话并清空旧上下文。
4. **跨机器成员分支自动推送与拉取合并**：`internal/worktree/merge.go` 新增带护栏的 `PushBranch`/`FetchBranch`（只允许 `paddock/*` 且绝不触碰受保护/默认分支），`internal/team/automerge.go` 在合并远程节点 `paddock/*` 分支前自动拉取再执行合并。

---

## 远期储备（按需排期，本周期不做）

- **上游 `mygo` 协同项**：Android 跟随系统字号缩放、Android 原生 Material 底部栏深浅色主题换色。
- **分布式与企业增强**：备用 Hub 自动接替、节点连入走 WebSocket 穿透纯 HTTP 代理、SSH 反向隧道复用网关、局域网共享按客户端独立 Key 与限额。
- **低频扩展项**：嵌套分组与小模型意图路由、网关 JS 中间件、OTLP 导出、WebDAV/S3 同步、Docker 镜像、WSL 内 Agent、Claude Code 自带顾问评估、Hermes Agent MCP、Codex ACP 上游修复跟踪。

## 明确不做
- 在对话里内联预览 HTML（owner 决定不做）。
