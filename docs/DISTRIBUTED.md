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

Hub 的各个服务只有一份组装代码：`internal/localhost`。桌面 App 用它在自己进程里起网关和 agentd（设备用的 Hub 由 `app/hubhost.go` 按设置起停）；没有屏幕的服务器用 `paddock hub start`，一个进程起网关（:3535）、agentd 和团队层、规则、计划（:3536）、设备用的 Hub（:3537）、节点拨入（:3538）。`paddock hub start --only gateway|agents|devices` 也走同一份代码，只起其中一个，老的三个进程的装法（`gateway`、`agentd`、`hub`）照样能用。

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
4. **模型看不了图怎么办**：网关只在三种请求格式之间转换图片，**不会**自动把图转成文字描述（还没做）。目标模型不支持图片时，请求按那个模型的方式报错或忽略；Claude 订阅的 Claude Code 在有图片时改用 `claude -p`。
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

实现：`internal/pairing`（身份、配对、设备表、令牌）、`internal/secure`（Noise 会话）、`internal/mux`（多路复用）、`internal/relay`（局域网 / 私网 / 中继三种连接和选择器）、`internal/remote`（Hub 端服务 + 客户端 Go API）、`relay/`（Cloudflare Worker + Durable Object）。命令：`paddock hub`（`start`、`stop`、`status`、`join`、`connect`、`hubs`）、`paddock devices`（`pair`、`phones`、`machines`）。

**谁来当 Hub**：Hub 端（局域网监听 + mDNS、中继连接、完成配对、已配对设备的会话、经中继推送）在 `internal/hubserve`，`paddock hub start` 和桌面 App 用的是同一份实现、同一套文件（Paddock 主目录下的 `hub.json`、`devices.json`、`remote.json`）。

- **桌面 App**：数据源是"这台电脑"（live）时，App 自己就是 Hub（`app/hubhost.go`），装好 App、在 设备 › 配对设备 扫码即可，不用再开终端跑 `paddock hub start`。数据源切走（示例 / 另一台电脑的 Hub）或退出 App 时，Hub 停止：会话断开、离开中继、释放锁。手机 App 只配对 Hub，不当 Hub。
- **一个主目录一个 Hub**：`hubserve.Start` 拿主目录下 `hub.lock` 的系统文件锁（Unix flock / Windows LockFileEx，进程怎么退出都会释放），旁边的 `hub.lock.json` 记 pid、谁（`paddock hub` / the Paddock app）、监听地址、中继。锁被占用，或局域网端口已被别的进程占着（不带锁的旧版 `paddock hub`），就返回 `BusyError`。
- **共存规则**：先起来的那个当 Hub。App 发现已有 `paddock hub start` 时不抢端口和身份，照常工作：配对码写进共用的 `devices.json`，地址和中继取自那个 Hub（`hub.lock.json`），由它完成配对；权限 / 吊销也写文件，它重读：同一进程写的立即重读（`pairing.Registry.Changes`），别的进程写的最多 30 秒（中继还有没听到的吊销或配对码时 2 秒一次）。App 每 3 秒重试（逐次加倍，最多 30 秒），`paddock hub start` 退出后自动接手。反过来，App 在当 Hub 时再跑 `paddock hub start` 会报错退出（说明 App 已在服务；`--force` 可强行启动）；`paddock devices pair` 只出码，自己不起 Hub，要有 `paddock hub start` 或 App 在跑，由正在跑的 Hub 完成配对。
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
- **配对码**：`paddock devices pair` 生成一次性邀请并显示二维码 + 链接 `paddock://pair?o=<base64url JSON>`，内容：Hub ID、Hub 名、Hub Noise 公钥、邀请 ID、32 字节一次性密钥、直连地址（局域网 / Tailscale）、中继 URL、给中继用的 `pair:<邀请ID>` 令牌、过期时间（默认 10 分钟）。邀请连同密钥和预设权限记在 Hub 的 `devices.json`（0600）。
- **完成配对**：设备用 `Noise_IKpsk2`（PSK = 一次性密钥）握手，第一条加密消息发 `{"t":"pair","name","platform"}`。Hub 只有在解密成功（证明对方真的扫了码）后才把设备公钥写进设备表、作废邀请，回 `{"t":"paired", device, perm, relay_token, addrs, relay}`。邀请只能用一次。
- **设备表**：名字、平台、权限、配对时间、最后在线和线路、吊销、推送目标。`paddock devices phones [revoke|remove|perm|rename]` 直接改文件（加锁），运行中的 Hub 最多 30 秒内重读（同一进程里的写立即重读）：被吊销 / 删除的设备立即断开，并通知中继拒绝它；权限变更对已连接的会话即时生效。
- **权限**：`view`（只读：会话、事件、审批、额度）、`approve`（view + 回答审批 `POST /v1/approvals/{id}`）、`full`（全部：新建任务、发消息、停止、回滚、上传、终端）。手机和笔记本这类客户端的链路只用来看和操作：它对网关只暴露状态（`/paddock/status`、`/v1/models`），不发模型请求。加入 Hub 的节点不同：节点上 Agent 的模型请求要送到 Hub 的网关，所以会经过节点链路（拨入的 TLS 连接，或经设备链路转发到 Hub 的拨入端口 `:3538`）；凭证始终只在 Hub 上。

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
| 0x05 | WINDOW | payload 为 u32：接收方再给多少字节额度（每方向初始 256 KiB；读到一半、或读空且已读满 64 KiB 时归还） |
| 0x06/0x07 | PING/PONG | stream 0；15 秒一次，45 秒无任何帧则断开。经中继时双方都不发（0.0.22，见下） |
| 0x08 | MSG | stream 0，会话级 JSON：`{"t":"token"}` 刷新中继令牌、`{"t":"notify"}` 应用内通知（带 `watch` 时是"哪些读取变了"，见下）、`{"t":"addrs"}` Hub 当前地址 |
| 0x09 | GOAWAY | 关闭会话 |

