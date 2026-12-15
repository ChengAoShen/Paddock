package sample

import (
	"context"
	"slices"

	"paddock/app/client"
)

// Presets in the sample workspace: a few, as the gateway lists them.
func (m *Mock) Presets(ctx context.Context) ([]client.Preset, error) {
	return []client.Preset{
		{ID: "anthropic", Name: "Anthropic API", Icon: "claude", KeysURL: "https://console.anthropic.com/settings/keys",
			Plans: []client.PresetPlan{{ID: "api", Name: "Pay as you go", Kind: "payg"}}},
		{ID: "openai", Name: "OpenAI API", Icon: "openai", KeysURL: "https://platform.openai.com/api-keys",
			Plans: []client.PresetPlan{{ID: "api", Name: "Pay as you go", Kind: "payg"}}},
		{ID: "zhipu", Name: "Zhipu GLM", NameZH: "智谱 GLM", Icon: "zhipu", KeysURL: "https://open.bigmodel.cn/usercenter/apikeys",
			Plans: []client.PresetPlan{{ID: "coding", Name: "Coding Plan", Kind: "plan"}, {ID: "api", Name: "API", Kind: "payg"}}},
		{ID: "kimi", Name: "Kimi", Icon: "kimi", Plans: []client.PresetPlan{{ID: "coding", Name: "Kimi Code", Kind: "plan"}}},
		{ID: "deepseek", Name: "DeepSeek", Icon: "deepseek", Plans: []client.PresetPlan{{ID: "api", Name: "API", Kind: "payg"}}},
	}, nil
}

func (m *Mock) AddProvider(ctx context.Context, preset, plan, key string) (string, error) {
	return preset, nil
}

func (m *Mock) SetProviderKey(ctx context.Context, provider, key string) error { return nil }

func (m *Mock) RemoveProvider(ctx context.Context, provider string) error {
	m.mu.Lock()
	m.st.ws.Accounts = slices.DeleteFunc(m.st.ws.Accounts, func(a client.Account) bool { return a.Provider == provider })
	m.mu.Unlock()
	m.notify(client.Change{Kind: "workspace"})
	return nil
}

func (m *Mock) RemoveAccount(ctx context.Context, provider, account string) error {
	m.mu.Lock()
	m.st.ws.Accounts = slices.DeleteFunc(m.st.ws.Accounts, func(a client.Account) bool { return a.ID == provider+"/"+account })
	m.mu.Unlock()
	m.notify(client.Change{Kind: "workspace"})
	return nil
}
