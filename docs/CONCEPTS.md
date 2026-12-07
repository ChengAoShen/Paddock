# Paddock 产品概念与界面规划

> 本文把讨论过的产品决定全部定下来：概念模型、使用流程、每个界面、视觉规范、对话操作、交付物、终端模式、Agent 安装、工具层、手机接入、路线图。
> 架构与功能清单见 [PLAN.md](PLAN.md)，分布式见 [DISTRIBUTED.md](DISTRIBUTED.md)，额度见 [QUOTAS.md](QUOTAS.md)。

一句话：**Paddock 是统一的 Agent 工作面板**。所有机器上的所有 Agent，在一个面板里像一支团队一样工作；所有订阅放进一个池子。

---

## 1. 概念模型

```
工作区（= 一台 Hub，通常是主电脑）
├── 项目（一个代码仓库；可以在多台设备上各有一份检出）
│   └── 任务（一件要做成的事：一个需求、一个 bug）
│       └── 团队（这个任务的 Agent 们，可以只有一个）
│           └── Agent 会话（某个 Agent 程序 + 模型 + 设备 + worktree）
│               └── 子 Agent（Agent 自己开的，如 Claude Code 的 Explore / 子任务）
└── 全局资源（所有项目共用）
    ├── 订阅与 Key（账号池，凭证只在 Hub）
    ├── Agent 程序（Claude Code、Codex、Antigravity CLI、OpenCode……，每台设备各自安装）
    ├── 设备（本机、SSH 主机、主动连入的节点、手机/客户端）
    └── Library（指令、MCP、Skills，同步到每个 Agent）
```

- **一个任务默认一个 worktree 分支**，团队里每个写代码的 Agent 再各开一个子 worktree；只读的 Agent（评审、调研）共用任务的 worktree。
- **Agent 会话与设备绑定**：会话跑在哪台机器的 agentd 里就一直在那里，客户端断开不影响。
- **模型与 Agent 解耦，统一走网关**（同 magpie）：所有 Agent（包括 Claude Code）都经网关，任何 Agent 都能用池子里的任何订阅和模型；Claude Code 也不例外：它的请求和其他 Agent 一样进 Claude 账号池（多账号、额度窗口、用完换号），不再原样透传。远程控制由 Paddock 自己的手机端负责，不依赖各家官方的 Remote Control；个别会话可以选"直连"（`--direct`）。

## 2. 使用流程

### 2.1 首次启动（引导，约 1 分钟）
1. **欢迎**：选"这台电脑做 Hub"（默认）或"加入已有的 Hub"（扫码 / 输入配对码）。
2. **发现订阅**：自动读取本机已有的登录（Codex、Copilot、Claude Code、Antigravity、Kimi……）和环境变量里的 Key，列出来勾选加入池子；可从 CC Switch / magpie 配置导入。再提供"添加订阅或 Key"入口（厂商预设，填 Key 即用）。
3. **发现 Agent**：检测已安装的 Agent 程序和版本；没装的显示"一键安装"。
4. **第一个项目**：选一个本地仓库（或克隆一个 URL）。
5. **试一下**：直接进入"新建任务"，预填一个示例。

### 2.2 日常
- 打开就是**团队看板**：所有进行中的任务和 Agent 状态、待审批、额度条。
- 新建任务 → 选团队模板（单 Agent / 主控 + 工作 Agent / 多模型各做一版）→ Agent 开工 → 审批 → 看交付物 → 合并分支或打开 PR。
- 手机：收到审批推送 → 一键批准；随时看进度、给某个 Agent 发消息、贴截图。

## 3. 界面清单

桌面窗口结构（所有页面共用）：左侧浮动玻璃侧边栏（工作区 / 项目 / 任务 / Agent 列表、设备状态）；顶部玻璃工具栏（标题、视图切换、搜索 ⌘K、新建任务）；中间是实底内容区；右侧可收起的检查器（审批、团队消息、详情）。

