package client

import (
	"strings"
	"testing"
)

// An API-key account is named by its provider in the accounts, the
// routing log and its decision sentences; the masked key is kept aside.
func TestNameAccounts(t *testing.T) {
	w := &Workspace{
		Accounts: []Account{
			{ID: "deepseek/key1", Provider: "deepseek", Label: "…1234", Editable: true},
			{ID: "claude/max", Provider: "claude", Label: "Claude Max"},
		},
		RouteLog: []RouteEntry{
			{Provider: "deepseek", AccountID: "key1", Account: "…1234",
				Decision: "light: short prompt → deepseek-v4-pro on …1234, its quota renews soonest"},
			{Provider: "claude", AccountID: "max", Account: "Claude Max"},
		},
		Flow: &Flow{Windows: map[string][]FlowEdge{"1h": {{Provider: "deepseek", AccountID: "key1", Account: "…1234"}}}},
	}
	NameAccounts(w)
	NameAccounts(w) // again: nothing changes
	a := w.Accounts[0]
	if a.Label != "DeepSeek" || a.Mask != "…1234" || w.Accounts[1].Label != "Claude Max" || w.Accounts[1].Mask != "" {
		t.Fatalf("accounts %+v", w.Accounts)
	}
	e := w.RouteLog[0]
	if e.Account != "DeepSeek" || e.Mask != "…1234" || strings.Contains(e.Decision, "…1234") || !strings.Contains(e.Decision, "on DeepSeek,") {
		t.Fatalf("log %+v", e)
	}
	if w.RouteLog[1].Account != "Claude Max" || w.RouteLog[1].Mask != "" {
		t.Fatalf("log %+v", w.RouteLog[1])
	}
	if got := w.Flow.Windows["1h"][0].Account; got != "DeepSeek" {
		t.Fatalf("flow %q", got)
	}
	if got := w.Unmask("deepseek-v4-pro on …1234"); got != "deepseek-v4-pro on DeepSeek" {
		t.Fatalf("unmask %q", got)
	}
}
