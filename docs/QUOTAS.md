# 订阅、Coding Plan 与 API 额度对照

> 资料核对日期：2026-12-06，来源为各厂商官方定价和文档页。标"未核实"的是只在第三方页面看到或厂商未公开的数字。
> 这些规则变化很快，写进代码前请再核对一次；Paddock 以运行时读到的响应头、429 和额度接口为准，不硬编码上限。

## 一、变化要点

- **Claude**：Max 20x 已改名 **Ultra**（$200），已验证账号**没有 5 小时窗口**，只有周上限；Max（$100）和 Ultra 附带同额的 API 额度（只能在 Console 组织里用，不能用于 Claude Code）。
- **ChatGPT**：Pro（$100/$200/$500）**没有 5 小时窗口**，只有周额度；Plus 和 Business 是 5 小时 + 周。
- **GitHub Copilot**：取消"高级请求"，改为 **AI Credits**（1 credit = $0.01，按 token 计），每月 1 号 UTC 0 点重置，不结转。
- **Google**：个人订阅的 **Gemini CLI 已于 2026-06-18 换成 Antigravity CLI**，额度按算力每 5 小时恢复，另有周上限。
- **Cursor**：已并入 X Subscription，以 Grok Build 销售。
- **国内**：多数从"按次数"改成**按月积分或 token 池**；百度、阶跃停售了按次数的 Coding Plan。

## 二、国际订阅

| 订阅 | 月费 | 计量 | 窗口 | 能否用接口查额度 |
|---|---|---|---|---|
| Claude Pro | $20 | Pro 的倍数，不公布具体数字 | 5 小时（从第一条消息起）+ 周 | 否（只有 `/usage` 和网页） |
| Claude Max | $100 | 5 倍 Pro；Fable 有单独周上限 | 5 小时 + 周 | 否 |
| Claude Ultra | $200 | 每周 10 倍 Pro | **仅周** | 否 |
| Claude Team 标准 / 高级 | $25 / $125 每席 | 高级 = 5 倍标准 | 5 小时 + 周 | 否 |
| ChatGPT Plus（Codex） | $20 | 每 5 小时的本地消息数，按模型不同（如 GPT‑6.2 Sol 17–180 条） | 5 小时 + 周 | 否（Paddock 用 Codex 的 `wham/usage`，已接入） |
| ChatGPT Pro | $100 / $200 / $500 | 周额度；Fast 模式 2.5 倍消耗 | **仅周** | 同上 |
| ChatGPT Business | $25 每人 | 同 Plus + 工作区积分 | 5 小时 + 周 | 管理员 Analytics / Cost API |
| Copilot Pro / Pro+ / Max | $10 / $39 / $100 | AI Credits 1,500 / 7,000 / 20,000 | 月（1 号重置） | **是**：`GET /users/{u}/settings/billing/ai_credit/usage` |
| Copilot Business / Enterprise | $19 / $39 每席 | 每人 1,900 / 3,900 credits，组织内共享 | 月 | 是（组织 / 企业级接口） |
| Google AI Pro | $19.99 | Antigravity 算力额度 | 5 小时 + 周 | 否 |
| Google AI Ultra | $99.99 / $199.99 | 5 倍 / 20 倍 Pro | 5 小时 + 周 | 否 |
| Gemini Code Assist | — | 每人每天 1,500 / 2,000 次；免费登录 1,000 次 | 天 | 否 |
| X Subscription（Grok + Grok Build） | $8 / $30 / $100 / $200 | 应用与 Grok Build 共用一个池子 | 周（未核实） | 未核实 |
| Mistral Le Chat Pro | $14.99 | 月额度，不公布数字 | 账单周期 | 仅企业版 |

## 三、国内 Coding Plan / Token Plan