**经中继时省消息（0.0.22）**：中继每收一条消息都算 DO 的一次计费请求，条数比字节更要紧。原则：没有变化，就什么都不过中继。
- 不发心跳：设备握手时在 hello 里带 `"quiet":true`。Hub 对这样的设备不发 PING，30 分钟（`RelayIdle`）收不到它的任何帧才断开；设备自己 25 分钟没发过帧的会话不再使用，下次请求时重新握手。旧设备照样每 15 秒 PING，Hub 应答，45 秒没收到就断；旧 Hub 发的 PING 新设备照样应答。设备是否在线以中继的 UP/DOWN 为准。
- 合并读取：`POST http://hub/v1/bundle`，`{"get":[{"url":"http://agentd/v1/sessions","etag":"…"}…],"watch":true}`（最多 64 个），Hub 在进程内按设备自己的权限逐个执行 GET，一次返回 `{"answers":[{"status","etag","type","header","json"|"body"}…],"watch":"<id>"}`；`etag` 没变的回 `304`、不带内容；事件流和超过 4 MiB 的回 `status 0`，设备单独去读（`remote/bundle.go`）。JSON 应答的 etag 按去掉首尾空白后的 JSON 算（设备存的就是这一份）。App 的远程 Live 把上一次同类读取用到的 URL 一次要齐；旧 Hub 回 404，10 分钟内不再问，逐个读取。
- **推送，不轮询**（`remote/watch.go`、`app/client/notice.go`）：带 `"watch":true` 的 bundle 让 Hub 记下这个会话读过的每个 URL、设备手上那份应答的 etag 和 zstd 压缩后的内容（每个会话最多 96 个 URL、每份原样 512 KiB；压缩后合计 384 KiB，超出时最久没更新的先放掉，它下次变化整份发）。Hub 在自己机器上重读它们（不花中继消息），只在可能变了的时候：
  - agentd 和 Hub 在同一进程（App、`paddock serve`）时，agentd 发变化信号（`agentd.Manager.OnChange`）：会话的每个事件（流式文字和终端输出除外）、会话 meta 的每次写入、每个非读取的请求（团队、工作流、秘书等扩展路由也算）、团队事件。信号后 20 ms 重读 agentd 的应答（同一刻的信号一起，所以审批的通知和对话补丁常在同一条中继消息里），两次之间至少 300 ms。没有信号覆盖的（网关的、节点列表、Hub 自己的）每 60 秒重读一次，全部每 10 分钟一次。闲着时 Hub 什么都不做。Needs-You 提醒（`hubserve.watchAttention`）同样改为信号后读，不再每 3 秒读。
  - agentd 在另一个进程（`paddock hub` 单独跑）时没有信号，照旧：会话、审批、待处理、草稿、快照、秘书、团队、工作流看板每秒一次，其余每 15 秒一次。
  - 任何设备经 Hub 做了写操作后马上全部重读。中继说设备不在时不重读它的，回来（UP）后全部重读一次。
