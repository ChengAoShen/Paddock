package nui

// The Chinese of the start page's advisor: the Executor + advisor
// workflow, Add an advisor on the other teams and the advisor's switches:
// added to zhNative.
func init() {
	for en, zh := range map[string]string{
		"Executor + advisor":                        "执行者 + 顾问",
		"A fast agent works. A strong one advises.": "快的干活，强的把关。",
		"Executor":                        "执行者",
		"Advisor":                         "顾问",
		"Add an advisor":                  "添加顾问",
		"Review the plan before starting": "开工前评审计划",
		"Review the work before it is reported done": "报告完成前评审成果",
	} {
		zhNative[en] = zh
	}
}
