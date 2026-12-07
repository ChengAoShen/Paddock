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

	{ID: "groq", Name: "Groq", Group: GroupIntl, Icon: "groq", KeysURL: "https://console.groq.com/keys", Website: "https://console.groq.com",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Responses: "https://api.groq.com/openai/v1", Chat: "https://api.groq.com/openai/v1"}}},
	{ID: "meta", Name: "Meta Model API", Group: GroupIntl, Icon: "meta", KeysURL: "https://dev.meta.ai", Website: "https://dev.meta.ai/docs",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Responses: "https://api.meta.ai/v1", Chat: "https://api.meta.ai/v1"}}},
	{ID: "ollama-cloud", Name: "Ollama Cloud", Group: GroupIntl, Icon: "ollama", KeysURL: "https://ollama.com/settings/keys", Website: "https://docs.ollama.com/cloud",
		Plans: []Plan{{ID: "plan", Name: "Cloud models (Free / Pro / Max)", Kind: "plan", Anthropic: "https://ollama.com", Chat: "https://ollama.com/v1"}}},
	{ID: "nous", Name: "Nous Portal", Group: GroupIntl, Icon: "nousresearch", KeysURL: "https://portal.nousresearch.com", Website: "https://portal.nousresearch.com",
		Plans: []Plan{{ID: "api", Name: "Hermes and other models", Kind: "payg", Chat: "https://inference-api.nousresearch.com/v1"}}},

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

	{ID: "teleai", Name: "TeleAI", NameZH: "中国电信星辰 MaaS", Group: GroupCN, Icon: "teleai", Website: "https://www.teleai.com.cn/docOverview",
		KeysURL: "https://console.teleai.com.cn/model-service-web/system-management/api-key",
		Plans: []Plan{{ID: "api", Name: "按量付费", Kind: "payg", Anthropic: "https://api-maas.teleai.com.cn", Responses: "https://api-maas.teleai.com.cn/v1", Chat: "https://api-maas.teleai.com.cn/v1",
			Models: []string{"Xing4.0-29B-A4B", "TeleChat3-438B-A24B", "Xing4.1-Preview"}}}},

	// ---- relays ----
	// Coding plans resold by tools and gateways come first: they are
	// subscriptions billed by window, like the vendors' own.
	{ID: "opencode-go", Name: "OpenCode Go", Group: GroupRelay, Icon: "opencode", KeysURL: "https://opencode.ai/auth", Website: "https://opencode.ai/docs/go",
		Plans: []Plan{{ID: "plan", Name: "Go / Go Plus / Go Teams（开源编程模型，$10 起/月）", Kind: "plan",
			Anthropic: "https://opencode.ai/inference/go/anthropic", Responses: "https://opencode.ai/inference/go/openai/v1", Chat: "https://opencode.ai/inference/go/openai/v1"}}},
	{ID: "opencode-zen", Name: "OpenCode Zen", Group: GroupRelay, Icon: "opencode", KeysURL: "https://opencode.ai/auth", Website: "https://opencode.ai/docs/zen", NoKey: true,
		Plans: []Plan{{ID: "api", Name: "Pay as you go (free models need no key)", Kind: "payg", Anthropic: "https://opencode.ai/zen", Responses: "https://opencode.ai/zen/v1", Chat: "https://opencode.ai/zen/v1"}}},
	{ID: "clinepass", Name: "ClinePass", Group: GroupRelay, Icon: "cline", KeysURL: "https://app.cline.bot", Website: "https://docs.cline.bot/getting-started/clinepass",
		Plans: []Plan{{ID: "plan", Name: "Open coding models, $9.99/month", Kind: "plan", Chat: "https://api.cline.bot/api/v1",
			Models: []string{"cline-pass/glm-5.3", "cline-pass/glm-5.3-flash", "cline-pass/kimi-k3", "cline-pass/deepseek-v4-pro", "cline-pass/deepseek-v4.1-flash",
				"cline-pass/mimo-v2.5", "cline-pass/mimo-v2.5-pro", "cline-pass/minimax-m3", "cline-pass/qwen3.8-max", "cline-pass/qwen3.7-max", "cline-pass/qwen3.7-plus"}}}},
	{ID: "synthetic", Name: "Synthetic", Group: GroupRelay, Icon: "synthetic", KeysURL: "https://synthetic.new/settings/api", Website: "https://dev.synthetic.new/docs/api/overview",
		Plans: []Plan{{ID: "plan", Name: "Subscription / usage-based", Kind: "plan", Anthropic: "https://api.synthetic.new/anthropic", Chat: "https://api.synthetic.new/openai/v1"}}},
	{ID: "commandcode", Name: "Command Code", Group: GroupRelay, Icon: "commandcode", KeysURL: "https://commandcode.ai/settings/keys", Website: "https://commandcode.ai/docs/provider",
		Plans: []Plan{{ID: "plan", Name: "Command Code plan", Kind: "plan", Anthropic: "https://api.commandcode.ai/provider", Responses: "https://api.commandcode.ai/provider/v1", Chat: "https://api.commandcode.ai/provider/v1"}}},
	{ID: "openrouter", Name: "OpenRouter", Group: GroupRelay, Icon: "openrouter", KeysURL: "https://openrouter.ai/keys",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Anthropic: "https://openrouter.ai/api", Chat: "https://openrouter.ai/api/v1"}}},
	{ID: "vercel", Name: "Vercel AI Gateway", Group: GroupRelay, Icon: "vercel", Website: "https://vercel.com/docs/ai-gateway",
		KeysURL: "https://vercel.com/d?to=%2F%5Bteam%5D%2F%7E%2Fai-gateway%2Fapi-keys",
		Plans:   []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Anthropic: "https://ai-gateway.vercel.sh", Responses: "https://ai-gateway.vercel.sh/v1", Chat: "https://ai-gateway.vercel.sh/v1"}}},
	{ID: "together", Name: "Together AI", Group: GroupRelay, Icon: "together", KeysURL: "https://api.together.ai/settings/api-keys", Website: "https://api.together.ai",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Chat: "https://api.together.xyz/v1"}}},
	{ID: "fireworks", Name: "Fireworks", Group: GroupRelay, Icon: "fireworks", KeysURL: "https://app.fireworks.ai/settings/users/api-keys", Website: "https://fireworks.ai",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Chat: "https://api.fireworks.ai/inference/v1"}}},
	{ID: "nvidia", Name: "NVIDIA NIM", Group: GroupRelay, Icon: "nvidia", KeysURL: "https://build.nvidia.com/settings/api-keys", Website: "https://build.nvidia.com",
		Plans: []Plan{{ID: "api", Name: "API", Kind: "payg", Chat: "https://integrate.api.nvidia.com/v1"}}},
	{ID: "nebius", Name: "Nebius Token Factory", Group: GroupRelay, Icon: "nebius", KeysURL: "https://tokenfactory.nebius.com/project/api-keys", Website: "https://docs.tokenfactory.nebius.com",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Chat: "https://api.tokenfactory.nebius.com/v1"}}},
	{ID: "gmicloud", Name: "GMI Cloud", Group: GroupRelay, Icon: "gmicloud", KeysURL: "https://console.gmicloud.ai", Website: "https://www.gmicloud.ai",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Chat: "https://api.gmi-serving.com/v1"}}},
	{ID: "aiand", Name: "ai&", Group: GroupRelay, Icon: "aiand", KeysURL: "https://console.aiand.com", Website: "https://docs.aiand.com",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Anthropic: "https://api.aiand.com", Chat: "https://api.aiand.com/v1"}}},
	{ID: "kilo", Name: "Kilo Gateway", Group: GroupRelay, Icon: "kilo", KeysURL: "https://app.kilo.ai", Website: "https://kilo.ai/docs/gateway", NoKey: true,
		Plans: []Plan{{ID: "api", Name: "Free models need no key", Kind: "payg", Chat: "https://api.kilo.ai/api/openrouter"}}},
	{ID: "aihubmix", Name: "AiHubMix", Group: GroupRelay, Icon: "aihubmix", KeysURL: "https://console.aihubmix.com/token", Website: "https://aihubmix.com",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Anthropic: "https://aihubmix.com", Chat: "https://aihubmix.com/v1"}}},
	{ID: "302ai", Name: "302.AI", Group: GroupRelay, Icon: "ai302", KeysURL: "https://302.ai/api-keys/list", Website: "https://302.ai",
		Plans: []Plan{{ID: "api", Name: "Pay as you go", Kind: "payg", Anthropic: "https://api.302.ai", Chat: "https://api.302.ai/v1"}}},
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