有变化就发一条 `{"t":"notify","watch":"<id>","parts":[…],"changed":[…]}`：`parts` 里是新应答本身，用 zstd 以设备手上那份为字典压缩（`internal/zdelta`），一个状态变化通常几十字节；放不下的（一条通知最多 24 KiB）只在 `changed` 里列 URL。快照的 `built`、流量图的 `now`、节点的 `last_seen` 和负载这类每次都变的时钟不算变化。设备只在 etag 对得上时套用差异，并核对结果的 etag；对不上就标为过期，下次读取时再要。404 也算一种应答，照样保存、被看着（Hub 没有这个功能时不再反复问）。
  - 设备端：Hub 在看着时，读取只向 Hub 要过期的 URL，其余直接用手上的应答；全都不过期就不发请求。没有定时重读，只有一次很长的安全检查（`watchSafety`，24 分钟，从上次真正问过 Hub 算起，也让安静会话不过期）：发 `{"get":[],"watch":true}`，watch 还是同一个就什么都不用读（Hub 当即全部重读，有变化走通知）。watch 名字变了（会话重建、Hub 重启），就带着 etag 全部重读一次（都是 304）。重连、回到前台也全部校验一次。whoami（版本、中继额度）和已配对设备列表也随 bundle 读、被看着。
  - Hub 有待审批时，正在看着的会话不再另收应用内 notify（它自己从变化里出通知）；中继说它不在线（手机后台放掉了链路）的会话、自己说了在后台的会话（局域网、直连）改走推送。
  - 0.0.21 的 App 不带 watch，Hub 什么都不推，它照旧轮询；0.0.16 起的旧 Hub 没有 bundle 或不认 watch，新 App 照旧轮询（`oldhub.go`）。
