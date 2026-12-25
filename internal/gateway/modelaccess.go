package gateway

import "paddock/internal/providers"

// SkipNoModel: the account may not use the model (another may).
const SkipNoModel = "no_model"

// lacking are the accounts of t's provider not to ask for its model: those
// that surely do not have it, and, where one surely has it, those nothing
// is known of.
func lackingModel(t Target) map[string]bool {
	ma, ok := t.Provider.(providers.ModelAccess)
	if !ok {
		return nil
	}
	accts := t.Provider.Accounts()
	how := make([]providers.Access, len(accts))
	sure := false
	for i, a := range accts {
		how[i] = ma.Access(a, t.Model)
		sure = sure || how[i] == providers.AccessYes
	}
	out := map[string]bool{}
	for i, a := range accts {
		if how[i] == providers.AccessNo || sure && how[i] == providers.AccessUnknown {
			out[a.ID] = true
		}
	}
	return out
}
