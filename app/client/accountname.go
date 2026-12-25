package client

import (
	"strings"

	"paddock/internal/providers"
)

// An API-key account's label from the gateway is its masked key ("…1234",
// "sk-…1234"). Pages name it by its provider (and plan) instead, as the
// Subscriptions card titles it; the masked key stays in Mask, for a tooltip.

func maskedLabel(label string) bool { return strings.Contains(label, "…") }

// keyedName is the provider's name for an API-key account.
func keyedName(a Account) string {
	name := a.Provider
	if pr, ok := providers.PresetByID(a.Provider); ok {
		name = pr.Name
	}
	if a.Plan != "" && !strings.Contains(name, a.Plan) {
		name += " " + a.Plan
	}
	return name
}

// ProviderName names the vendor of a provider of the pool by the presets'
// table ("zhipu-coding", zhipu's coding plan: 智谱 GLM in Chinese); one of
// the person's own keeps its name.
func ProviderName(provider string, zh bool) string {
	for id := provider; id != ""; id = id[:max(0, strings.LastIndexByte(id, '-'))] {
		if pr, ok := providers.PresetByID(id); ok {
			if zh && pr.NameZH != "" {
				return pr.NameZH
			}
			return pr.Name
		}
	}
	return provider
}

// NameAccounts names w's masked-key accounts by their provider, in the
// accounts and in the routing log and flow that carry their label,
// including the decision sentences. Idempotent.
func NameAccounts(w *Workspace) {
	type pair struct{ mask, name string }
	by := map[string]pair{} // provider/accountID
	for i := range w.Accounts {
		a := &w.Accounts[i]
		if a.Mask != "" || !maskedLabel(a.Label) {
			continue
		}
		a.Mask, a.Label = a.Label, keyedName(*a)
	}
	for _, a := range w.Accounts {
		if a.Mask != "" {
			by[a.ID] = pair{a.Mask, a.Label}
		}
	}
	if len(by) == 0 {
		return
	}
	for i := range w.RouteLog {
		e := &w.RouteLog[i]
		if p, ok := by[e.Provider+"/"+e.AccountID]; ok && e.Mask == "" {
			e.Account = strings.ReplaceAll(e.Account, p.mask, p.name)
			e.Decision = strings.ReplaceAll(e.Decision, p.mask, p.name)
			e.Reason = strings.ReplaceAll(e.Reason, p.mask, p.name)
			if e.DecisionCode != nil {
				dc := *e.DecisionCode
				dc.Account = strings.ReplaceAll(dc.Account, p.mask, p.name)
				e.DecisionCode = &dc
			}
			e.Mask = p.mask
		}
	}
	if w.Flow != nil {
		for _, edges := range w.Flow.Windows {
			for i := range edges {
				if p, ok := by[edges[i].Provider+"/"+edges[i].AccountID]; ok {
					edges[i].Account = strings.ReplaceAll(edges[i].Account, p.mask, p.name)
				}
			}
		}
	}
}

// Unmask is s with every masked key of w's accounts replaced by the
// account's name (a dry run's sentence).
func (w *Workspace) Unmask(s string) string {
	for _, a := range w.Accounts {
		if a.Mask != "" {
			s = strings.ReplaceAll(s, a.Mask, a.Label)
		}
	}
	return s
}