- 压缩（`remote/compress.go`）：设备走任何远程线路（中继、局域网、私网）都请求 `Accept-Encoding: zstd, gzip`，Hub 优先用 zstd（最快档、128 KiB 窗口），只认 gzip 的设备用 gzip。事件流也压缩（只用 zstd，每个事件 flush 一次，整条流共用上下文，所以对话补丁越往后越省）。不到 128 字节的应答原样发。图片、压缩包、升级请求不压。旧 Hub 和 agentd 忽略这个头。
- 对话流：经中继时 App 请求 `/items?every=2000`，Hub 每 2 秒合成一个补丁发出；审批或问题的提出与回答、一轮结束、出错、用户的提示立即发（等 20 ms 收齐同一刻的事件）。局域网和本机不带 `every`，照旧 150 ms。镜像与折叠一致的保证不变（补丁仍按顺序，只是一次多带几个变化）。经中继时只跟随屏幕上的对话：页面最后一次读它之后 1 分钟停止跟随，再打开或收到变化时从上次的 seq 接着要（不重发整段）。
- 手机后台：App 切到后台立刻停止读取、停止跟随对话；30 秒后（`remote.ParkAfter`）放掉中继 WebSocket（会话不断）。中继告诉 Hub 设备离开，Hub 就不再给它发任何东西（发给离线设备的每条都会被中继存下计费），期间的提醒走推送。回到前台立刻重连中继链路，会话照旧，Hub 补发期间的变化，App 同时全部校验一次。能走局域网或私网时设备照旧改走直连（每 30 秒起探测，退到 5 分钟），中继就不再有流量。
- 手机后台（局域网、私网、直连）：没有中继替它说，手机切到后台时自己发 `{"get":[],"away":true}`（`remote.Client.Away`）。Hub 把这个会话当成不在：什么都不发，提醒走推送；它的下一个 bundle（回到前台时的校验）就算回来，Hub 补上期间的变化。旧 Hub 回一个空 bundle，照旧。后台里页面重建也不会重新跟随对话（`Live.parked`）。
- Hub 连不上：手机和远程来源不再按固定间隔重试，连续失败后从离线间隔起加倍，最长 10 分钟（`goneWait`）；回到前台立刻重试并从头算。网络变化时立刻重试还没做（MyGo 没有网络变化的回调）。
- 本机 Hub（桌面 App 自己的 agentd）：`LiveOptions.Changes` 订阅 agentd 的变化信号，有信号才读，前台另有 5 分钟一次的兜底；窗口隐藏（含关掉窗口留在后台）时只在信号后读，两次至少隔 30 秒，没有信号就不读。一小时：前台 60 次读取变 12 次，隐藏时 60 次变 0 次，变化 250 ms 到页面。
- 节点：Hub 不再每 3 秒向每个节点发 4 个请求。新节点有 `GET /v1/changes`（SSE，先发 `: changes`，之后每个变化一行 `data: <what>`，100 ms 合并），Hub 跟着它，有变化才读会话；连接信息和 ping 改为 30 秒一次。审批策略和模式的变化由 Hub 的信号推给节点，不再轮询。旧节点（404/405）或流 5 秒内断掉时，照旧每 3 秒轮询。闲着时 6 秒内对节点 0 次请求（以前约 6 次）。
- 中继通道：对 LAZY 对方，ACK 最多等 10 秒（重发要 20 秒），流式回复时手机大约 10 秒确认一次；帧只在链路断开时丢，断开重连后未确认的立即重发，所以重发计时器只是兜底。HTTP 空闲流不再按时关闭（关闭一条要两边各一条消息），随会话一起结束。
- 我的时区：设备只在自己的时区变了时才去设置一次（以前没设成功就每 10 分钟重试）。
- 唤醒合并：Hub 不推送时（旧 Hub），会话的状态事件触发的重读，一阵之内只读一次，两次至少隔 2 秒（中继 4 秒）；推送时唤醒只读本地，20 ms 后就读。打开的对话只靠事件流更新，用量、路由记录、检查点在打开时和每轮结束时才读。

**传输上的取舍和数字**（`app/client/traffic_test.go` 测得：synctest 里按真实计时器跑，计中继收到的消息和字节；目标写成了断言）：

| 场景 | 之前（消息 / 字节） | 现在（消息 / 字节） | 目标 |
|---|---|---|---|
| 连上并第一次读取（30 秒） | 17 / 14.2 KB | 15 / 12.7 KB | — |
| App 在前台闲置 1 小时 | 139 / 60.5 KB | 12 / 6.2 KB | ≤ 20 |
| Hub 上一个变化显示到页面 | 最长 2 分钟（轮询） | 55 ms（agentd 的信号 + 一条消息；没有信号时 0.58 s） | ≤ 0.5 s（没有信号 ≤ 1.5 s） |
| 电脑 App 在后台 1 小时（经中继） | 88 / 43.5 KB | 9 / 1.4 KB | ≤ 15 |
| 手机在后台 1 小时 | 7 / 0.4 KB | 1 / 39 B | ≤ 7 |
| 回到前台后看到变化 | 105 ms | 45 ms | ≤ 200 ms |
| 对话打开、回复流式输出 1 分钟 | 97 / 55 KB | 41 / 5.9 KB | ≤ 40 条/分钟 |
| 同上，每 10 秒一个审批 | 136 / 82 KB | 46 / 10.4 KB | ≤ 60 |
| 回复在不在屏幕上的对话里流式输出 1 分钟 | 与打开时差不多（离开后仍跟随 10 分钟） | 5 / 1.7 KB | ≤ 8 |

