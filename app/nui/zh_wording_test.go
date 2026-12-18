package nui

import (
	"strings"
	"testing"
)

// The Chinese uses the app's one word for each thing (0.0.22's wording
// pass): Agent, not 智能体 (the pool's confirmation of copying a sign-in
// to the Hub said 智能体); 扩展, not 插件; 额度页, not 订阅页; 没打开,
// not 未设置; 进行中, not 运行中; 休眠所有空闲, not 休眠全部待命; 计划,
// not 日程. And 0.0.23's (C8): 负责人, not 主控; 额度池, not 网关; 秘书
// Bot, not 总管 Bot; no 验收 (acceptance is gone).
func TestZhSaysAgent(t *testing.T) {
	banned := []string{"智能体", "插件", "订阅页", "未设置", "运行中", "休眠全部待命", "日程", "主控", "网关", "总管", "验收"}
	for _, m := range []map[string]string{zhStrings, zhNative, agentdExact} {
		for k, v := range m {
			for _, b := range banned {
				if strings.Contains(v, b) {
					t.Errorf("%q → %q says %s", k, v, b)
				}
			}
		}
	}
}