| # | 界面 | 主要内容 |
|---|---|---|
| 1 | **团队看板**（首页） | 三种视图：关系图（Agent 节点 + 消息连线 + 子 Agent 小卡片）、时间线（每个 Agent 一条泳道）、看板列（排队 / 运行 / 等待审批 / 完成）。右侧审批队列和团队消息流；底部额度条 |
| 2 | **会话详情** | 左：团队树（主控 → 工作 Agent → 子 Agent）。中：对话（消息、思考折叠、工具调用卡片、子 Agent 折叠卡、内联交付物预览）、输入框（粘贴图片、拖文件、@队友、/命令、模型切换）。右：改动文件、diff、检查点、用量。顶部操作：Fork、拆分、交接、回滚、在终端打开 |
| 3 | **新建任务 / 组队** | 描述需求（可贴图）→ 项目和分支 → 团队模板 → 每个成员选 Agent 程序，模型 / 设备 / 权限默认取该 Agent 的默认设置，可临时改 → 权限模式（每步询问 / 自动编辑 / 全自动）→ 开始 |
| 4 | **交付物** | 当前任务（或全部）的产出：截图、页面、PDF、报告、diff、生成的图片；网格 + 查看器；版本历史；"发给某个 Agent"、"发布为分享链接" |
| 5 | **终端模式** | 某个 Agent 的原生 TUI 全屏（xterm.js）；顶部仍有 Paddock 的状态条和审批提醒 |
| 6 | **订阅与额度** | 每个订阅 / Key 一张卡：官方 logo、套餐、窗口进度（5 小时 / 周 / 月 / 余额）、冷却原因、成本；筛选（订阅 / 国内 Coding Plan / 按量 / 本地）；添加入口 |
| 7 | **路由与分组** | 分组列表、成员拖拽排序、策略（smart / order / rotate / usage / pace）、别名；实时路由日志（每个请求去了哪个账号、为什么） |
| 8 | **Agent 程序** | 每台设备上的 Agent：版本、是否支持 ACP、接线状态（经网关 / 直连、用什么模型）、一键安装 / 更新 / 还原配置；**每个 Agent 的默认设置**（默认模型、权限模式、推理强度、运行设备，例如 Claude Code 用 opus、Codex 用 gpt-6.2-sol）；Profiles |
| 9 | **设备** | Hub、SSH 主机、节点：在线状态、agentd 版本、负载、上面跑的 Agent；添加 SSH 主机、生成配对码、吊销设备、设备权限 |
| 10 | **Library** | 指令、MCP 服务器、Skills、子 Agent 定义：写一次，勾选同步到哪些 Agent；预览每个 Agent 实际拿到的文件 |
| 11 | **设置** | 外观（浅 / 深 / 跟随系统）、隐私遮罩及遮罩记录、通知、快捷键、网关监听与局域网共享、备份同步、关于 |
| 12 | **命令面板 ⌘K** | 跳转任务 / 会话、新建任务、切换模型、批准全部、搜索对话 |
| 13 | **引导** | 见 2.1 |

**手机端**（同一套代码，按屏幕重排，底部标签栏）：
1. **看板**：任务卡片列表 + Agent 状态，点进去是简化的关系图。
2. **审批**：待批卡片（命令 / 改动 diff 摘要），左右滑批准 / 拒绝，"总是允许"。
3. **会话**：对话流，能发消息、拍照或贴截图、@Agent；交付物在对话里直接看。
4. **额度**：每个订阅的窗口进度。
5. **我的**：设备、配对、通知设置。

## 4. 视觉规范

> **最高规则：界面严格按第一版设计稿做**，即 `design/mockups/` 里的 Main（团队看板）、Session（会话详情）、Quota（订阅与额度）。布局、玻璃材质、组件样式、间距、圆角、字号、强调色切换都和设计稿一致。**唯一的区别是背景**：不用设计稿里画上去的彩色光斑，改为透出真实桌面（系统允许时），或者用柔和的 CatVinci 色系环境背景。下面的细则如果和设计稿冲突，以设计稿为准。

**样式管理**：主题模块统一定义设计令牌，包括材质（`.glass`、`.chip` 及其深色版本）、圆角、间距、字号、状态色，所有组件都从这里取值。强调色可以由用户选择，选项和设计稿一致：蓝 `#0a64d8`（默认）、紫 `#5e5ce6`、绿 `#30a46c`、橙 `#d97757`，另加 CatVinci 藏青。界面默认中文（跟随系统语言），也提供英文。