- 编解码：zstd 最快档在所有尺寸上都比 gzip 小、一样快：8 个会话的列表 3216 字节，gzip 454、zstd 409；200 个时 81146 字节，gzip 4209、zstd 2407。以旧应答为字典发差异：一个字段变化，8 个会话 38 字节，200 个 67 字节（deflate 的字典只有 32 KiB，200 个时要 3884）。11 字节的 `{"ok":true}` 用 gzip 变 36、zstd 变 24，所以 128 字节以下不压。
- 为什么等信号再重读：每秒重读一小时要醒 3600 次、读 3.5 万次；按信号，一个闲着的设备每小时醒 63 次、读 432 次（都是 60 秒一次的兜底），变化 55 ms 就到页面（以前 230 ms）。没有信号时才每秒检查。
- Hub 为差异保留的内容：压缩后保存，每个设备有上限。忙碌 Hub 的 24 个应答（200 个会话等，原样 82 KB）：1 个设备保留 12 KB，3 个设备 37 KB（以前原样保存，每个设备最多 4 MiB）。
- 真机线路实测（2026-12-15，iOS 模拟器上的开发版 App 经局域网连开发 Hub，5 个假会话，`tools/measure/netrate.sh` 计 App 进程的字节）：总览闲置每分钟 3.5–4 KB（审计时 95 KB）；对话打开、假 agent 每秒 10 次工具调用时每分钟约 50 KB（审计时 1.27 MB）；切到后台的第一分钟 124 字节（审计时 238 KB；修好局域网的“离开”之前 43.7 KB），第二分钟 0；回到前台立即重连，对话接着流。
- 为什么对话流是 2 秒：中继按条计费，150 ms 一条时一分钟近 80 条；2 秒一条、急的立即发，页面上读起来仍是连续的。

服务：`agentd`、`gateway`、`hub` 是 HTTP 服务——每个流就是一条 HTTP/1.1 连接，Hub 端用反向代理转发（改写 Host 为回环、去掉 Origin，所以 agentd 的本地限制照常生效；SSE 事件流和 WebSocket 升级可透传），并按权限过滤方法和路径。`HandleStream(name, perm, fn)` 注册原始字节流服务（终端等）。

终端服务 `term`（`remote.TermService`，view 权限即可打开）：流上是帧 `kind(1) | 长度(4, 大端) | payload`，kind 1 为终端字节、2 为 JSON 控制消息。客户端的第一帧是控制消息 `{"t":"open", session, name, cols, rows, no_create, readonly}`；之后与 agentd 的终端 WebSocket 相同（`hello` → 最近输出 → 实时输出、`resize`、`exit`、`error`；客户端发 `resize`）。权限低于 full 的设备被强制为只读且不能开新终端（终端不存在时返回 `error`）。经 `agentd` HTTP 服务访问终端 WebSocket 时同样要求 full，除非带 `readonly=1`。Hub 自身 API（`hub`）：`GET /v1/whoami`、`PUT|DELETE /v1/push`（登记推送目标）、`GET /v1/devices`、`GET /v1/sessions`、`POST /v1/offers`（为另一台设备开配对码：权限不超过自己的，路由用 Hub 自己的监听地址与 relay，有效 10 分钟，配对记录的 `paired_by` 是开码的设备）、`PUT /v1/devices/{id}/perm`、`POST /v1/devices/{id}/revoke`（改或撤销另一台设备，不能改或撤销自己；不超过自己的权限）；除前两项外都需 full（`remote.HubPolicy`）。不认识后三项的旧 Hub 回 404/405，客户端报 `ErrHubTooOld`。在加入了别的 Hub 的电脑上：`paddock devices pair --remote`。