| 套餐 | 档位与月费 | 计量 | 窗口 | Paddock 预设 | 额度接口 |
|---|---|---|---|---|---|
| 智谱 GLM Coding Plan | Lite $18 / Pro $80 / Max $168（人民币价未核实） | **积分**：5 小时 2,000 / 12,000 / 28,000；周 10,000 / 60,000 / 140,000 | 5 小时滚动 + 周（从下单日算）；闲时和周末五折，高峰为工作日 14–18 点 | `zhipu` / `zai`，plan=`coding` | 仅控制台（社区发现的接口未公开） |
| Kimi Code 会员 | Plus ¥99 / Pro ¥199 / Max ¥699 / Ultra ¥1,399 | 与 Kimi 其他功能共享的月度池 + 速率限制 | 5 小时滚动 + 月；新档位无周上限 | `kimi-code`，plan=`cn` / `global` | CLI `/usage` |
| MiniMax M Plan | ¥49 / ¥119 / ¥469（未核实） | Go 的倍数（国内 1 / 3 / 12 / 33 倍） | 5 小时 + 7 天，都从首次使用起算 | `minimax`，plan=`cn` / `global` | **是**：`GET /v1/token_plan/remains`（Bearer 套餐 Key） |
| 阿里云百炼 Coding Plan | Pro ¥200（首月 ¥39.9，每天 9:30 限量补货） | **次数**：5 小时 6,000 / 周 45,000 / 月 90,000 | 5 小时滚动；周一 0 点；月按订阅日 | `bailian`，plan=`coding`（Key 以 `sk-sp-` 开头） | 仅控制台 |
| 阿里云 Token Plan（个人） | ¥39 / ¥79 / ¥139 / ¥312 | 月积分 20k / 45k / 80k / 200k | 月；夜间 22–8 点优惠 | `bailian`，plan=`token-plan` | 仅控制台 |
| 火山方舟 Coding Plan | Lite ¥40 / Pro ¥200（未核实） | Pro = 5 倍 Lite | 5 小时 + 周 + 月（未核实） | `volcengine`，plan=`coding` | 仅控制台 |
| 火山方舟 Agent Plan | ¥40 / ¥200 / ¥500 / ¥1,000（未核实） | 月 AFP 积分 2 万起 | 5 小时 + 周 + 月 + 每日视觉额度 | `volcengine`，plan=`agent` | BytePlus 有接口（未核实） |
| 腾讯 TokenHub Token Plan | ¥39 / ¥99 / ¥299 / ¥599 | 月积分 780 / 1,980 / 5,980 / 11,980 | 购买起一个月；无 5 小时和周窗口 | `tencent`，plan=`plan` | 仅控制台 |
| 腾讯混元 Hy Token Plan | ¥28 / ¥78 / ¥238 / ¥468 | 月积分 560 / 1,560 / 4,760 / 9,360（仅混元模型） | 同上 | `tencent`，plan=`plan` | 仅控制台 |
| 百度千帆 Token Plan | ¥9.9 / ¥39 / ¥100 / ¥200 / ¥600 | 月 token 或积分 | 月（5 小时和 7 天上限目前暂停） | `qianfan`，plan=`personal` / `team` | 仅控制台 |
| 阶跃 Step Plan | ¥99 / ¥199 / ¥399 | 月积分；工作日高峰 step‑5 双倍消耗 | 月 | `stepfun`，plan=`plan-cn` | 未公开 |
| 小米 MiMo Token Plan | ¥39 / ¥99 / ¥329 / ¥659 | 月积分；0–8 点 0.8 倍 | 月，用完即停 | `xiaomi`，plan=`plan-cn` / `plan-sgp` | 仅控制台 |
| 华为云 MaaS Token Plan | ¥59 / ¥149 / ¥399 / ¥799 | 月 token 5000 万 – 8.8 亿 | 购买起一个月 | `huawei`，plan=`plan` | 仅控制台 |
| DeepSeek | 无订阅，预付费 API | 按 token；闲时五折（高峰为工作日 9–12、14–18 点） | — | `deepseek` | **是**：`GET /user/balance` |
| 硅基流动 | 按量，部分小模型免费 | 按 token | — | `siliconflow` | **是**：`GET /v1/user/info` |
| 魔搭 API-Inference | 免费 | 每天约 2,000 次、单模型 500 次（第三方数据） | 每天 0 点 | `modelscope` | 未发现 |