目标：**和 macOS 26 / iOS 26 的原生 App 一样精致的 Liquid Glass**，配色用 CatVinci 家族。原则是"玻璃要华丽，内容要清楚"。

**玻璃层（导航和控件，浮在内容上面）**
- **侧边栏是悬浮的玻璃面板**：距窗口边缘 8–10px，大圆角（约 18–22px，和窗口圆角同心），用 MyGo glass 插件的真玻璃，边缘有高光和折射。
- **工具栏不是一条横栏**，而是成组悬浮的玻璃胶囊：视图切换、搜索、"新建任务"（带强调色的玻璃按钮）。
- **检查器**（审批、团队消息）、弹出菜单、审批浮层、命令面板也都是悬浮玻璃；手机上是离底边有间距的悬浮玻璃标签栏，以及内容可以滚到下面的玻璃导航栏和大标题。
- **玻璃按外观着色**：浅色模式下叠一层厚的浅色调，深色模式下叠深色调，所以不管下面是什么壁纸或内容，玻璃上的文字都清楚；文字用系统标签色，正文对比度不低于 WCAG 4.5:1。
- **交互**：悬停或按下时玻璃会发亮、变形；视图切换、浮层弹出用弹簧动画，从触发它的位置长出来；内容滚到玻璃下面时边缘渐隐。

**内容层**
- **内容延伸到玻璃下面**：看板和列表滚到侧边栏、工具栏下面时，透过玻璃能看到模糊后的内容颜色。
- **画布可以有颜色**：团队看板（关系图、时间线）有柔和的环境背景，是 CatVinci 色系的暖奶油底色，带一点藏青和金色的晕染，活跃的 Agent 节点附近有淡淡的厂商色光晕，让上面的玻璃有东西可以折射。设置里有"环境背景"开关，默认开。
- **列表和表单保持中性**：浅色模式 `#ffffff` / `#f5f5f7`，深色模式 `#1c1c1e` / `#2c2c2e`。
- **卡片不透明**：圆角和外层容器同心，阴影柔和、有层次，加 1px 细边框；状态用带颜色的小标签；运行中的 Agent 节点有轻微光晕。

**颜色与字体**
- **强调色**：CatVinci 藏青 `#1d2b3a`（深色模式用奶油 `#f7f2e8`），金色 `#a88d5e` 只做少量点缀。
- **状态色**：运行中绿 `#30a46c`、等待审批橙 `#ff9f0a`、出错红 `#e5484d`、完成灰；都同时配文字或图标。
- **字体**：系统字体（SF Pro / 苹方 / Segoe UI），代码用 SF Mono / JetBrains Mono。
- **图标**：厂商和 Agent 一律用官方 logo（LobeHub 图标库）；界面图标用 SF Symbols 风格。
- **密度**：桌面偏紧凑（列表行高 28–32px），手机按 44pt 触控尺寸。

## 5. 对话操作

所有操作都建立在两样东西上：**统一会话树**（每条消息有父节点，分叉不丢历史）和**文件检查点**（每轮结束 agentd 自动把工作区快照到 `refs/paddock/checkpoints/<会话>/<n>`，不碰用户的 index 和 HEAD）。

| 操作 | 含义 | 做法 |
|---|---|---|
| **Fork（分叉）** | 从某条消息开一条新支线，原会话不动 | 复制到该消息为止的历史 + 该点的文件检查点 → 新 worktree → 新会话（可换 Agent / 模型） |
| **拆分** | 做到一半，把剩下的工作分给两个 Agent | 选中待办里的几项 → 各开一个 Fork，分别交代"你负责 X"；原会话变成主控，自动建团队 |
| **交接** | 换一个 Agent / 模型接着做 | 完整历史（能 `session/load` 的直接导入）或摘要接力（便宜模型写交接单），见 PLAN.md 3.3 |
| **回滚** | 回到某一轮之前，代码和对话一起回去 | 恢复该轮的文件检查点 + 会话树指针移回去；被撤销的支线保留可找回 |
| **合并** | 把多个分支 / 多版方案合成一个 | 选两个会话 → 主控 Agent 比较 diff 并合并到任务分支，冲突交给人或主控处理 |