端口转发服务 `forward`（`remote.ForwardService`，仅 full 权限）：每条流承载一条 TCP 连接，去往 Hub 所在机器回环地址上的一个端口，或经 Hub 中转去往某个节点的回环端口（agent 在那里启动的 `http://localhost:3000` 之类）。目标写在流的 OPEN 头 meta 里：`node`（空为 Hub 本机）、`host`（只允许 `127.0.0.1` / `localhost` / `::1`）、`port`，以及可选的 `check: "1"`（只问是否允许，不建立连接）。Hub 先回一个字节 `0x01` 表示接通，之后流即连接本身；拒绝时以原因 reset 这条流。策略（`remote.CheckForward`）：只给 full 设备；只转发回环地址；低于 1024 的端口默认拒绝，除非 Hub 上的 `PADDOCK_FORWARD_PORTS`（如 `80,443`）列出。设备侧 `Client.Forward` 在本机 `127.0.0.1:<空闲端口>` 开监听，每个接入的连接变成一条这样的流；`Forwards` 列出，`CloseForward` 关闭，连接关闭（退出应用、换 Hub）时全部结束。去节点的连接由 Hub 的 agentd 中转：`POST /v1/nodes/{name}/tunnel?host=&port=`（`Upgrade: paddock-tunnel`，101 之后即 TCP 字节流），SSH 节点走 `direct-tcpip`，拨入节点走通道 `paddock-forward`（节点侧同样只拨回环地址）；这个 HTTP 端点只给 Hub 本机的进程，`AgentdPolicy` 对所有设备一律拒绝，设备只能经 `forward` 服务。旧 Hub 没有这个服务时流被以 `unknown service` reset，客户端报“Hub 版本过旧”。

桌面端也当节点（Devices 页「也在这台电脑上运行智能体」）：来源是另一台电脑的 Hub 时，应用先问 `GET /v1/nodes/invite`（仅 full；返回 Hub 接受拨入节点的端口（App、`paddock hub start` 和 `paddock hub start --only agents` 都用 `:3538`；`:3537` 是手机和设备连 Hub 的端口），0 为不接受；旧 Hub 把这个路径当成名为 invite 的节点而报错，开关就不显示），再 `POST /v1/nodes/invite` 要一个邀请码，然后在自己进程里跑节点（`nodes.StartLocal`：与 `paddock hub join` + `paddock hub start --only agents --node` 同一条路径），家目录在应用数据目录的 `node/<hub id>` 下，agentd 与网关都用回环上的空闲端口（不占 3535/3536）。节点到 Hub 的 TLS 连接走设备链路上的转发（`Client.DialForward` 到 Hub 本机的拨入端口），所以经中继也能加入。设置里记下 `node_of`，来源仍是这个 Hub 时下次启动自动再开；换来源或退出应用时节点停止；关掉开关等于 `paddock devices machines remove NAME --stop`。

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

Hub 的 mDNS 应答（`relay/mdns.go`）只回答 Paddock 自己的服务类型和实例名，不单独回答主机名，也不碰别的名字。按 RFC 6762：从哪个网卡收到查询就只在那个网卡上回答，只带那个网卡的地址；同一网卡上的组播应答至少隔 1 秒；提问方已经带着我们的记录（剩余 TTL 过半）就不回答；带 QU 位或来自非 5353 端口的查询单播回给提问方。

### 10.6 中继（`relay/`，Cloudflare Worker + Durable Objects）

