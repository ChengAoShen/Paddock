# 分布式：主电脑、多台机器、手机

> 场景：一台主电脑常开，Agent 分布在多台机器上跑；在任何电脑或手机上都能看到、操作所有 Agent。

## 1. 角色

```
                         ┌──────────── 手机 / 笔记本（客户端）────────────┐
                         │ 团队看板 · 会话 · 审批 · 额度 · 推送           │
                         └───────────────▲──────────────────────────────┘
                                         │ ① 局域网直连  ② Tailscale 等私网  ③ 中继（端到端加密）
┌────────────────────────────── 主电脑：Hub ──────────────────────────────┐
│ 网关（账号池、凭证只存在这里）· 团队总线 · 会话库 · 审批队列 · 推送        │
│ 自己也是一个节点：本机的 agentd                                         │
└───────▲───────────────────────▲────────────────────────▲───────────────┘
        │ SSH（Hub 主动连）       │ 节点主动连 Hub（NAT 后面）│
┌───────┴──────┐        ┌───────┴──────┐         ┌───────┴──────┐
│ 节点：工作站   │        │ 节点：云服务器 │         │ 节点：另一台 Mac│
│ agentd + Agent│        │ agentd + Agent│         │ agentd + Agent│
└──────────────┘        └──────────────┘         └──────────────┘
```

- **Hub（主电脑）**：唯一的"大脑"。网关和所有订阅凭证都只在这里；团队总线、会话库、审批队列也在这里，所有客户端看到的是同一份状态。
- **节点（agentd）**：每台跑 Agent 的机器一个常驻进程，负责启动和驱动 Agent（ACP）、管理 worktree 和 PTY、执行审批结果。节点上**不放任何订阅凭证**，模型请求都走隧道回到 Hub 的网关。
- **客户端**：桌面版和手机版都是同一个 MyGo 应用，只是"看"和"操作"，不跑 Agent（桌面版可以同时是节点）。

## 2. 连接方式

| 链路 | 做法 | 说明 |
|---|---|---|
| Hub → 节点 | SSH（复用 `~/.ssh/config` 和密钥）；首次连接时自动上传对应平台的 agentd 二进制并启动，类似 VS Code Remote | 不需要在节点上开端口 |
| 节点 → Hub | 节点在 NAT 后面、Hub 连不过去时，由节点主动连 Hub（双向 TLS，首次用一次性配对码；目前是 TCP 上的 TLS，WebSocket 封装待做） | 云服务器、公司电脑 |
| 节点 → 网关 | SSH 反向隧道或上面那条长连接里的一个流，节点上的 Agent 看到的是 `127.0.0.1:3535` | 凭证不出 Hub |
| 客户端 → Hub ① | 同一局域网直连，mDNS 自动发现 | 最快 |
| 客户端 → Hub ② | Tailscale / ZeroTier 等私网 | 推荐给有私网的人 |
| 客户端 → Hub ③ | 中继：Cloudflare Worker + Durable Objects（WebSocket），部署在 paddock.ing 域名下，以后可自建；**端到端加密**（Noise），中继只转发密文 | 手机在外网时 |

**配对**：手机扫 Hub 上显示的二维码完成配对（交换设备公钥），之后每台设备单独授权、可随时吊销；可以给设备设权限，比如"只能审批和查看，不能新建任务"。

## 3. 断线与常驻

- Agent 跑在节点的 agentd 里，**客户端断开、笔记本合盖都不影响**；节点和 Hub 断开时，节点缓存事件，重连后补发。
- 节点断开期间，Agent 的模型请求无法回到 Hub 的网关。可以选择：暂停等待重连，或者给这个节点开"托管模式"，临时下发一组受限的 Key。
  - **默认：暂停**（已实现）。节点 agentd 自己监听 Agent 看到的 `127.0.0.1:3535`，断线时新请求在节点上排队等待（默认最多 15 分钟），重连后经隧道送达 Hub；Agent 只是觉得这次请求慢。
  - **托管模式**（规划，未实现）：只给单个节点手动开启；Hub 为它签发一组受限的临时 Key（限模型、限额度、限时长，例如 24 小时），经已认证的连接下发到节点内存，不落盘；节点断线时 Agent 请求改为直接发往厂商，重连后恢复走 Hub 并作废这组 Key；用量回传 Hub 记账，审计日志记录签发与吊销。订阅类凭证（OAuth 登录）永不下发。
