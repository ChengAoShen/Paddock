package nui

// The first run: the start card, the onboarding step, the project field
// and the New menu's pipeline row.
func init() {
	for en, zh := range map[string]string{
		"Start your first task": "开始第一个任务",
		"Pick a project, say what to do, and an agent gets to work. Everything it does shows up here.": "选个项目，说想做什么，Agent 就开始干活。它做的一切都会显示在这里。",
		"No agent program is installed and signed in yet.":                                             "还没有已安装并登录的 Agent 程序。",
		"Add an account first": "先添加一个账号",
		"Agents work on a subscription or an API key in the pool. Add one, then start a task.": "Agent 用账号池里的订阅或 API Key 干活。先添加一个，再开始任务。",
		"Pipeline (plan → build → review)":                                                     "流水线（计划 → 实现 → 审查）",
		"Stages in order, each handing over by itself":                                         "按顺序的几个阶段，做完自动交接",
	} {
		zhNative[en] = zh
	}
}