**Agent 自带的命令照常可用**：Claude Code 的 `/btw`、子 Agent、`/compact`、斜杠命令和 Codex 的命令通过 ACP 的 `available_commands` 显示在输入框的 `/` 菜单里，原样转发；Agent 自己开的子 Agent 显示在团队树里。终端模式下所有原生功能都在。

## 6. 交付物与 Artifacts

Agent 的产出不只是代码。用户需要看图片、看页面、开 PDF、看报告。

- **怎么产生**：Agent 调用 `paddock` 工具 `present(path | url, title)` 主动交付；或 Paddock 自动识别（工具调用写出了 `.png/.pdf/.html/.md`、截图工具的结果、diff）。全部进 Hub 的附件库（按哈希去重，记录来源会话和版本）。
- **怎么看**：

| 类型 | 查看器 | 实现 |
|---|---|---|
| 图片、截图 | 图片查看器，缩放、对比两版 | Web |
| PDF | 页面层用 pdf.js 显示；桌面可"用系统预览打开" | Web |
| Markdown / 报告 | 页面层渲染 | Web |
| 代码 / diff | 页面层代码视图，语法高亮，左右或行内对比 | Web |
| HTML 页面、可交互原型 | 页面层里的沙箱 iframe（禁止访问本地文件，网络可选） | Web |
| 视频、音频 | 系统播放器（videoplayer 插件） | 原生 |
| 其他文件 | 系统快速查看 / 用默认程序打开 | 系统 |

- **版本**：同一路径多次交付形成版本，可以对比。
- **流转**：交付物可以 `share` 给其他 Agent（例如"把这张截图给前端 Agent 看"），也可以一键"发布为分享链接"（经中继或你自己的域名，默认私有）。
- **手机上**：交付物在对话流里内联显示，点开全屏。

## 7. 终端模式

有些时候需要 Agent 的原生界面：它独有的 TUI 功能、登录流程、调试。终端模式就是把某个 Agent 的原生 TUI 原样搬进 Paddock。

- agentd 在 PTY 里启动 Agent（Windows 用 ConPTY），客户端用 MyGo 的 terminal 插件（Ghostty 的终端模拟器）显示；远程设备的 PTY 字节流经同一条通道传过来。
- 同一个会话可以在"对话模式"（ACP，结构化）和"终端模式"之间切换：能恢复会话的 Agent 切换时用 resume 接上同一段对话。
- 也可以开普通 shell（在任务的 worktree 里），方便自己动手。
- 手机上终端模式只读 + 简单输入。

## 8. 客户端架构与热更新

一套代码出五个平台：用 MyGo 最新版（2026-12），桌面（macOS / Windows / Linux）和手机（iOS / Android）共用。

**分层**：
| 层 | 用什么 | 内容 | 怎么更新 |
|---|---|---|---|
| 原生外壳 | MyGo 原生 UI（Go，GPU 绘制）+ glass 插件 + sfsymbols | 窗口、侧边栏（Liquid Glass）、工具栏、手机标签栏、菜单、托盘、通知、终端（terminal 插件，内置 Ghostty 的 libghostty-vt）、扫码配对（camera 插件）、推送（push 插件） | 桌面：MyGo Updater 签名增量更新；手机：应用商店 |
| 页面 | Web 前端（TypeScript + Vite，MyGo 生成的类型化 IPC 调 Go），嵌在原生外壳里 | 团队看板、会话、新建任务、交付物、订阅与额度、路由、Agent 程序、设备、Library、设置 | **热更新**：签名的页面包，下载后立即生效 |
| Go 核心 | 同一个二进制 | 与 Hub / agentd 的连接、Noise 加密、本地缓存（sqlite 插件）、热更新器 | 跟随外壳更新 |

为什么这样分：外壳用原生，系统材质、终端、扫码、推送都是真原生，启动快、内存小；页面用 Web，一套代码同时适配桌面和手机，还能热更新。MyGo 支持把网页嵌进原生界面，并在网页上方显示原生的玻璃菜单和弹层（见其 `examples/liquid-glass`、`embed-webview`）。HTML 交付物也在页面层里用沙箱 iframe 显示。

