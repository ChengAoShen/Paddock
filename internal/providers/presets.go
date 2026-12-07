package providers

// Built-in vendors: adding one asks only for a key. Endpoints follow each
// vendor's docs (cross-checked against magpie's catalog, MIT). A plan is a
// subscription or region whose keys work only at its own endpoints.

// Group sorts presets in the picker.
type Group string

const (
	GroupIntl  Group = "intl"  // international vendors
	GroupCN    Group = "cn"    // Chinese vendors
	GroupRelay Group = "relay" // aggregators reselling many vendors
	GroupLocal Group = "local" // servers on this machine
)

// Preset is a vendor Paddock knows.
type Preset struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	NameZH  string `json:"name_zh,omitempty"`
	Group   Group  `json:"group"`
	Icon    string `json:"icon"`
	Website string `json:"website,omitempty"`
	KeysURL string `json:"keys_url,omitempty"`
	NoKey   bool   `json:"no_key,omitempty"`
	// Subscription marks presets reached through an agent's sign-in, not a key.
	Subscription bool   `json:"subscription,omitempty"`
	Plans        []Plan `json:"plans"`
}

// Plan is one set of endpoints of a preset.
type Plan struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Kind      string   `json:"kind"` // plan (subscription billed by window) | payg | free | local
	Anthropic string   `json:"anthropic,omitempty"`
	Responses string   `json:"responses,omitempty"`
	Chat      string   `json:"chat,omitempty"`
	Models    []string `json:"models,omitempty"`
}

// PlanByID returns the named plan, or the first when id is empty.
func (p Preset) PlanByID(id string) (Plan, bool) {
	if id == "" && len(p.Plans) > 0 {
		return p.Plans[0], true
	}
	for _, pl := range p.Plans {
		if pl.ID == id {
			return pl, true
		}
	}
	return Plan{}, false
}

