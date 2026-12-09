# 代码

两个 Go 模块：根目录的 `paddock`（服务、`cmd/paddock`、`internal/*`），和 `app/` 里的 `paddock/app`（基于 MyGo 的桌面和手机 App）。中继是 `relay/` 里的 Cloudflare Worker；官网和下载镜像在 `deploy/` 和 `site/`。

## 五层

每一层可以用它前面的层，不能用后面的。

| # | 层 | 包 |
|---|---|---|
| 1 | 模型和厂商 | `internal/modelinfo`、`providers`、`pool`、`gateway`、`claudebridge`、`codexcat`、`netproxy` |
| 2 | Agent 程序的适配 | `internal/agentcfg`、`acp`、`native/*`、`agentd`（启动、接入）、`mcpbus`、`library`、`browser` |
| 3 | Paddock 自己的功能 | `internal/team`（团队、交接、审查、休眠回收、秘书 Bot）、`workflow`（规则）、`store` |
| 4 | App 的数据层 | `app/client` |
| 5 | 界面 | `app/nui/**`、`app/*.go` |

- 界面只通过 `app/client` 读数据。
- 某个程序的格式只出现在它自己的适配代码里。
- 模型资料只放一处：`internal/modelinfo`，它不引用任何程序，也不引用网关。

这几层下面还有不涉及任何功能的支撑包：`config`、`translate`（三种请求格式）、`pricing`、`masking`、`worktree`、`checkcmd`、`shellenv`、`subagent`，以及设备连接（`mux`、`secure`、`relay`、`pairing`、`remote`）。`nodes`、`hubserve`、`signin`、`poolshare`、`selfupdate`、`localhost` 把各层组装成运行的服务；`cmd/paddock` 是覆盖全部的命令行。

## 每个程序的代码在哪

- **目录和接入**：`internal/agentcfg` 里一个程序一个文件，以它的 id 命名（`claude.go`、`codex.go`、`kimi.go`、`opencode.go`……）：怎么找到和安装它、配置在哪、怎么说 ACP、怎么把它的配置指向网关、只告诉它的那些话，以及它的能力记录（`Can`）。`catalog.go` 放类型和列表，`wirings.go` 放接入的总表和共用部分。见 [AGENTS.md](AGENTS.md)。
- **Paddock 自己的驱动**（对外是 ACP）：`internal/native/claude`（Claude Code 的 stream-json）和 `internal/native/codex`（Codex 的 app-server）。
- **Codex 的模型目录**：`internal/codexcat`。**Claude 订阅**：`internal/claudebridge`（驱动 Claude Code）和 `internal/providers/claude*.go`。
- **厂商**：`internal/providers` 里一个订阅厂商一个文件（`claude.go`、`codex.go`、`copilot.go`、`google.go`、`grok.go`），API Key 的预设在 `presets.go`。

## 已知还没分开的地方

- **网关里针对某个程序的代码**（`internal/gateway`）：Claude 登录的直通（`passthrough.go`）和运行模式状态（`claude_mode.go`）；Codex 的网页搜索路由（`search.go`）和它"额度用完"的报错写法（`allowance.go`：`usage_limit_reached`、`x-codex-promo-message`）；Gemini CLI 的接口（`gemini.go`）；各 Agent 自己的会话请求头（`request.go`），以及难度打分要跳过的杂务提示和附加内容（`difficulty.go`）。
- **agentcfg 里点名程序的共用表**：`settings.go`（`TakesPoolModels` 和各程序的设置）、`route.go`（Claude Code 或 Codex 的对话怎么固定走额度池或走它自己的登录）、`wirings.go`。
- **界面里按程序分的表**：`app/nui/pages/newtask/members.go`（各程序的模式和推理强度）；`mcpbus.OwnWeb`（哪些程序自己搜网页）。
- **页面级的全局变量**，跨帧保存状态，而不是放在页面或 App 上：`pages/board/timeline.go`（`tlFold`）、`board/secretary.go`（`secState`）、`board/toolbar.go`（`layoutOpen`）、`board/prefs.go`（`prefsOf`）、`board/approvals/approvals.go`（`leaving`、`cards`、`queueSel`、`phoneAll`）、`board/graph`（`last`、`widths`）、`newtask/newtask.go`（`presetSeq`）。
- **界面直接引用的几个服务包**：`app/nui/versions.go`（`relver`）、`pages/settings/network.go`（`netproxy`）、`pages/newtask/advisor.go`（`agentcfg`）、`pages/browser/browser.go`（`browser`、`config`）。`app/*.go` 负责在本机托管 Hub，引用服务包是有意的。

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

## 开发环境

开发用的机器可能同时是某人正在用的 Hub：装好的 Paddock，数据在 `~/.paddock`（0.0.8 以前在 `~/.config/paddock`，第一次启动时搬过去，旧路径留一个链接），端口 3535（网关）、3536（agentd）、3537（设备）。开发绝不碰它们：

- **每次开发运行都有自己的 `PADDOCK_HOME` 和自己的端口。** 不带 `PADDOCK_HOME` 运行编译出来的 `paddock`，会在装好的 App 的数据和端口上起一个网关：绝不要这样做。
- **测试也一样。** 不设 `PADDOCK_HOME`、`HOME` 又不在临时目录下的测试一解析数据目录就 panic（`internal/config`）；用到数据目录的测试包在 `TestMain` 里调 `hometest.Run(m)`（`internal/config/hometest`），给整个测试进程一个临时的 `PADDOCK_HOME`。
- 一个不在 git 里的开发脚本（`release/scripts/dev.sh`）编译一份代码，在它自己的数据目录和三个端口上起网关和 agentd（默认 `~/.config/paddock-dev`、4535–4537；第二份或某个 worktree 用 `PADDOCK_DEV_HOME`、`PADDOCK_DEV_PORT`、`PADDOCK_DEV_ROOT`），拒绝使用装好的 App 的数据目录（`~/.paddock` 和 `~/.config/paddock`）；再在这些服务上起桌面 App（`PADDOCK_AGENTD` 让 App 不自己起服务），或者用示例数据起。
- 开发网关能看到和装好的那个一样的 Agent 登录（它们在 `~/.codex`、钥匙串……里）：真跑一次就花真额度。优先用测试和假的上游。
- 对正在用的 Hub，只能为排查做只读的 `GET`。
