package client

import (
	"reflect"
	"sync/atomic"
)

// Language is the pages' language ("zh" or "en"), set before a source is
// made. With "zh" the sample workspace's prose reads in Chinese (names of
// products, models, machines and commands stay as they are), and agentd is
// asked for split line names in it.
func Lang() string { return lang.Load().(string) }

// SetLanguage sets the language and whether the sample's role names are in
// English (the app sets both for pages in English); any goroutine may call
// it or read them.
func SetLanguage(l string, englishRoles bool) {
	lang.Store(l)
	rolesEn.Store(englishRoles)
}

func setLang(l string) { lang.Store(l) }

var (
	lang    atomic.Value
	rolesEn atomic.Bool
)

func init() { lang.Store("en") }

// EnglishRolesOn reports whether the sample's role names are in English.
func EnglishRolesOn() bool { return rolesEn.Load() }

// zh gives s in the sample workspace's language.
func zh(s string) string {
	if Lang() == "zh" {
		if v, ok := mockZh[s]; ok {
			return v
		}
	}
	return s
}

// zhAll puts every string held in v (a pointer) that mockZh knows into
// Chinese. Only whole strings match, so IDs and paths are left alone.
func zhAll(v any) {
	if Lang() != "zh" {
		return
	}
	zhValue(reflect.ValueOf(v))
}

func zhValue(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			zhValue(v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Field(i); f.CanSet() {
				zhValue(f)
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			zhValue(v.Index(i))
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			e := v.MapIndex(k)
			if e.Kind() == reflect.String {
				if t, ok := mockZh[e.String()]; ok {
					v.SetMapIndex(k, reflect.ValueOf(t).Convert(e.Type()))
				}
				continue
			}
			// Map values are not addressable: walk a copy, put it back.
			c := reflect.New(e.Type()).Elem()
			c.Set(e)
			zhValue(c)
			v.SetMapIndex(k, c)
		}
	case reflect.String:
		if t, ok := mockZh[v.String()]; ok && v.CanSet() {
			v.SetString(t)
		}
	}
}