**热更新**（页面层）：
- Hub 或 catvinci 的下载域名发布 `pages-<版本>.zip` + 清单（版本、要求的最低外壳版本、SHA-256、Ed25519 签名）。
- 客户端启动时和每隔一段时间检查；下载 → 校验签名 → 解压到新目录 → 下次打开页面（或用户点"立即更新"）时切换；由 `mygo.Protocol.Handle` 从当前目录提供页面。
- 保留上一版；新版启动失败或白屏（页面 10 秒内没上报"就绪"）自动回滚。
- 分渠道：stable / beta；可按设备灰度。
- 合规：iOS 和 Google Play 都允许下载在 WebView 里运行的网页代码，但不允许下载原生代码，所以 Go 和原生外壳的更新在手机上走应用商店；桌面上外壳也能用 MyGo Updater 自动更新（签名 + 增量 + Sparkle 式更新窗口）。

**手机端的 Agent 能力**：手机只是客户端，Agent 都在桌面 / 服务器的 agentd 里跑；手机通过局域网、Tailscale 或 Cloudflare 中继连到 Hub。

**风险**：MyGo 的移动端和 glass 插件较新，M1 第一周做原型验证（侧边栏玻璃 + 嵌入页面 + iOS / Android 真机 + 热更新切换）。

## 9. Agent 程序与一键安装

支持的 Agent（按优先级）：

| Agent | 接入方式 | 备注 |
|---|---|---|
| Claude Code | ACP 适配器（`@agentclientprotocol/claude-agent-acp`） | 经网关，请求进 Claude 账号池（`--direct` 直连） |
| Codex CLI | ACP 适配器（codex-acp） | 已用真实账号跑通网关 |
| **Antigravity CLI**（`agy`） | 原生 ACP：`agy acp` | Google 个人订阅已从 Gemini CLI 切到它 |
| OpenCode | 原生 ACP | |
| Qwen Code | 原生 ACP | |
| Kimi CLI | 原生 ACP | |
| GitHub Copilot CLI | 原生 ACP | |
| DeepSeek 原生 Agent（DeepSeek TUI 等） | 按其支持情况 | 社区项目，取使用最广的 |
| Goose、Crush、Factory Droid | 原生 ACP | |
| Gemini CLI | 原生 ACP | 旧版，保留兼容 |

- **一键安装**：每个 Agent 在每个平台的官方安装方式（npm、brew、官方脚本），在"Agent 程序"页点安装，显示实际执行的命令；远程设备上由 agentd 执行。
- **登录**：需要登录的 Agent 在终端模式里打开它自己的登录流程；登录后 Paddock 自动发现凭证加入池子。
- **接线**：`paddock use <agent> <模型>` / 界面里选模型 → 原子改写该 Agent 的配置、留备份、可一键还原。

## 10. 工具层：注入每个 Agent 的 `paddock` MCP

| 类别 | 工具 | 作用 |
|---|---|---|
| 团队 | `list_teammates` | 队友：角色、Agent、模型、状态、设备 |
| | `send_message(to, text, attachments)` / `read_inbox` / `wait_for_message` | 队友之间、和人之间发消息 |
| | `delegate(task, to?, agent?, model?, device?)` | 派活给队友或新开一个 Agent（任意厂商、任意设备） |
| | `ask(capability, question)` | **按能力求助**：例如"让最擅长前端的看一下"、"找个能看图的模型描述这张图"，Paddock 选合适的 Agent / 模型回答 |
| | `report(status, summary)` | 汇报进度 / 完成，更新看板 |
| 交付 | `share(path or snippet, to)` | 把文件、diff、截图发给队友 |
| | `present(path or url, title)` | 交付给人看（进交付物页、推送到手机） |
| | `publish(path)` | 发布为分享链接 |
| 能力借用 | `generate_image(prompt, size, refs)` | 生成图片：用池子里能画图的订阅（如 ChatGPT / Codex 的图片生成、Gemini、国内图像模型） |
| | `web_search(query)` / `web_fetch(url)` | 给不会联网的模型加搜索 |
| | `screenshot(url or app)` | 截图页面，供 Agent 自己验证前端 |
| | `vision(image, question)` | 让不支持图片的模型借用视觉模型看图 |

## 11. 手机接入