- 所有会话、消息、审批都在 Hub 落盘（SQLite），任何客户端随时打开都能接着看。

## 4. 启动流程（单机）

1. 启动 Paddock：拉起网关和本机 agentd，读取已有的 Agent 登录（Codex、Copilot 等）和厂商 Key。
2. 检测已安装的 Agent（Claude Code、Codex、Gemini CLI、OpenCode……）以及它们的 ACP 适配器，缺的给出安装命令。
3. 新建任务：选项目和机器 → 选 Agent 和模型（任意 `provider/model` 或分组）→ 自动创建 worktree → agentd 通过 ACP 启动 Agent，并注入网关地址和 `paddock` MCP 团队总线。
4. 团队任务：先启动主控 Agent，它用 `delegate` 派活，Paddock 按要求在指定机器上拉起工作 Agent。

## 5. Agent 之间

见 `PLAN.md` 第 4 节。分布式下的补充：
- 团队总线在 Hub 上，不同机器上的 Agent 也在同一个团队里，`send_message` 不关心对方在哪台机器。
- `delegate` 可以指定机器，比如"在云服务器上跑压测"或"在有 GPU 的工作站上训练"，也可以让 Hub 按机器负载自动选。
- 文件不跨机器自动同步：每个 Agent 在自己机器的 worktree 里工作，通过 git 分支交付；需要时用 `share` 发送 diff 或文件片段。

## 6. 手机端

- 团队看板（只读关系图、消息流）、会话（能发消息、粘贴图片）、**审批**（推送通知，一键批准 / 拒绝 / 总是允许）、额度。
- 推送：APNs / FCM，由 Hub 发起；也提供不依赖推送服务的轮询模式。
- MyGo 能直接打包 iOS / Android，和桌面共用一套前端代码。

## 7. 截图、文件和附件

所有附件走同一条管道，不管从哪台设备发、发给哪台机器上的 Agent：

1. **进来**：桌面粘贴截图（⌘V）、拖入文件、手机拍照或截图、从会话里引用别的 Agent 产出的文件。
2. **存储**：上传到 Hub 的附件库，按内容哈希去重，记录来源会话和发送者。
3. **送达**：
   - 图片：通过 ACP 的图片内容块发给 Agent；网关已经支持图片在三种格式之间转换（Anthropic `image` ↔ OpenAI `image_url` / `input_image`）。
   - 文件：小文件作为资源内容直接附上；大文件由 Hub 推送到目标节点 worktree 下的 `.paddock/attachments/`，再把路径告诉 Agent。
4. **模型看不了图怎么办**：网关检测到目标模型不支持图片时，先用一个支持视觉的模型生成描述再转发（可在设置里选用哪个模型），并在对话里标明"图片已转成文字描述"。
5. **出去**：Agent 生成的截图（如前端页面截图、测试失败截图）、报告和 diff 也进附件库，在看板和手机上直接预览，可以用团队总线的 `share` 转给其他 Agent。
6. **限制与安全**：单个附件大小上限可配置；附件随会话一起保存和删除；开启隐私遮罩时，文本类附件同样会先遮罩再发给厂商。

## 8. 安全

- 凭证只存在 Hub 的系统钥匙串里；节点和客户端都拿不到。
- 所有链路都加密（SSH、TLS、端到端加密中继）；网关只监听 127.0.0.1。
- 设备级授权和吊销；审批规则可以按命令、目录、机器设置；所有操作写审计日志。

## 9. 实现顺序

| 步骤 | 内容 |
|---|---|
| 1 | 本机 agentd：ACP 启动和驱动 Agent、worktree、审批、事件流（单机跑通） |
| 2 | Hub 服务：会话库、团队总线（`paddock` MCP）、给客户端的 API（WebSocket） |
| 3 | 桌面客户端第一版（MyGo）：团队看板、会话、订阅三页 |
| 4 ✅ | SSH 节点：自动部署 agentd、反向隧道接网关、断线缓存（`internal/nodes`，见 PLAN.md 第 10 节） |
| 5 ✅ | 节点主动连 Hub（NAT 场景）、配对 |
| 6 | 手机端 + 推送；局域网直连 / 私网 / 中继三种连接 |