var mockZh = map[string]string{
	// The sample's task descriptions (mock_names.go) and a tool's title.
	"Map the sign-in flow: routes, handlers and the session store.":                                                 "梳理登录流程：路由、接口和会话存储。",
	"Run go test ./internal/auth/... and report failures.":                                                          "运行 go test ./internal/auth/... 并汇报失败。",
	"Add BeginLogin/FinishLogin in internal/auth with discoverable credentials. Contract in docs/auth.md §4.":       "在 internal/auth 里加上 BeginLogin/FinishLogin，支持可发现凭据。接口约定见 docs/auth.md §4。",
	"Passkey button on /signin using the challenge endpoint; fall back to password if the browser has no WebAuthn.": "在 /signin 加通行密钥按钮，调用挑战接口；浏览器不支持 WebAuthn 时退回密码登录。",
	"Check replay protection and challenge expiry once Backend lands.":                                              "后端合入后，检查重放保护和挑战过期。",
	"Pricing page: three variants, pick the best.":                                                                  "定价页：做三个方案，选出最好的。",
	"Make variant B of the pricing page: a comparison table first.":                                                 "做定价页方案 B：先放对比表。",
	"Make variant C of the pricing page: plans as cards with an FAQ.":                                               "做定价页方案 C：套餐做成卡片，附常见问题。",
	"Fix the flaky quota polling test.":                                                                             "修复额度轮询那个时好时坏的测试。",
	"Move CI to arm64 runners.":                                                                                     "把 CI 迁到 arm64 机器上。",
	"Waiting for the handlers to land.":                                                                             "等待接口合入。",
	"Run go test ./internal/auth/...":                                                                               "运行 go test ./internal/auth/...",
	// Rules (mock_autorules.go)
	"Backend done → security review":                               "后端做完 → 安全审查",
	"Review the change for security problems before it is merged.": "合并前检查这次改动有没有安全问题。",
	"Security review was busy with another turn":                   "安全审查正在忙另一轮",
	"Keep main green": "保持 main 通过",
	"Run by hand":     "手动运行",
	"Answer review comments and fix CI until it is merged.": "回复审查意见、修好 CI，直到合并。",
	"CI check \"test\" failed on PR #218":                   "PR #218 的 CI 检查 \"test\" 失败",
	// Background tasks, the goal and the review (mock_background.go)
	"Start the web dev server": "启动 Web 开发服务器", "Run the auth tests": "运行认证测试",
	"The quota polling test passes 200 runs in a row": "额度轮询测试连续 200 次通过",
	"Two issues in the polling fix.":                  "轮询修复里有两个问题。",
	"Stop the ticker when the poller exits":           "轮询器退出时停止 ticker",
	"The ticker started in run is never stopped, so each restart of the poller leaks one and the test's goroutine count grows.": "run 中启动的 ticker 从未停止，轮询器每重启一次就泄漏一个，测试里的 goroutine 数不断增长。",
	"Read the clock through pool.Now": "通过 pool.Now 读取时钟",
	"The test sleeps on the wall clock while the poller reads pool.Now; move the test's clock instead of sleeping.": "测试按真实时钟睡眠，而轮询器读的是 pool.Now；应拨动测试时钟而不是睡眠。",
	"Working toward the goal.": "正在朝目标推进。",
	"Sign-in UI":               "登录页 UI", "Backend API": "后端接口", "Load study": "性能调研", "Legacy cleanup": "遗留问题",
	"Interface line": "界面", "Research line": "调研", "Testing line": "测试", "Build line": "实现",
	// Tasks, projects, agents
	"Passkey sign-in for the web app":               "Web 端通行密钥登录",
	"Pricing page: three variants, pick the best":   "定价页：三个方案择优",
	"Fix the flaky quota polling test":              "修复不稳定的额度轮询测试",
	"Document the pool's quota windows":             "写清额度池的额度窗口",
	"Move CI to arm64 runners":                      "CI 迁移到 arm64 运行器",
	"Ranking model experiment":                      "排序模型实验",
	"Remove the old login fixtures":                 "清理旧的登录测试数据",
	"Side question without derailing the task":      "旁支问题，不打断主任务",
	"Tried it alone: handlers + form in one branch": "单独尝试：接口和表单放在同一分支",
	"Lead":                              "主控",
	"Morning CI check":                  "每天早上看一眼 CI",
	"You asked for a daily look at CI.": "你说过每天要看一眼 CI。",
	"Backend":                           "后端",
	"Frontend":                          "前端",
	"Reviewer":                          "评审",
	"Test runner":                       "测试",
	"Variant A":                         "方案 A",
	"Variant B":                         "方案 B",
	"Variant C":                         "方案 C",
	"Claude Code · Variant A":           "Claude Code · 方案 A",
	"Codex · Backend":                   "Codex · 后端",
	"Antigravity CLI · Frontend":        "Antigravity CLI · 前端",
	"Security review":                   "安全审查",
	"Fork · solo":                       "分叉 · 单人",

	// Side questions (mock_side.go)
	"Read the conversation so far": "读取了目前的对话",
	"%s is still at it: %s. Nothing was changed to answer this, and the main conversation goes on as it was.": "%s 还在忙：%s。回答这个问题没有改动任何东西，主对话照常进行。",
	"%s is waiting for the next instruction. Nothing was changed to answer this.":                             "%s 在等下一条指示。回答这个问题没有改动任何东西。",
	"The side conversation, carried over:":                                                                    "带过来的旁支对话：",

	// What agents are doing
	"Applying your note":                                "正在采纳你的补充",
	"Reading your message":                              "正在阅读你的消息",
	"Starting in a new worktree":                        "在新工作区中启动",
	"Reading the codebase":                              "正在阅读代码库",
	"Turn cancelled":                                    "本轮已取消",
	"Checking challenge expiry paths":                   "检查挑战过期的分支",
	"Checking contrast in dark mode":                    "检查深色模式对比度",
	"Comparing the three variants":                      "对比三个方案",
	"Merging B's table with A's FAQ":                    "合并 B 的表格与 A 的常见问题",
	"Reviewing Backend's WebAuthn handlers":             "审查后端的 WebAuthn 接口",
	"Writing review notes for Backend":                  "为后端撰写审查意见",
	"Running 48 tests (31 passed)":                      "运行 48 个测试（31 个通过）",
	"Re-running TestFinishLoginExpired":                 "重跑 TestFinishLoginExpired",
	"Drafting the results section":                      "撰写结果部分",
	"Reading the round 2 metrics":                       "阅读第 2 轮指标",
	"Scoring checkpoint 2 on the held-out set":          "在留出集上评估检查点 2",
	"Waiting for round 3 metrics":                       "等待第 3 轮指标",
	"Waiting for the handlers to land":                  "等待接口合入",
	"Queued until build-server is free":                 "排队中，等 build-server 空闲",
	"Kimi Code weekly limit reached; switched to queue": "Kimi Code 周额度用尽，已转入排队",
	"Wants to run npm install":                          "想执行 npm install",
	"Delivered variant B":                               "已交付方案 B",
	"Fixed: guarded concurrent polls with a mutex":      "已修复：用互斥锁保护并发轮询",
	"Mapped auth flow (14 files)":                       "已梳理登录流程（14 个文件）",
	"Dropped 1,204 duplicate rows":                      "已去除 1,204 条重复数据",
	"Epoch 3 done, loss 0.214. Checkpoint saved.":       "第 3 轮训练完成，loss 0.214，已保存检查点。",
	"Stopped":          "已停止",
	"Resumed":          "已恢复",
	"Designing":        "设计中",
	"Documenting":      "写文档中",
	"Fixing":           "修复中",
	"Migrating":        "迁移中",
	"Profiling":        "性能分析中",
	"Refactoring":      "重构中",
	"Reviewing":        "审查中",
	"Testing":          "测试中",
	"Needs the mailer": "依赖邮件服务",

	// Conversation
	"Add passkey sign-in next to the password form. Keep the password path working.":                                                                                                                                    "在密码表单旁加上通行密钥登录，密码登录要继续可用。",
	"Backend and Frontend are both waiting on your approval. Should passkeys be required for admins, or optional?":                                                                                                      "后端和前端都在等你批准。管理员必须用通行密钥，还是可选？",
	"Backend's handlers look right. One issue: `FinishLogin` doesn't check that the challenge hasn't expired before verifying. I've asked Codex to add the check; it's waiting for your approval to edit `passkey.go`.": "后端的接口没问题。只有一处：`FinishLogin` 在校验前没有检查挑战是否过期。我已让 Codex 补上这个检查，它正在等你批准修改 `passkey.go`。",
	"Do it without splitting: one agent, handlers and form together, then compare with the team's branch.":                                                                                                              "不拆分来做一次：一个 Agent 同时写接口和表单，再和团队的分支对比。",
	"Got it. I'll fold that in and report back on the team channel.":                                                                                                                                                    "收到，我会把这点加进去，然后在团队频道里汇报。",
	"Handlers and the credential store are in. Lead asked for an expiry check in FinishLogin; editing passkey.go now.":                                                                                                  "接口和凭据存储已完成。主控要求在 FinishLogin 中加过期检查，正在修改 passkey.go。",
	"I should map the current auth flow first, then split: backend handlers to Codex, the form to Antigravity (it did the design system), and ask OpenCode on the build server for a security pass.":                    "先梳理现有登录流程，再拆分：后端接口交给 Codex，表单交给 Antigravity（设计系统是它做的），并让 build server 上的 OpenCode 做一遍安全审查。",
	"Need a relying party config, a credentials table, and two handlers. Reuse sessions.Create after FinishLogin.":                                                                                                      "需要依赖方配置、一张凭据表和两个接口。FinishLogin 之后复用 sessions.Create。",
	"Reading the relevant code before changing anything.":                                                                                                                                                               "动手之前先读相关代码。",
	"Run round 3 with the cleaned data, lr 3e-4.":                                                                                                                                                                       "用清洗后的数据跑第 3 轮，学习率 3e-4。",
	"Security review: please check replay protection and challenge expiry once Backend lands.":                                                                                                                          "安全审查：后端合入后请检查重放保护和挑战过期。",
	"Sign-in screenshot attached to Deliverables, light and dark.":                                                                                                                                                      "登录页截图已放进交付物，浅色和深色各一张。",
	"Start by reading the project layout and the files the task names.":                                                                                                                                                 "先读项目结构和任务里提到的文件。",
	"The user added context mid-task; adjust without restarting the plan.":                                                                                                                                              "用户中途补充了背景，在不重来的前提下调整计划。",
	"Variant B is the cleanest; C failed on quota. I'll merge B's table with A's FAQ.":                                                                                                                                  "方案 B 最简洁；C 因额度失败。我会把 B 的表格和 A 的常见问题合并。",
	"Which browsers should I test the passkey button in?":                                                                                                                                                               "通行密钥按钮需要在哪些浏览器里测试？",
	"Two questions about the sign-in form":                                                                                                                                                                              "关于登录表单的两个问题",
	"Yes: {challengeId, options, expires}. options is the standard PublicKeyCredentialRequestOptions JSON.":                                                                                                             "是的：{challengeId, options, expires}。options 是标准的 PublicKeyCredentialRequestOptions JSON。",
	"Kimi Code: weekly limit reached (resets in 26 h). Paddock queued this agent; switch its model to continue now.":                                                                                                    "Kimi Code：周额度已用尽（26 小时后重置）。Paddock 已将此 Agent 排队；切换模型可立即继续。",
	"Generating 40 screenshot variants means ~200 file writes and dev-server restarts inside the worktree; asking for each would stall the comparison.":                                                                 "生成 40 张截图方案需要在工作区里写约 200 个文件并重启开发服务器，逐个询问会让对比停下来。",
	"Frontend shared a screenshot":      "前端分享了一张截图",
	"Sign-in with passkey (screenshot)": "通行密钥登录（截图）",

	// Plan, todos, tools
	"Map the current sign-in flow":                                             "梳理现有登录流程",
	"Map the sign-in flow: routes, handlers, session cookies, tests":           "梳理登录流程：路由、接口、会话 Cookie、测试",
	"Review internal/auth for replay and expiry gaps":                          "审查 internal/auth 的重放与过期漏洞",
	"The challenge is stored without an expiry; FinishLogin never checks one.": "挑战值存储时没有过期时间，FinishLogin 也从不检查。",
	"Check the CSS for the new passkey button":                                 "检查新通行密钥按钮的 CSS",
	"BeginLogin/FinishLogin + handlers, contract docs/auth.md §4":              "BeginLogin/FinishLogin 与接口，约定见 docs/auth.md §4",
	"passkey button on /signin with fallback":                                  "/signin 上的通行密钥按钮，可回退到密码",
	"Delegate backend and frontend":                                            "分派后端和前端",
	"Review WebAuthn handlers":                                                 "审查 WebAuthn 接口",
	"Review handlers":                                                          "审查接口",
	"Run the auth test suite":                                                  "运行登录测试集",
	"Security review sign-off":                                                 "安全审查签字",
	"Challenge expiry check":                                                   "挑战过期检查",
	"Relying party config":                                                     "依赖方配置",
	"Credential table":                                                         "凭据表",
	"Credential store":                                                         "凭据存储",
	"Sign-in form":                                                             "登录表单",
	"Handlers":                                                                 "接口",
	"List the sign-in components":                                              "列出登录相关组件",
	"Search for session cookie helpers":                                        "搜索会话 Cookie 工具函数",
	"Read the relevant files":                                                  "阅读相关文件",
	"Read 14 files":                                                            "读取了 14 个文件",
	"Explore codebase":                                                         "探索代码库",
	"Review the current diff":                                                  "审查当前改动",
	"Summarize the conversation to free context":                               "总结对话以释放上下文",
	"Run npm install":                                                          "执行 npm install",
	"Run tests":                                                                "运行测试",
	"Merge into main":                                                          "合并到 main",
	"Magic link by email":                                                      "邮件魔法链接",
	"Password form only":                                                       "只保留密码表单",
	"Both":                                                                     "两者都要", "Browsers": "浏览器",
	"What we have today": "现状",
	"plan written":       "计划已写好",
	"form done":          "表单完成",
	"after review":       "审查之后",
	"allow once":         "允许一次", "allow always": "始终允许", "reject once": "拒绝", "reject always": "始终拒绝",
	"cancelled": "已取消", " (auto)": "（自动）", "Checkpoint %d · %s": "检查点 %d · %s", "Checkpoint %d": "检查点 %d", "Restored checkpoint %d": "已恢复到检查点 %d",
	"before turn %d": "第 %d 轮之前", ": ": "：", "split": "拆分", "rejoin": "汇合", "Changes": "改动", "Switched account: %s → %s": "已切换账号：%s → %s",
	"used up": "已用完", "it failed": "它出错了", "your account order": "按你的账号顺序", "kept for the prompt cache": "为提示缓存保留",
	"Light tier": "轻量档", "Standard tier": "标准档", "Heavy tier": "重度档", "Your own sign-in": "你自己的登录",
	"before turn 1": "第 1 轮之前",

	// Deliverables
	"Design notes v3":      "设计笔记 v3",
	"Design notes":         "设计笔记",
	"Passkey threat model": "通行密钥威胁模型",
	"Threat model":         "威胁模型",
	"Pricing variant B":    "定价方案 B",
	"Sign-in prototype":    "登录原型",
	"poll.go (fixed)":      "poll.go（已修复）",
	"Sign-in timings":      "登录耗时",
	"Rollout checklist":    "上线检查单",

	// Library, rules
	"Team etiquette": "团队约定",
	"House style":    "团队风格",
	"How to use the paddock tools: report, share, ask before large refactors.": "如何使用 Paddock 工具：汇报、分享，大规模重构前先询问。",
	"Go and TypeScript conventions, commit messages, review checklist.":        "Go 与 TypeScript 规范、提交信息、审查清单。",
	"Reviews auth and crypto changes; never edits.":                            "审查认证与加密相关改动，从不直接修改。",
	"Writes release notes from merged branches.":                               "根据已合并分支撰写发布说明。",
	"Staging database, read-only role.":                                        "预发数据库，只读角色。",
	"GitHub MCP server: issues, PRs, checks.":                                  "GitHub MCP 服务：issue、PR、检查。",
	"Rewrites text so it no longer sounds machine-written.":                    "改写文本，去掉“AI 腔”。",
	"Never force-push":                "禁止强制推送",
	"Reading files is always fine":    "读文件总是允许",
	"Switch to bypass for 30 minutes": "切换到免审批 30 分钟",

	// Quotas and routing
	"weekly limit reached":                           "周额度已用尽",
	"Kimi Code resting (weekly limit) → next member": "Kimi Code 休息中（周额度）→ 下一个成员",
	"429 before content → failover":                  "内容前返回 429 → 故障转移",
	"session sticky (prompt cache)":                  "会话粘滞（提示缓存）",
	"order: first member":                            "顺序：第一个成员",
	"pace: DeepSeek balance reserve":                 "配速：保留 DeepSeek 余额",
	"pace: most allowance per hour":                  "配速：每小时余量最多",
	"smart: 5h window resets soonest (97 min)":       "智能：5 小时窗口最快重置（97 分钟）",
	"direct: Claude Code on its own subscription":    "直连：Claude Code 使用自己的订阅",
	"Fallback":                              "备用",
	"Reading internal/auth/passkey_test.go": "读取 internal/auth/passkey_test.go",
	"Continuing: ":                          "继续：",
	"Finding another way (denied: ":         "换一种做法（被拒绝：",
	")":                                     "）",

	// Workflows, tools, more conversation
	"Add passkey sign-in next to the password form on /signin. Keep the password path working. Design attached.": "在 /signin 的密码表单旁加上通行密钥登录，密码登录要继续可用。设计稿见附件。",
	"Answered both, renamed the handler":                                                 "两个问题都回答了，接口已改名",
	"Checked: no change":                                                                 "已检查：没有变化",
	"Checkpoint 2: NDCG@10 0.412 (+0.031). CSV in shared/metrics.csv.":                   "检查点 2：NDCG@10 0.412（+0.031）。CSV 在 shared/metrics.csv。",
	"CI failed on main. Find the cause in the log, fix it, push a branch and open a PR.": "main 上的 CI 失败了。从日志里找到原因，修复后推送分支并开 PR。",
	"Done in one branch (paddock/passkey-solo): 164 lines across 4 files, tests pass. It skips the security pass the team is doing.": "已在一个分支完成（paddock/passkey-solo）：4 个文件 164 行，测试通过。没有做团队正在进行的安全审查。",
	"Edit internal/auth/handlers.go":                                    "修改 internal/auth/handlers.go",
	"Edit internal/auth/passkey.go, web/src/routes/signin/+page.svelte": "修改 internal/auth/passkey.go、web/src/routes/signin/+page.svelte",
	"Edit internal/auth/passkey.go":                                     "修改 internal/auth/passkey.go",
	"Edit web/src/routes/signin/+page.svelte":                           "修改 web/src/routes/signin/+page.svelte",
	"Epoch 3/8 · loss 0.214":                                            "第 3/8 轮 · loss 0.214",
	"Fetch stripe.com/pricing for reference":                            "抓取 stripe.com/pricing 作参考",
	"Fix CI when main fails":                                            "main 失败时修复 CI",
	"Fixed the lint error":                                              "已修复 lint 错误",
	"Flaky test retried; passed":                                        "不稳定测试重试后通过",
	"Follow PR #218 to merge":                                           "跟进 PR #218 直到合并",
	"From Lead: add BeginLogin/FinishLogin in internal/auth with discoverable credentials. Contract in docs/auth.md §4.":       "来自主控：在 internal/auth 中加入 BeginLogin/FinishLogin，支持可发现凭据。接口约定见 docs/auth.md §4。",
	"From Lead: passkey button on /signin using the challenge endpoint; fall back to password if the browser has no WebAuthn.": "来自主控：在 /signin 加通行密钥按钮，使用挑战接口；浏览器不支持 WebAuthn 时回退到密码。",
	"Here's the plan. I'll split it across the team:\n\n1. **Backend (Codex)** – `BeginLogin` / `FinishLogin` with discoverable credentials, a credential table, and handlers at `/auth/passkey/*`.\n2. **Frontend (Antigravity)** – a \"Sign in with a passkey\" button on `/signin`, falling back to the password form.\n3. **Security review (OpenCode on build-server)** – replay protection, challenge expiry, origin checks.\n\nI'll review each piece and run the tests before asking you to merge.": "计划如下，我会拆给团队：\n\n1. **后端（Codex）**：`BeginLogin` / `FinishLogin`，支持可发现凭据，加一张凭据表和 `/auth/passkey/*` 接口。\n2. **前端（Antigravity）**：在 `/signin` 加“使用通行密钥登录”按钮，回退到密码表单。\n3. **安全审查（build-server 上的 OpenCode）**：重放保护、挑战过期、来源校验。\n\n每一块我都会审查并跑测试，然后再请你合并。",
	"group/coding (pool)": "group/coding（号池）",
	"Make go test ./internal/quota/... pass without skipping tests.": "让 go test ./internal/quota/... 通过，不许跳过测试。",
	"Make the quota tests pass":                                      "让额度测试通过",
	"Nightly dependency update":                                      "每晚依赖更新",
	"Nothing to update":                                              "没有需要更新的",
	"paddock · delegate → Backend (Codex, gpt-6.2-sol)":              "paddock · 分派 → 后端（Codex, gpt-6.2-sol）",
	"paddock · delegate → Frontend (Antigravity, gemini-3.1-pro)":    "paddock · 分派 → 前端（Antigravity, gemini-3.1-pro）",
	"paddock · screenshot http://localhost:5173/signin":              "paddock · 截图 http://localhost:5173/signin",
	"PR #231: 6 packages updated, tests pass":                        "PR #231：更新了 6 个包，测试通过",
	"PR #57: pin the arm64 runner image":                             "PR #57：固定 arm64 运行器镜像",
	"Search \"signin\" in web/src":                                   "在 web/src 中搜索 \"signin\"",
	"Read web/src/routes/signin/+page.svelte":                        "读取 web/src/routes/signin/+page.svelte",
	"Read internal/auth/handlers.go":                                 "读取 internal/auth/handlers.go",
	"Search \"sessions.Create\"":                                     "搜索 \"sessions.Create\"",
	"Read internal/auth/sessions.go":                                 "读取 internal/auth/sessions.go",
	"Read docs/auth.md":                                              "读取 docs/auth.md",
	"Run go test ./internal/auth/... and report failures":            "运行 go test ./internal/auth/... 并汇报失败",
	"Search \"challenge\" in internal/auth":                          "在 internal/auth 中搜索 \"challenge\"",
	"Sign-in goes web/src/routes/signin → POST /auth/login (internal/auth/handlers.go) → sessions.Create. 14 files touched by auth; no WebAuthn code yet. Tests in internal/auth/*_test.go use an in-memory store.": "登录流程：web/src/routes/signin → POST /auth/login（internal/auth/handlers.go）→ sessions.Create。涉及认证的文件 14 个，还没有 WebAuthn 代码。internal/auth/*_test.go 中的测试使用内存存储。",
	"The user wants WebAuthn discoverable credentials. The backend lives in internal/auth (Go), the web client in web/src/routes/signin. ":                                                                          "用户要的是 WebAuthn 可发现凭据。后端在 internal/auth（Go），网页端在 web/src/routes/signin。",
	"Update dependencies, run the tests, open a PR if they pass.":  "更新依赖，运行测试，通过就开 PR。",
	"vite 7 breaks the build; left a note in the PR":               "vite 7 会导致构建失败，已在 PR 里留言",
	"Waiting for the next review or CI result":                     "等待下一次评审或 CI 结果",
	"Wants to edit internal/auth/passkey.go":                       "想修改 internal/auth/passkey.go",
	"Watch · PR #218":                                              "盯 · PR #218",
	"When the browser has no WebAuthn, what should /signin offer?": "浏览器不支持 WebAuthn 时，/signin 应该提供什么？",
	"Round %d":                                     "第 %d 轮",
	"Round %d done: tests still failing":           "第 %d 轮结束：测试仍未通过",
	"Round %d. Go on from where round %d stopped.": "第 %d 轮。从第 %d 轮停下的地方继续。",
	"the billing API":                              "计费 API",
	"search indexing":                              "搜索索引",
	"the settings page":                            "设置页",
	"auth middleware":                              "认证中间件",
	"the CLI parser":                               "CLI 解析器",
	"image uploads":                                "图片上传",
	"the cache layer":                              "缓存层",
	"CI scripts":                                   "CI 脚本",

	// Split
	"Antigravity is strongest at UI work":                                                          "Antigravity 最擅长 UI",
	"Build the passkey button and the fallback on /signin, light and dark, matching the design.":   "在 /signin 做通行密钥按钮和回退方案，浅色深色都要，与设计稿一致。",
	"Carry on with the selected part":                                                              "继续选中的这部分",
	"Checking its changes":                                                                         "检查它的改动",
	"Claude reads widely and writes careful notes":                                                 "Claude 读得广、笔记写得细",
	"Codex is strongest at backend changes":                                                        "Codex 最擅长后端改动",
	"Experiments run on the GPU computer":                                                          "实验在 GPU 机器上跑",
	"Finish BeginLogin/FinishLogin with discoverable credentials and the challenge store.":         "完成 BeginLogin/FinishLogin，支持可发现凭据和挑战存储。",
	"Measure the WebAuthn round trip and the challenge store under load; write up what to change.": "测量 WebAuthn 往返和挑战存储在负载下的表现，写出需要改什么。",
	"Merging the lines' branches":                                                                  "正在合并各条线的分支",
	"Planning from its context pack":                                                               "根据上下文包制定计划",
	"Pricing B, dark":                                                                              "定价方案 B · 深色",
	"Pricing B, light":                                                                             "定价方案 B · 浅色",
	"Reading its context pack":                                                                     "正在阅读上下文包",
	"Remove the legacy login fixtures and fix the tests that still use them.":                      "删除旧的登录测试数据，修好仍在使用它们的测试。",
	"Reported back":                          "已汇报",
	"Tests run on the build server, near CI": "测试在 build server 上跑，离 CI 近",
	"This conversation now carries four lines of work at once. Splitting them lets each go to the agent that suits it, with only its own context.": "这个对话现在同时承载着四条工作线。拆开后，每条线交给最合适的 Agent，只带它自己需要的上下文。",
	"Variant B is in paddock/pricing/b: a comparison table first, plans in three columns, the FAQ below. Light and dark screenshots attached.":     "方案 B 在 paddock/pricing/b：先是对比表，三列套餐，下面是常见问题。附浅色和深色截图。",
	"Working through the goal":                            "正在推进目标",
	"Write and run the tests for it, and fix what fails.": "为它编写并运行测试，修复失败的部分。",
	"Comparing the three variants.":                       "正在对比三个方案。",
	"Writing the report":                                  "撰写报告",
	"3 of 9 tests failing: window reset off by one hour":  "9 个测试有 3 个失败：窗口重置差了一小时",
	"1 of 9 failing: TestPoolRotate races":                "9 个有 1 个失败：TestPoolRotate 有竞态",
	"Adding a lock around the pool's cursor":              "给号池游标加锁",
}