- **配对**：Hub 显示二维码，手机扫码交换设备公钥（Noise 协议），之后每台设备单独授权、可吊销、可限权限。
- **连接顺序**（自动选最快的）：同一局域网直连（mDNS）→ Tailscale 等私网（检测到就用）→ **中继：Cloudflare Worker + Durable Objects（WebSocket），部署在 catvinci 的域名下**，只转发端到端加密的密文。之后可选自建中继。
- **推送**：APNs（已有 iOS 开发者账号）/ FCM，由 Hub 经中继发起；推送内容只含"有 N 个待审批"之类的摘要，详情在 App 内解密后显示。
- **不依赖账号登录**：配对即授权；以后可加可选的账号同步。

## 12. 通知

桌面系统通知 + 手机推送，事件：等待审批、任务完成、出错、额度将尽 / 已切换、队友 @ 你。可按任务静音；勿扰时段。

## 13. 技术选型（2026-12 最新实现）

| 部件 | 选型 | 说明 |
|---|---|---|
| 客户端框架 | MyGo（egoist/mygo，MIT） | 桌面 + iOS + Android；原生 UI + Web 页面；glass、terminal、sqlite、push、camera、websocket、updater 插件 |
| 页面 | TypeScript + Vite + Preact（轻量）+ MyGo 生成的 IPC 客户端 | 体积小，热更新包小 |
| 终端 | MyGo terminal 插件（libghostty-vt） | 不用 xterm.js |
| ACP | 自研 `internal/acp`，参照官方 schema 和 coder/acp-go-sdk | 少依赖、便于处理各家扩展字段 |
| 会话与消息存储 | SQLite（modernc.org/sqlite，无 cgo）+ JSONL 事件日志 | Hub 上 |
| 端到端加密 | Noise（flynn/noise，IK 模式），配对时扫码交换公钥 | 参考 Happy 的"中继只见密文"模型 |
| 中继 | Cloudflare Worker + Durable Objects（WebSocket Hibernation），catvinci 域名 | 一个 Hub 一个 DO 房间；离线消息短暂缓存 |
| 推送 | MyGo push 插件（APNs / FCM），Hub 经中继触发 | 推送只含摘要 |
| 热更新 | Ed25519 签名页面包 + `mygo.Protocol` 本地提供 + 自动回滚；桌面外壳用 MyGo Updater | 见第 8 节 |
| 网关 | 已完成（`internal/gateway`），参照 magpie | |
| 厂商 / Agent 图标 | @lobehub/icons-static-svg | 官方 logo |

## 14. 路线图与验收

| 阶段 | 内容 | 验收 |
|---|---|---|
| M0 ✅ | 网关核心 + magpie 网关功能（分组策略、会话粘性、额度查询、成本、隐私遮罩、Gemini 入口、按厂商代理） | 真实 ChatGPT 账号跑通 Claude Code 工具调用 |
| M1 | agentd + ACP 运行时、worktree 与检查点、Agent 目录与一键安装、接线与 Profiles、Library；MyGo 原型（侧边栏毛玻璃、原生列表、WebView、iOS 打包） | `paddock run` 用真实 Claude / Codex / Antigravity 完成一个小任务，审批和文件写入正常 |
| M2 | 客户端（桌面 + 手机同一套页面）：引导、团队看板、会话详情、新建任务、订阅与额度、Agent 程序、交付物、终端模式 | 不用命令行就能完成"新建任务 → 审批 → 看交付物 → 合并" |
| M3 | 团队总线（`paddock` MCP 全部工具）、主控派活、子 Agent 树、Fork / 拆分 / 交接 / 回滚 / 合并 | 主控 Claude 派活给 Codex 和 Antigravity，三者互发消息，看板实时显示 |
| M4 | 分布式：SSH 节点自动部署 agentd、节点主动连入、多设备 | 在另一台机器上跑 Agent，主电脑看板里操作 |
| M5 | 手机端上架（iOS / Android）、配对、Cloudflare 中继、推送、页面热更新 | 外网手机批准审批、看交付物、给 Agent 发消息 |
| M6 | magpie 长尾：Claude 订阅桥、能力借用工具、备份同步、局域网共享、Docker、更多额度接口 | 对照 PLAN.md 第 2 节清单全部 ✅ |