## 四、按量 API 旗舰价（每百万 token，输入 / 输出）

| 厂商 | 模型 | 价格 |
|---|---|---|
| Anthropic | Opus 5.5 / Sonnet 5.5 / Fable 5.2 | $4 / $20；$2 / $10；$8 / $40 |
| OpenAI | GPT‑6.2 Sol / Astra / GPT‑5.3‑Codex | $2 / $10；$8 / $40；$1.75 / $14 |
| Google | Gemini 4 Neon / Carbon | $3 / $15；$4 / $20 |
| xAI | grok‑4.7 | $2 / $6（20 万 token 以内） |
| DeepSeek | v4‑pro / flash（高峰） | ¥9 / ¥27；¥2 / ¥8 |
| 智谱 | GLM‑5.4 | $1.40 / $4.40 |
| MiniMax | M4 | $0.80 / $3.10 |
| 阿里云 | qwen4‑max | ¥10 / ¥30 |
| 腾讯 | Hy4 | ¥6 / ¥18（年底前五折） |
| 百度 | ERNIE 5.1 | ¥4 / ¥18（32k 以内） |
| 阶跃 | step‑5 | ¥7 / ¥20 |
| 小米 | mimo‑v2.6‑pro | ¥3 / ¥6 |

## 五、对 Paddock 的影响

1. **额度查询接入优先级**：Codex（已完成）→ MiniMax `token_plan/remains` → DeepSeek 余额 → 硅基流动余额 → Copilot AI Credits。其余厂商只能靠响应头、429 错误体里的重置时间和本地累计来估算。
2. **窗口模型要通用**：同时支持 5 小时滚动、周（固定日或从下单日算）、月（订阅日）、天、"仅周"几种，并支持闲时折扣系数（智谱、阿里、小米、DeepSeek）。`pool.Window` 已有 `window_minutes`，需要再加窗口类型和折扣时段。
3. **使用条款**：阿里云、腾讯（国际站）、华为云写明套餐只能在受支持的 AI 编程工具里交互使用，禁止脚本和批量调用。Paddock 转发的是 Agent 的交互请求，但"多账号轮换"这类用法仍需用户自己对照各家条款判断。
4. **模型代际**：预设里的模型列表优先实时从厂商 `/models` 拉取，静态列表只作兜底。

## 来源

claude.com/pricing · support.claude.com/en/articles/11647753 · claude.com/changelog/ultra-plan · learn.chatgpt.com/docs/pricing · docs.github.com/copilot/concepts/billing/usage-based-billing-for-individuals · antigravity.google/docs/plans · docs.cloud.google.com/gemini/docs/quotas · grok.com/news/x-subscription · mistral.ai/pricing · docs.bigmodel.cn/cn/coding-plan/overview · docs.z.ai/devpack/overview · kimi.com/code/docs/kimi-code/membership.html · platform.minimax.io/docs/m-plan/usage-rules.md · help.aliyun.com/zh/model-studio/coding-plan-overview · help.aliyun.com/zh/model-studio/token-plan-personal-overview · volcengine.com/activity/codingplan · cloud.tencent.com/document/product/1823/130060 · cloud.baidu.com/doc/qianfan/s/Dmrabu8b6 · platform.stepfun.com/docs/zh/step-plan/pricing.md · support.huaweicloud.com/Token-plan-maas/tokenplan-maas-0001.html · api-docs.deepseek.com/quick_start/pricing · docs.siliconflow.com/en/api-reference/userinfo