附件管道从第 1 步就开始做（本机粘贴截图和拖文件），之后随节点和手机端扩展到跨机器。

## 10. 远程接入协议（手机 / 笔记本 → Hub）

实现：`internal/pairing`（身份、配对、设备表、令牌）、`internal/secure`（Noise 会话）、`internal/mux`（多路复用）、`internal/relay`（局域网 / 私网 / 中继三种连接和选择器）、`internal/remote`（Hub 端服务 + 客户端 Go API）、`relay/`（Cloudflare Worker + Durable Object）。命令：`paddock hub`、`paddock pair`、`paddock devices`、`paddock join`、`paddock remote`。

**谁来当 Hub**：Hub 端（局域网监听 + mDNS、中继连接、完成配对、已配对设备的会话、经中继推送）在 `internal/hubserve`，`paddock hub` 和桌面 App 用的是同一份实现、同一套文件（Paddock 主目录下的 `hub.json`、`devices.json`、`remote.json`）。

- **桌面 App**：数据源是"这台电脑"（live）时，App 自己就是 Hub（`app/hubhost.go`），装好 App、在 设备 › 配对设备 扫码即可，不用再开终端跑 `paddock hub`。数据源切走（示例 / 另一台电脑的 Hub）或退出 App 时，Hub 停止：会话断开、离开中继、释放锁。手机 App 只配对 Hub，不当 Hub。
- **一个主目录一个 Hub**：`hubserve.Start` 拿主目录下 `hub.lock` 的系统文件锁（Unix flock / Windows LockFileEx，进程怎么退出都会释放），旁边的 `hub.lock.json` 记 pid、谁（`paddock hub` / the Paddock app）、监听地址、中继。锁被占用，或局域网端口已被别的进程占着（不带锁的旧版 `paddock hub`），就返回 `BusyError`。
- **共存规则**：先起来的那个当 Hub。App 发现已有 `paddock hub` 时不抢端口和身份，照常工作：配对码写进共用的 `devices.json`，地址和中继取自那个 Hub（`hub.lock.json`），由它完成配对；权限 / 吊销也写文件，它 2 秒内重读。App 每 3 秒重试，`paddock hub` 退出后自动接手。反过来，App 在当 Hub 时再跑 `paddock hub` 会报错退出（说明 App 已在服务）；`paddock pair` 只出码，由正在跑的 Hub 完成配对。
- **设置即时生效**：App 每 3 秒（以及 设置 › 手机与远程 里切换中继后立刻）重读 `remote.json` / `PADDOCK_RELAY`，中继或监听地址变了就重启 Hub，不用重启 App。App 托管的 Hub 上，吊销 / 改权限立即生效（`Server.Refresh`），设备列表里在线状态和线路取自实际会话；待审批推送受 设置 › 通知 › 审批 开关控制。

### 10.1 分层

```
客户端 App ── remote.Client（HTTPClient / Dial / Agentd()）
               │  http://agentd/…  http://gateway/…  http://hub/…  原始流（终端）
           mux：多路复用流（OPEN/DATA/FIN/RST/WINDOW/PING/MSG）
           secure：Noise IK（配对时 IKpsk2），每条消息一个 Noise 传输消息
           MsgConn：① 局域网 TCP（2 字节长度前缀） ② 私网地址（同上） ③ 中继 WebSocket（channel 帧，可断线续传）
Hub ────── remote.Server：按设备权限转发到 agentd（127.0.0.1:3536）、网关状态、Hub 自身 API、流服务
```

### 10.2 身份与配对