- `GET /v1/rooms/{HubID}/hub` 与 `/device`，WebSocket；令牌放 `Authorization: Bearer` 或 `?token=`。令牌 = `base64url(claims).base64url(Ed25519 签名)`，签名内容 `paddock-relay-v1.` + claims，claims `{hub, sub, iat, exp}`；`sub` 为 `hub`（Hub 每次连接自签，14 分钟；Worker 最多认 15 分钟。Hub 在到期前 2 分钟先连上新的，房间关掉旧的（4000），不再等到 4001 被踢）、`dev:<设备ID>`（配对时下发、每次连接刷新，30 天）、`pair:<邀请ID>`（随邀请过期）。Worker 在唤醒 DO 之前验签、查角色、限制寿命，并按 IP 限制连接频率（`[[ratelimits]]`）。
- 一个 Hub 一个 DO 房间，WebSocket Hibernation（`ping`→`pong` 由运行时自动应答，不唤醒 DO）。Hub↔房间二进制帧：`0x01 SEND/FROM | u8 len | peer | payload`、`0x02 UP`、`0x03 DOWN`；设备只收发裸 payload。payload 是下面的 channel 帧里包着 Noise 密文，中继读不到内容。
- 对方离线时帧存在 DO 存储里（默认 120 秒、最多 512 帧 / 1 MiB，丢最旧），重连时按序补发；alarm 清理过期。
- 限制：每连接帧率 / 字节率令牌桶（超限关闭 4029），每房间最多 32 台设备，单帧 70 KiB，令牌过期关闭 4001，同一 peer 新连接顶掉旧连接（4000）。Hub 可发 `{"t":"revoke","peer":"dev:…","until":…}`，房间立即断开该设备（4003）并拒绝到期为止。
- **channel 帧**（Go 端，`internal/relay/channel.go`）：`session id(8) | kind(1) | seq(8) | body`，kind 1 DATA / 2 ACK / 3 CLOSE / 4 CAPS / 5 BATCH。WebSocket 断线重连后重发未确认的帧、按 seq 去重，重复 ACK 触发快速重传，所以 Noise 会话（和上面的终端流）能跨网络切换存活。双方用 CAPS 声明能力：bit 1 BATCH（0.0.14 起，多帧合成一条消息），bit 2 LAZY（0.0.22，20 秒才重发，所以给它的 ACK 可以等 10 秒）。合批：安静之后的帧等 15 ms（一个请求或应答的几帧一起走）；对方没有发来数据、帧还在不断来（正在写的回复）时等 200 ms，对 LAZY 的对方逐次加倍到 1 秒。欠对方的 ACK 跟着数据一起走。0.0.14–0.0.21 的对方 2 秒重发，照旧 400 ms 内给它 ACK。Hub 只给中继说在线的设备重发（离线时房间存下的每帧都计费），设备回来（UP）或链路换新后再补发。设备可以有意放掉链路（`DeviceConn.Park`，手机在后台）：不重拨、不放弃，有东西要发或 `Unpark` 时立即重连，会话不断。放掉期间 ping 和 10 秒的重发检查随链路一起停；重发和 ACK 也不发（否则会把链路拉起来），回来后由重连补发。手机只在真的进入后台（`Power.OnSuspend`）时才算离开，系统弹窗、控制中心这类短暂的非活动状态不算。
- **换中继**：Hub 在每次连接时下发 `{"t":"addrs","relay":…}`（没有中继时为 `"off"`），设备存下后续都按新地址连；正走中继的会话发现中继变了，立即切到直连或新中继（旧会话做完手头的请求再关）。Hub 离开的中继记在 `relay-moves.json`，此后 14 天仍挂在旧中继上，只为把离线期间没收到消息的设备引到新中继。超过宽限期：设备回到 Hub 所在网络时由局域网直连学到新中继；否则连接错误带上提示（`remote.UnreachableError.Hint`：`offline` 本机离线、`hub-away` 中继在但 Hub 不在、`repair` 需要重新配对），界面据此引导。`Server.SetRelay` 可不重启地换中继并通知已连接设备。

### 10.7 推送

