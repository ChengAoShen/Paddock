package client

import "testing"

// Claude's two weekly windows show as Week and Week · Opus, in that order
// every time.
func TestWindowScopes(t *testing.T) {
	st := GatewayStatus{Providers: []GatewayProvider{{ID: "claude", Kind: "claude", Accounts: []GatewayAccount{{ID: "a", Label: "me",
		Windows: map[string]GatewayWindow{
			"seven_day_opus": {Kind: "week", UsedPercent: 40},
			"five_hour":      {Kind: "5h", UsedPercent: 10},
			"seven_day":      {Kind: "week", UsedPercent: 20},
		}}}}}}
	for range 20 { // map order must not show
		ws := st.Accounts()[0].Windows
		if len(ws) != 3 || ws[0].Kind != "5h" || ws[1].Scope != "" || ws[1].UsedPercent != 20 || ws[2].Scope != "Opus" {
			t.Fatalf("%+v", ws)
		}
	}
}

func TestWindowScopeNames(t *testing.T) {
	for name, want := range map[string]string{
		"seven_day": "", "seven_day_opus": "Opus", "primary": "", "5h": "",
		"Gemini 5h": "Gemini", "Claude & GPT week": "Claude & GPT",
		"gemini-3.1-pro": "gemini-3.1-pro", "premium_interactions": "Premium interactions",
	} {
		if got := windowScope(name); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}