- **Hub**：`hub.json`（0600）里一把 Ed25519 签名密钥 + 一把 X25519 Noise 静态密钥。Ed25519 公钥的 base64url（43 字符）就是 **Hub ID**，也是中继房间名，所以房间是"自证"的：中继不用存任何注册信息。
- **设备**：`device.json`（0600）里一把 X25519 密钥；设备 ID = SHA-256(公钥) 前 10 字节的 base32（16 字符）。设备记住的 Hub 在 `hubs.json`（0600）。
- **配对码**：`paddock pair` 生成一次性邀请并显示二维码 + 链接 `paddock://pair?o=<base64url JSON>`，内容：Hub ID、Hub 名、Hub Noise 公钥、邀请 ID、32 字节一次性密钥、直连地址（局域网 / Tailscale）、中继 URL、给中继用的 `pair:<邀请ID>` 令牌、过期时间（默认 10 分钟）。邀请连同密钥和预设权限记在 Hub 的 `devices.json`（0600）。
- **完成配对**：设备用 `Noise_IKpsk2`（PSK = 一次性密钥）握手，第一条加密消息发 `{"t":"pair","name","platform"}`。Hub 只有在解密成功（证明对方真的扫了码）后才把设备公钥写进设备表、作废邀请，回 `{"t":"paired", device, perm, relay_token, addrs, relay}`。邀请只能用一次。
- **设备表**：名字、平台、权限、配对时间、最后在线和线路、吊销、推送目标。`paddock devices [revoke|rm|perm|rename]` 直接改文件（加锁），运行中的 Hub 每 2 秒重读：被吊销 / 删除的设备立即断开，并通知中继拒绝它；权限变更对已连接的会话即时生效。
- **权限**：`view`（只读：会话、事件、审批、额度）、`approve`（view + 回答审批 `POST /v1/approvals/{id}`）、`full`（全部：新建任务、发消息、停止、回滚、上传、终端）。网关只暴露状态（`/paddock/status`、`/v1/models`），模型流量永远不经过远程链路。

### 10.3 为什么是 Noise IK

| 模式 | 用途 | 理由 |
|---|---|---|
| `Noise_IK_25519_ChaChaPoly_BLAKE2s` | 已配对设备连接 | 设备事先知道 Hub 公钥（扫码得到，不是首次信任）；设备身份在第一条消息里加密发送，中继和局域网旁观者看不出是哪台设备；1 个往返 |
| `Noise_IKpsk2_…` | 配对 | 同上，再把一次性密钥作为 PSK 混入（WireGuard 同款位置）：Hub 先读第一条消息拿到邀请 ID，再取出对应密钥；没扫码的人完成不了握手 |

不用 XX：多半个往返，而且 Hub 公钥要从线上学，不如扫码钉死。不用 KK：配对时 Hub 还不知道设备公钥，且发起方没有身份隐藏。IK 第一条消息可被重放，所以里面只放提示（版本、邀请 ID），不放指令；重放只能换来一个别人解不开的第二条消息。线上第一条消息前加两个明文字节：版本 `1` 和模式（`1`=IK，`2`=IKpsk2）。Prologue 为 `paddock-remote/1 <HubID>`。

传输阶段：每条消息独立 AEAD，64 位递增 nonce——篡改、重放、乱序、丢包都会解密失败并终止会话（客户端自动重连重新握手）；双方每 65536 条消息同步 `Rekey`（有序投递，无需协商）。

### 10.4 多路复用帧（`internal/mux`）

每个 Noise 明文就是一帧：`type(1) | stream id(4, 大端) | payload`，最大 65519 字节。

| type | 名称 | 说明 |
|---|---|---|
| 0x01 | OPEN | payload 为 JSON `{"svc":"agentd","meta":{…}}`；设备用奇数 ID，Hub 用偶数 |
| 0x02 | DATA | 流数据 |
| 0x03 | FIN | 本方不再写（半关闭） |
| 0x04 | RST | 中止，payload 为原因（如 `forbidden`、`unknown service x`） |
| 0x05 | WINDOW | payload 为 u32：接收方再给多少字节额度（每方向初始 256 KiB） |
| 0x06/0x07 | PING/PONG | stream 0；15 秒一次，45 秒无任何帧则断开 |
| 0x08 | MSG | stream 0，会话级 JSON：`{"t":"token"}` 刷新中继令牌、`{"t":"notify"}` 应用内通知、`{"t":"addrs"}` Hub 当前地址 |
| 0x09 | GOAWAY | 关闭会话 |

服务：`agentd`、`gateway`、`hub` 是 HTTP 服务——每个流就是一条 HTTP/1.1 连接，Hub 端用反向代理转发（改写 Host 为回环、去掉 Origin，所以 agentd 的本地限制照常生效；SSE 事件流和 WebSocket 升级可透传），并按权限过滤方法和路径。`HandleStream(name, perm, fn)` 注册原始字节流服务（终端等）。

