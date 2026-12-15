# 用量报告：为什么 Paddock 开的 Claude Code 会话缓存写入多（2026-12-13，队友「用量」调查，主控整理）

## 证据
- 最近 30 天本机会话记录：Paddock 开的会话（`sdk-ts`，经 ACP 适配器 → 网关 → Claude bridge）新写入缓存占输入 15–30%，每条消息 11k–20k；以前的会话（`sdk-cli`）1–8%，每条 3.5k–6.5k。
- 抽样三个会话：219ac9a6（648 次请求、写入 8.64M、35 次断缓存）、87f83b14（409 次、45 次断）、7d5f311f（105 次、20 次断）。
- 12-12 的 Hub 日志：837 次整段重发、361 次新开运行、81 次等待中的运行被挤掉。
- "断缓存"：bridge 没接着原来的运行，而是新开一个，把整段对话当一条消息重发；新运行只命中系统提示和工具（17–20k），整段历史（60k–540k）按 1 小时 TTL 重写（2× 输入价）。

## 原因（按影响排序）与修法
1. **请求末尾的 `role:system` 消息让等待中的运行接不上（已证实，最大）。** Claude Code 在 tool_result 后面追加 "# Environment update"（cd 之后）、"user hasn't heard from you" 等 system 消息；`findWaiting`、`lastResults`（internal/claudebridge/bridge.go）、`nextTurn`/`findIdle` 要求最后一条是 user，于是重开运行。三个会话里这类请求 100% 断缓存，占断缓存写入的 17–70%。
   - magpie 做法（`internal/gateway/claude_subscription.go` 的 `saidWithResults`、`withTaskNotices`）：从最后一条 assistant 往后扫，跳过 system；只转发用户中途说的话、后台任务通知、`<agent-message>`；Environment update 等丢弃。
   - 修法：照 magpie 跳过末尾 system/developer；只转发那三类；新开运行时杀掉还在等同一批 tool_use 的旧运行；加 [tool_result, system "# Environment update…"] 的测试。预计省断缓存写入约一半。
2. **新运行系统提示里的工作目录跟着 cd 走（代码已确认）。** `clientWorkDir`（render.go）取最后一个目录，写进系统文件（start.go `cwdNote`）。magpie 的 `clientNamedWorkPlace` 故意取第一个。修法：取第一个。
3. **等待中的运行被挤掉、对话中途工具集变化（很可能，未完全证实）。** "let go to make room" 117 次、"every place is taken" 129 次；ToolSearch 载入延迟工具后 `!r.offers(tools)` 让对话换到新运行。修法：先挤空闲/挂起的，再挤上下文最小的等待者；团队工具一开始就不延迟；每次新开运行记日志写原因。修完 1 后再量，预计再省 20–40%。
4. **IdleKeep 10 分钟 vs 缓存 1 小时（小，约 5%）。** 内存允许时调到约 55 分钟。
5. **额度池换账号（小，<5%）。** 只在用完时换，约 5 次；可改成只在轮次边界换。`cache_control` 原样到达 Anthropic。
6. **其他**：顾问（fable）每次咨询都整段重写；无工具的旁路调用（标题、摘要）每次新开。

## 不是 Paddock 造成的
1 小时 TTL（2× 写入价）是 Claude Code 自己的 `extended-cache-ttl` 选的。

## 顺序
先修 1、2（照 magpie，带单测）→ 加"为什么新开运行"的日志、重新量一个长会话 → 再做 3、4。

## 补充：直连 Claude Code 的两种运行方式（0.0.22）
直连的 Claude Code 对话以前都用 `-p`（`entrypoint` 为 `sdk-cli`）。`-p` 的请求可能比终端里的交互模式多用套餐额度（anthropics/claude-code#97074）。0.0.22 起，订阅账号默认用「省额度」：在伪终端里跑真正的交互模式，请求就是终端里的（`entrypoint` 为 `cli`）。API Key 和经网关的总是用「兼容」（`-p`），按 token 计费，两种一样贵。

- 换来的：回复一段一段出现，不逐字；后台任务的事件、速率提醒、每轮费用没有；命令、换模型后的那一轮用兼容跑。
- 起不来或坏了，那一轮自动用兼容，对话里说原因；同一个账号退避几分钟再试。
- 省多少还没量。`tools/measure/claude-modes.sh` 在同一个账号上把同一个短任务各跑几次，读 5 小时窗口前后的百分比。窗口按整数百分比报，短任务要跑几次才看得出差别。主人自己决定什么时候在哪个账号上跑。
- 细节见 [AGENTS.md](AGENTS.md) 的「Claude Code 的两种运行方式」。