// PresetByID finds a preset.
func PresetByID(id string) (Preset, bool) {
	for _, p := range Presets {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}

// Presets is the catalog, in picker order.
var Presets = []Preset{
	// ---- subscriptions read from the agents' sign-ins ----
	{ID: "codex", Name: "ChatGPT (Codex)", NameZH: "ChatGPT 订阅", Group: GroupIntl, Icon: "openai", Subscription: true,
		Website: "https://chatgpt.com/codex", Plans: []Plan{{ID: "signin", Name: "Plus / Pro / Business", Kind: "plan"}}},
	{ID: "copilot", Name: "GitHub Copilot", NameZH: "GitHub Copilot", Group: GroupIntl, Icon: "githubcopilot", Subscription: true,
		Website: "https://github.com/features/copilot", Plans: []Plan{{ID: "signin", Name: "Free / Pro / Pro+ / Business", Kind: "plan"}}},
	{ID: "claude", Name: "Claude", NameZH: "Claude 订阅", Group: GroupIntl, Icon: "claude", Subscription: true,
		Website: "https://claude.ai", Plans: []Plan{{ID: "signin", Name: "Pro / Max / Team (Claude Code sign-in, driven through claude)", Kind: "plan"}}},
	{ID: "antigravity", Name: "Google Antigravity", NameZH: "Google Antigravity 订阅", Group: GroupIntl, Icon: "antigravity", Subscription: true,
		Website: "https://antigravity.google", Plans: []Plan{{ID: "signin", Name: "Google AI Pro / Ultra (agy sign-in)", Kind: "plan"}}},
	{ID: "gemini-cli", Name: "Gemini Code Assist", NameZH: "Gemini Code Assist 订阅", Group: GroupIntl, Icon: "gemini", Subscription: true,
		Website: "https://codeassist.google", Plans: []Plan{{ID: "signin", Name: "Code Assist (Gemini CLI sign-in)", Kind: "plan"}}},
	{ID: "grok", Name: "Grok (X subscription)", NameZH: "Grok 订阅", Group: GroupIntl, Icon: "grok", Subscription: true,
		Website: "https://x.ai/cli", Plans: []Plan{{ID: "signin", Name: "SuperGrok / X Premium+ (Grok Build sign-in)", Kind: "plan"}}},

	// ---- international API vendors ----
	{ID: "anthropic", Name: "Anthropic API", Group: GroupIntl, Icon: "claude", KeysURL: "https://console.anthropic.com/settings/keys",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Anthropic: "https://api.anthropic.com"}}},
	{ID: "openai", Name: "OpenAI API", Group: GroupIntl, Icon: "openai", KeysURL: "https://platform.openai.com/api-keys",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Responses: "https://api.openai.com/v1", Chat: "https://api.openai.com/v1"}}},
	{ID: "google", Name: "Google Gemini API", NameZH: "Gemini API", Group: GroupIntl, Icon: "gemini", KeysURL: "https://aistudio.google.com/apikey",
		Plans: []Plan{{ID: "api", Name: "Gemini Developer API", Kind: "payg", Chat: "https://generativelanguage.googleapis.com/v1beta/openai"}}},
	{ID: "xai", Name: "xAI Grok", Group: GroupIntl, Icon: "xai", KeysURL: "https://console.x.ai",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Anthropic: "https://api.x.ai", Responses: "https://api.x.ai/v1", Chat: "https://api.x.ai/v1"}}},
	{ID: "mistral", Name: "Mistral", Group: GroupIntl, Icon: "mistral", KeysURL: "https://console.mistral.ai/api-keys",
		Plans: []Plan{{ID: "api", Name: "API key / Vibe plan", Kind: "payg", Responses: "https://api.mistral.ai/v1", Chat: "https://api.mistral.ai/v1"}}},
	{ID: "deepseek", Name: "DeepSeek", NameZH: "深度求索", Group: GroupCN, Icon: "deepseek", KeysURL: "https://platform.deepseek.com/api_keys",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Anthropic: "https://api.deepseek.com/anthropic", Responses: "https://api.deepseek.com/v1", Chat: "https://api.deepseek.com/v1"}}},

	// ---- Chinese vendors ----
	{ID: "zhipu", Name: "Zhipu GLM", NameZH: "智谱 GLM", Group: GroupCN, Icon: "zhipu", KeysURL: "https://open.bigmodel.cn/usercenter/apikeys",
		Plans: []Plan{
			{ID: "coding", Name: "GLM Coding Plan", Kind: "plan", Anthropic: "https://open.bigmodel.cn/api/anthropic", Responses: "https://open.bigmodel.cn/api/v1", Chat: "https://open.bigmodel.cn/api/coding/paas/v4"},
			{ID: "api", Name: "按量付费", Kind: "payg", Anthropic: "https://open.bigmodel.cn/api/anthropic", Chat: "https://open.bigmodel.cn/api/paas/v4"},
		}},
	{ID: "zai", Name: "Z.ai (GLM Global)", NameZH: "Z.ai（智谱国际）", Group: GroupIntl, Icon: "zai", KeysURL: "https://z.ai/manage-apikey/apikey-list",
		Plans: []Plan{
			{ID: "coding", Name: "GLM Coding Plan", Kind: "plan", Anthropic: "https://api.z.ai/api/anthropic", Responses: "https://api.z.ai/api/v1", Chat: "https://api.z.ai/api/coding/paas/v4"},
			{ID: "api", Name: "Pay as you go", Kind: "payg", Anthropic: "https://api.z.ai/api/anthropic", Chat: "https://api.z.ai/api/paas/v4"},
		}},
	{ID: "kimi-code", Name: "Kimi Code", NameZH: "Kimi 会员（编程）", Group: GroupCN, Icon: "kimi", Website: "https://www.kimi.com/coding",
		Plans: []Plan{
			{ID: "cn", Name: "会员 · 中国站", Kind: "plan", Anthropic: "https://api.kimi.com/coding", Chat: "https://api.kimi.com/coding/v1"},
			{ID: "global", Name: "Membership · Global", Kind: "plan", Anthropic: "https://api.kimi.ai/coding", Chat: "https://api.kimi.ai/coding/v1"},
		}},
	{ID: "moonshot", Name: "Moonshot (Kimi API)", NameZH: "月之暗面 Kimi API", Group: GroupCN, Icon: "kimi", KeysURL: "https://platform.moonshot.cn/console/api-keys",
		Plans: []Plan{
			{ID: "cn", Name: "按量付费 · 中国站", Kind: "payg", Anthropic: "https://api.moonshot.cn/anthropic", Chat: "https://api.moonshot.cn/v1"},
			{ID: "global", Name: "Pay as you go · Global", Kind: "payg", Anthropic: "https://api.moonshot.ai/anthropic", Chat: "https://api.moonshot.ai/v1"},
		}},
	{ID: "minimax", Name: "MiniMax", NameZH: "MiniMax 稀宇", Group: GroupCN, Icon: "minimax", KeysURL: "https://platform.minimaxi.com/user-center/basic-information/interface-key",
		Plans: []Plan{
			{ID: "cn", Name: "中国站（Coding Plan / 按量）", Kind: "plan", Anthropic: "https://api.minimaxi.com/anthropic", Chat: "https://api.minimaxi.com/v1"},
			{ID: "global", Name: "Global (Coding Plan / PAYG)", Kind: "plan", Anthropic: "https://api.minimax.io/anthropic", Chat: "https://api.minimax.io/v1"},
		}},
	{ID: "tencent", Name: "Tencent Hunyuan (TokenHub)", NameZH: "腾讯混元 · TokenHub", Group: GroupCN, Icon: "hunyuan", Website: "https://cloud.tencent.com/product/tokenhub",
		Plans: []Plan{
			{ID: "plan", Name: "Token Plan · 中国", Kind: "plan", Anthropic: "https://tokenhub.tencentmaas.com/plan/anthropic", Responses: "https://tokenhub.tencentmaas.com/plan/v3", Chat: "https://tokenhub.tencentmaas.com/plan/v3",
				Models: []string{"tc-code-latest", "hy4", "hy4-flash", "hy3"}},
			{ID: "cn", Name: "按量付费 · 中国", Kind: "payg", Anthropic: "https://tokenhub.tencentmaas.com", Responses: "https://tokenhub.tencentmaas.com/v1", Chat: "https://tokenhub.tencentmaas.com/v1"},
			{ID: "intl", Name: "Pay as you go · Global", Kind: "payg", Anthropic: "https://tokenhub-intl.tencentmaas.com", Responses: "https://tokenhub-intl.tencentmaas.com/v1", Chat: "https://tokenhub-intl.tencentmaas.com/v1"},
		}},
	{ID: "bailian", Name: "Alibaba Bailian (Qwen)", NameZH: "阿里云百炼 · 通义千问", Group: GroupCN, Icon: "bailian", KeysURL: "https://bailian.console.aliyun.com/?apiKey=1",
		Plans: []Plan{
			{ID: "coding", Name: "Coding Plan（sk-sp- 开头的 Key）", Kind: "plan", Anthropic: "https://coding.dashscope.aliyuncs.com/apps/anthropic", Chat: "https://coding.dashscope.aliyuncs.com/v1"},
			{ID: "token-plan", Name: "Token Plan · 北京", Kind: "plan", Anthropic: "https://token-plan.cn-beijing.maas.aliyuncs.com/apps/anthropic", Chat: "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"},
			{ID: "cn", Name: "按量付费 · 中国", Kind: "payg", Anthropic: "https://dashscope.aliyuncs.com/apps/anthropic", Chat: "https://dashscope.aliyuncs.com/compatible-mode/v1"},
			{ID: "intl", Name: "Pay as you go · Intl", Kind: "payg", Anthropic: "https://dashscope-intl.aliyuncs.com/apps/anthropic", Chat: "https://dashscope-intl.aliyuncs.com/compatible-mode/v1"},
		}},
	{ID: "volcengine", Name: "Volcengine Ark (Doubao)", NameZH: "火山方舟 · 豆包", Group: GroupCN, Icon: "volcengine", KeysURL: "https://console.volcengine.com/ark/region:ark+cn-beijing/apiKey",
		Plans: []Plan{
			{ID: "coding", Name: "Coding Plan", Kind: "plan", Anthropic: "https://ark.cn-beijing.volces.com/api/coding", Responses: "https://ark.cn-beijing.volces.com/api/coding/v3", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3"},
			{ID: "agent", Name: "Agent Plan", Kind: "plan", Anthropic: "https://ark.cn-beijing.volces.com/api/plan", Responses: "https://ark.cn-beijing.volces.com/api/plan/v3", Chat: "https://ark.cn-beijing.volces.com/api/plan/v3"},
			{ID: "api", Name: "按量付费", Kind: "payg", Responses: "https://ark.cn-beijing.volces.com/api/v3", Chat: "https://ark.cn-beijing.volces.com/api/v3"},
		}},
	{ID: "qianfan", Name: "Baidu Qianfan", NameZH: "百度千帆", Group: GroupCN, Icon: "baiducloud", KeysURL: "https://console.bce.baidu.com/qianfan/ais/console/apiKey",
		Plans: []Plan{
			{ID: "personal", Name: "Token Plan 个人版", Kind: "plan", Anthropic: "https://qianfan.baidubce.com/anthropic/tokenplan/personal", Responses: "https://qianfan.baidubce.com/v2/tokenplan/personal", Chat: "https://qianfan.baidubce.com/v2/tokenplan/personal"},
			{ID: "team", Name: "Token Plan 企业版", Kind: "plan", Anthropic: "https://qianfan.baidubce.com/anthropic/tokenplan/team", Responses: "https://qianfan.baidubce.com/v2/tokenplan/team", Chat: "https://qianfan.baidubce.com/v2/tokenplan/team"},
			{ID: "api", Name: "按量付费", Kind: "payg", Anthropic: "https://qianfan.baidubce.com/anthropic", Responses: "https://qianfan.baidubce.com/v2", Chat: "https://qianfan.baidubce.com/v2"},
		}},
	{ID: "stepfun", Name: "StepFun", NameZH: "阶跃星辰", Group: GroupCN, Icon: "stepfun", KeysURL: "https://platform.stepfun.com/interface-key",
		Plans: []Plan{
			{ID: "plan-cn", Name: "Step Plan · 中国", Kind: "plan", Anthropic: "https://api.stepfun.com/step_plan", Chat: "https://api.stepfun.com/step_plan/v1"},
			{ID: "api-cn", Name: "按量付费 · 中国", Kind: "payg", Anthropic: "https://api.stepfun.com", Chat: "https://api.stepfun.com/v1"},
			{ID: "plan-global", Name: "Step Plan · Global", Kind: "plan", Anthropic: "https://api.stepfun.ai/step_plan", Chat: "https://api.stepfun.ai/step_plan/v1"},
		}},
	{ID: "xiaomi", Name: "Xiaomi MiMo", NameZH: "小米 MiMo", Group: GroupCN, Icon: "xiaomimimo",
		Plans: []Plan{
			{ID: "plan-cn", Name: "Token Plan · 中国", Kind: "plan", Anthropic: "https://token-plan-cn.xiaomimimo.com/anthropic", Responses: "https://token-plan-cn.xiaomimimo.com/v1", Chat: "https://token-plan-cn.xiaomimimo.com/v1"},
			{ID: "plan-sgp", Name: "Token Plan · Singapore", Kind: "plan", Anthropic: "https://token-plan-sgp.xiaomimimo.com/anthropic", Responses: "https://token-plan-sgp.xiaomimimo.com/v1", Chat: "https://token-plan-sgp.xiaomimimo.com/v1"},
			{ID: "api", Name: "按量付费", Kind: "payg", Anthropic: "https://api.xiaomimimo.com/anthropic", Responses: "https://api.xiaomimimo.com/v1", Chat: "https://api.xiaomimimo.com/v1"},
		}},
	{ID: "huawei", Name: "Huawei Cloud MaaS", NameZH: "华为云 MaaS", Group: GroupCN, Icon: "huaweicloud",
		Plans: []Plan{
			{ID: "plan", Name: "Token Plan", Kind: "plan", Anthropic: "https://api.modelarts-maas.com/plan/anthropic", Chat: "https://api.modelarts-maas.com/plan/v2"},
			{ID: "api", Name: "按量付费", Kind: "payg", Anthropic: "https://api.modelarts-maas.com/anthropic", Chat: "https://api.modelarts-maas.com/openai/v1"},
		}},
	{ID: "longcat", Name: "LongCat (Meituan)", NameZH: "美团 LongCat", Group: GroupCN, Icon: "longcat",
		Plans: []Plan{{ID: "api", Name: "API", Kind: "payg", Anthropic: "https://api.longcat.chat/anthropic", Responses: "https://api.longcat.chat/openai/v1", Chat: "https://api.longcat.chat/openai/v1"}}},

	// ---- relays ----
	{ID: "openrouter", Name: "OpenRouter", Group: GroupRelay, Icon: "openrouter", KeysURL: "https://openrouter.ai/keys",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Anthropic: "https://openrouter.ai/api", Chat: "https://openrouter.ai/api/v1"}}},
	{ID: "siliconflow", Name: "SiliconFlow", NameZH: "硅基流动", Group: GroupRelay, Icon: "siliconcloud", KeysURL: "https://cloud.siliconflow.cn/account/ak",
		Plans: []Plan{
			{ID: "cn", Name: "中国", Kind: "payg", Chat: "https://api.siliconflow.cn/v1"},
			{ID: "intl", Name: "Global", Kind: "payg", Chat: "https://api.siliconflow.com/v1"},
		}},
	{ID: "modelscope", Name: "ModelScope", NameZH: "魔搭", Group: GroupRelay, Icon: "modelscope", KeysURL: "https://modelscope.cn/my/myaccesstoken",
		Plans: []Plan{{ID: "free", Name: "API-Inference（每日免费额度）", Kind: "free", Responses: "https://api-inference.modelscope.cn/v1", Chat: "https://api-inference.modelscope.cn/v1"}}},

	// ---- local ----
	{ID: "ollama", Name: "Ollama", Group: GroupLocal, Icon: "ollama", NoKey: true,
		Plans: []Plan{{ID: "local", Name: "localhost:11434", Kind: "local", Anthropic: "http://localhost:11434", Chat: "http://localhost:11434/v1"}}},
	{ID: "lmstudio", Name: "LM Studio", Group: GroupLocal, Icon: "lmstudio", NoKey: true,
		Plans: []Plan{{ID: "local", Name: "localhost:1234", Kind: "local", Chat: "http://localhost:1234/v1"}}},
}