终端服务 `term`（`remote.TermService`，view 权限即可打开）：流上是帧 `kind(1) | 长度(4, 大端) | payload`，kind 1 为终端字节、2 为 JSON 控制消息。客户端的第一帧是控制消息 `{"t":"open", session, name, cols, rows, no_create, readonly}`；之后与 agentd 的终端 WebSocket 相同（`hello` → 最近输出 → 实时输出、`resize`、`exit`、`error`；客户端发 `resize`）。权限低于 full 的设备被强制为只读且不能开新终端（终端不存在时返回 `error`）。经 `agentd` HTTP 服务访问终端 WebSocket 时同样要求 full，除非带 `readonly=1`。Hub 自身 API（`hub`）：`GET /v1/whoami`、`PUT|DELETE /v1/push`（登记推送目标）、`GET /v1/devices`、`GET /v1/sessions`、`POST /v1/offers`（为另一台设备开配对码：权限不超过自己的，路由用 Hub 自己的监听地址与 relay，有效 10 分钟，配对记录的 `paired_by` 是开码的设备）、`PUT /v1/devices/{id}/perm`、`POST /v1/devices/{id}/revoke`（改或撤销另一台设备，不能改或撤销自己；不超过自己的权限）；除前两项外都需 full（`remote.HubPolicy`）。不认识后三项的旧 Hub 回 404/405，客户端报 `ErrHubTooOld`。在加入了别的 Hub 的电脑上：`paddock pair --remote`。

端口转发服务 `forward`（`remote.ForwardService`，仅 full 权限）：每条流承载一条 TCP 连接，去往 Hub 所在机器回环地址上的一个端口，或经 Hub 中转去往某个节点的回环端口（agent 在那里启动的 `http://localhost:3000` 之类）。目标写在流的 OPEN 头 meta 里：`node`（空为 Hub 本机）、`host`（只允许 `127.0.0.1` / `localhost` / `::1`）、`port`，以及可选的 `check: "1"`（只问是否允许，不建立连接）。Hub 先回一个字节 `0x01` 表示接通，之后流即连接本身；拒绝时以原因 reset 这条流。策略（`remote.CheckForward`）：只给 full 设备；只转发回环地址；低于 1024 的端口默认拒绝，除非 Hub 上的 `PADDOCK_FORWARD_PORTS`（如 `80,443`）列出。设备侧 `Client.Forward` 在本机 `127.0.0.1:<空闲端口>` 开监听，每个接入的连接变成一条这样的流；`Forwards` 列出，`CloseForward` 关闭，连接关闭（退出应用、换 Hub）时全部结束。去节点的连接由 Hub 的 agentd 中转：`POST /v1/nodes/{name}/tunnel?host=&port=`（`Upgrade: paddock-tunnel`，101 之后即 TCP 字节流），SSH 节点走 `direct-tcpip`，拨入节点走通道 `paddock-forward`（节点侧同样只拨回环地址）；这个 HTTP 端点只给 Hub 本机的进程，`AgentdPolicy` 对所有设备一律拒绝，设备只能经 `forward` 服务。旧 Hub 没有这个服务时流被以 `unknown service` reset，客户端报“Hub 版本过旧”。

桌面端也当节点（Devices 页「也在这台电脑上运行智能体」）：来源是另一台电脑的 Hub 时，应用先问 `GET /v1/nodes/invite`（仅 full；返回 Hub 接受拨入节点的端口，0 为不接受；旧 Hub 把这个路径当成名为 invite 的节点而报错，开关就不显示），再 `POST /v1/nodes/invite` 要一个邀请码，然后在自己进程里跑节点（`nodes.StartLocal`：与 `paddock node join` + `paddock agentd --node` 同一条路径），家目录在应用数据目录的 `node/<hub id>` 下，agentd 与网关都用回环上的空闲端口（不占 3535/3536）。节点到 Hub 的 TLS 连接走设备链路上的转发（`Client.DialForward` 到 Hub 本机的拨入端口），所以经中继也能加入。设置里记下 `node_of`，来源仍是这个 Hub 时下次启动自动再开；换来源或退出应用时节点停止；关掉开关等于 `paddock node remove NAME --stop`。

客户端 Go API（给 `app/`）：