Hub 有待审批时（`paddock hub start` 或托管 Hub 的桌面 App 从「需要你」队列发现新审批时：同一进程里有变化就读，否则每 3 秒查 agentd；App 里关掉 设置 › 通知 › 审批 则不发）：已连接的设备收到应用内 `notify` 消息；其余登记了推送目标、权限至少为 approve 的设备，经中继发推送。Hub 发 `{"t":"push","to":[{"platform":"apns|fcm","token":…}],"title","body","badge","collapse"}`，Worker 用 Worker secrets 里的凭证调 APNs（ES256 JWT，HTTP/2 API）/ FCM HTTP v1（服务账号 JWT 换 OAuth 令牌），回 `push_result`；失效的 token 由 Hub 自动清除。公开内容是简短摘要，每房间每 10 分钟最多 120 条。

新版手机通过配对后的加密连接登记设备为该 Hub 生成的 256 位预览密钥及语言。Hub 用 AES-GCM 为每个接收设备加密一行中英文事件详情。中继将密文交给 APNs 通知服务扩展或 FCM 数据消息处理器。解密失败时显示手机语言的简短提示。旧 Hub 或旧手机继续用原有摘要。

iOS 发布需给 `ing.paddock.app` 和 `ing.paddock.app.NotificationService` 开启同一个 `group.ing.paddock.app.push` App Group，并在发布工作流配置更新后的 `IOS_PROFILE` 与 `IOS_NOTIFICATION_PROFILE`。Android 构建可以用仓库变量 `PADDOCK_FIREBASE_PUSH` 提供公开的 Firebase 客户端 JSON（`projectId`、`appId`、`apiKey`、`senderId`）。服务账号只在中继保存。

### 10.8 部署中继（以后放到 paddock.ing 域名下）

1. `cd relay && npm install`；`npx wrangler login`（Cloudflare 账号，免费计划即可使用 SQLite 后端的 Durable Objects）。
2. 改 `wrangler.toml`：`[[ratelimits]].namespace_id` 换成账号内唯一的整数；域名接入 Cloudflare 后打开 `routes = [{ pattern = "relay.<域名>", custom_domain = true }]`；`APNS_TOPIC`（App 的 bundle ID）、`APNS_TEAM_ID`、`APNS_KEY_ID`。
3. APNs：Apple Developer → Certificates, Identifiers & Profiles → Keys → 新建勾选 "Apple Push Notifications service" 的 Key，下载 `AuthKey_<KEYID>.p8`；`npx wrangler secret put APNS_KEY_P8 < AuthKey_<KEYID>.p8`。开发版 App（`mygo dev`）登记的 token 带 `sandbox: true`，发布版（`mygo build`：TestFlight / App Store）走生产环境。
4. FCM：Firebase 控制台建项目、加 Android App；项目设置 → 服务账号 → 生成新的私钥（JSON）；`npx wrangler secret put FCM_SERVICE_ACCOUNT < service-account.json`。（如果 Workers 的出站请求到 APNs 不能用 HTTP/2，iOS 也可以改走 FCM：把 APNs Key 上传到 Firebase，iOS App 用 FCM token 登记 `platform: "fcm"`。）
5. `npx wrangler deploy`。Hub 默认用 `wss://relay.paddock.ing`（`internal/relay.DefaultURL`）；换自己的中继：`~/.paddock/remote.json` 写 `{"relay": "wss://relay.<域名>"}`，或 `PADDOCK_RELAY=…`、`paddock hub start --relay …`；`"off"` 关掉中继。
6. 本地开发：`npx wrangler dev`（ws://127.0.0.1:8787），secrets 放 `relay/.dev.vars`；测试：`npm test`（vitest，在 workerd 里跑）；端到端：`PADDOCK_E2E=1 go test ./cmd/paddock -run E2E -v`（自动起 wrangler dev，Hub、客户端两个进程经中继和局域网通信）。对线上中继：`PADDOCK_REAL_RELAY=1 go test ./internal/hubserve -run RealRelay -v` 和 `cd app && PADDOCK_REAL_RELAY=1 go test -run TestAppHubRealRelay -v .`（临时主目录，Hub 只监听回环，设备只走中继配对并建会话；不登记推送目标，不会给任何手机发推送）。