```go
c, _ := remote.Connect(ctx, remote.ClientOptions{Device: dev, Hub: rec, Store: hubs, OnMessage: fn})
// 或在 Hub 本机：c := remote.Local(remote.LocalOptions{})
c.Agentd().Sessions(ctx)                         // 复用 agentd.Remote
c.Get(ctx, "http://gateway/paddock/status", &st)
c.HTTPClient()                                   // 任意请求，含 SSE
c.Dial(ctx, "term")                              // 原始流
tc, _ := c.Terminal(ctx, agentd.TermOpen{Session: id, Name: "agent", Cols: 120, Rows: 40}) // io.ReadWriteCloser + Resize
c.Route()                                        // local | lan | private | direct | relay
c.RegisterPush(ctx, pairing.PushTarget{Platform: "apns", Token: hex})
remote.Pair(ctx, remote.PairOptions{Device: dev, Offer: scannedURL, Name: "iPhone", Platform: "ios", Store: hubs})
```

会话断了以后，下一次调用会自动按顺序重新选线路并握手。

### 10.5 连接顺序（`relay.Connect`）

1. mDNS（`_paddock._tcp.local.`，TXT `id=<HubID>`，最多等 0.8 秒）找同一局域网的 Hub；
2. 已知地址（配对时和每次连接时 Hub 告知的局域网 / Tailscale 100.64/10 / 其他地址），全部并行拨号，谁先通先握手；
3. 中继。

任何线路上应答的一方都必须通过以配对时钉死的 Hub 公钥完成 Noise 握手，所以 mDNS 被伪造、地址被劫持最多浪费一次尝试。

### 10.6 中继（`relay/`，Cloudflare Worker + Durable Objects）

- `GET /v1/rooms/{HubID}/hub` 与 `/device`，WebSocket；令牌放 `Authorization: Bearer` 或 `?token=`。令牌 = `base64url(claims).base64url(Ed25519 签名)`，签名内容 `paddock-relay-v1.` + claims，claims `{hub, sub, iat, exp}`；`sub` 为 `hub`（Hub 每次连接自签，5 分钟）、`dev:<设备ID>`（配对时下发、每次连接刷新，30 天）、`pair:<邀请ID>`（随邀请过期）。Worker 在唤醒 DO 之前验签、查角色、限制寿命，并按 IP 限制连接频率（`[[ratelimits]]`）。
- 一个 Hub 一个 DO 房间，WebSocket Hibernation（`ping`→`pong` 由运行时自动应答，不唤醒 DO）。Hub↔房间二进制帧：`0x01 SEND/FROM | u8 len | peer | payload`、`0x02 UP`、`0x03 DOWN`；设备只收发裸 payload。payload 是下面的 channel 帧里包着 Noise 密文，中继读不到内容。
- 对方离线时帧存在 DO 存储里（默认 120 秒、最多 512 帧 / 1 MiB，丢最旧），重连时按序补发；alarm 清理过期。
- 限制：每连接帧率 / 字节率令牌桶（超限关闭 4029），每房间最多 32 台设备，单帧 70 KiB，令牌过期关闭 4001，同一 peer 新连接顶掉旧连接（4000）。Hub 可发 `{"t":"revoke","peer":"dev:…","until":…}`，房间立即断开该设备（4003）并拒绝到期为止。
- **channel 帧**（Go 端，`internal/relay/channel.go`）：`session id(8) | kind(1) | seq(8) | body`，kind 1 DATA / 2 ACK / 3 CLOSE。WebSocket 断线重连后重发未确认的帧、按 seq 去重，重复 ACK 触发快速重传，所以 Noise 会话（和上面的终端流）能跨网络切换存活。
- **换中继**：Hub 在每次连接时下发 `{"t":"addrs","relay":…}`（没有中继时为 `"off"`），设备存下后续都按新地址连；正走中继的会话发现中继变了，立即切到直连或新中继（旧会话做完手头的请求再关）。Hub 离开的中继记在 `relay-moves.json`，此后 14 天仍挂在旧中继上，只为把离线期间没收到消息的设备引到新中继。超过宽限期：设备回到 Hub 所在网络时由局域网直连学到新中继；否则连接错误带上提示（`remote.UnreachableError.Hint`：`offline` 本机离线、`hub-away` 中继在但 Hub 不在、`repair` 需要重新配对），界面据此引导。`Server.SetRelay` 可不重启地换中继并通知已连接设备。

### 10.7 推送

Hub 有待审批时（`paddock hub` 或托管 Hub 的桌面 App 每 3 秒查 agentd `/v1/approvals`，发现新审批时；App 里关掉 设置 › 通知 › 审批 则不发）：已连接的设备收到应用内 `notify` 消息；其余登记了推送目标、权限至少为 approve 的设备，经中继发推送。Hub 发 `{"t":"push","to":[{"platform":"apns|fcm","token":…}],"title","body","badge","collapse"}`，Worker 用 Worker secrets 里的凭证调 APNs（ES256 JWT，HTTP/2 API）/ FCM HTTP v1（服务账号 JWT 换 OAuth 令牌），回 `push_result`；失效的 token 由 Hub 自动清除。公开内容是简短摘要，每房间每 10 分钟最多 120 条。

新版手机通过配对后的加密连接登记设备为该 Hub 生成的 256 位预览密钥及语言。Hub 用 AES-GCM 为每个接收设备加密一行中英文事件详情。中继将密文交给 APNs 通知服务扩展或 FCM 数据消息处理器。解密失败时显示手机语言的简短提示。旧 Hub 或旧手机继续用原有摘要。

iOS 发布需给 `ing.paddock.app` 和 `ing.paddock.app.NotificationService` 开启同一个 `group.ing.paddock.app.push` App Group，并在发布工作流配置更新后的 `IOS_PROFILE` 与 `IOS_NOTIFICATION_PROFILE`。Android 构建可以用仓库变量 `PADDOCK_FIREBASE_PUSH` 提供公开的 Firebase 客户端 JSON（`projectId`、`appId`、`apiKey`、`senderId`）。服务账号只在中继保存。

### 10.8 部署中继（以后放到 paddock.ing 域名下）

1. `cd relay && npm install`；`npx wrangler login`（Cloudflare 账号，免费计划即可使用 SQLite 后端的 Durable Objects）。
2. 改 `wrangler.toml`：`[[ratelimits]].namespace_id` 换成账号内唯一的整数；域名接入 Cloudflare 后打开 `routes = [{ pattern = "relay.<域名>", custom_domain = true }]`；`APNS_TOPIC`（App 的 bundle ID）、`APNS_TEAM_ID`、`APNS_KEY_ID`。
3. APNs：Apple Developer → Certificates, Identifiers & Profiles → Keys → 新建勾选 "Apple Push Notifications service" 的 Key，下载 `AuthKey_<KEYID>.p8`；`npx wrangler secret put APNS_KEY_P8 < AuthKey_<KEYID>.p8`。开发版 App（`mygo dev`）登记的 token 带 `sandbox: true`，发布版（`mygo build`：TestFlight / App Store）走生产环境。
4. FCM：Firebase 控制台建项目、加 Android App；项目设置 → 服务账号 → 生成新的私钥（JSON）；`npx wrangler secret put FCM_SERVICE_ACCOUNT < service-account.json`。（如果 Workers 的出站请求到 APNs 不能用 HTTP/2，iOS 也可以改走 FCM：把 APNs Key 上传到 Firebase，iOS App 用 FCM token 登记 `platform: "fcm"`。）
5. `npx wrangler deploy`。Hub 默认用 `wss://relay.paddock.ing`（`internal/relay.DefaultURL`）；换自己的中继：`~/.paddock/remote.json` 写 `{"relay": "wss://relay.<域名>"}`，或 `PADDOCK_RELAY=…`、`paddock hub --relay …`；`"off"` 关掉中继。
6. 本地开发：`npx wrangler dev`（ws://127.0.0.1:8787），secrets 放 `relay/.dev.vars`；测试：`npm test`（vitest，在 workerd 里跑）；端到端：`PADDOCK_E2E=1 go test ./cmd/paddock -run E2E -v`（自动起 wrangler dev，Hub、客户端两个进程经中继和局域网通信）。对线上中继：`PADDOCK_REAL_RELAY=1 go test ./internal/hubserve -run RealRelay -v` 和 `cd app && PADDOCK_REAL_RELAY=1 go test -run TestAppHubRealRelay -v .`（临时主目录，Hub 只监听回环，设备只走中继配对并建会话；不登记推送目标，不会给任何手机发推送）。
