package providers

import (
	"slices"
	"strings"
	"time"

	"paddock/internal/claudeauth"
)

// Access is whether an account may use a model.
type Access int

const (
	AccessYes Access = iota
	// AccessUnknown: nothing says; asked only when no account surely has it.
	AccessUnknown
	AccessNo
)

// ModelAccess is a provider whose accounts do not all have the same models
// (Claude: Mythos is for some organizations only).
type ModelAccess interface {
	Access(a *Account, model string) Access
	// Lacks notes that the vendor refused a the model.
	Lacks(a *Account, model string)
}

// lacksFor is how long a refused model is not asked of the account again.
const lacksFor = 24 * time.Hour

// Access: the models every plan has (claudeauth.DefaultModels) are every
// account's, whatever an old catalog lists; another is the accounts' whose
// catalog has it. A refusal counts until lacksFor passes or a newer catalog
// says otherwise.
func (p *ClaudeProvider) Access(a *Account, model string) Access {
	model = strings.TrimSuffix(model, "[1m]")
	p.mu.RLock()
	info, dir := p.info(a.ID)
	refused := p.lacks[a.ID+"\x00"+model]
	p.mu.RUnlock()
	models, at := claudeauth.Catalog(dir, info)
	listed := slices.Contains(models, model)
	if !refused.IsZero() && time.Since(refused) < lacksFor && !(listed && at.After(refused)) {
		return AccessNo
	}
	switch {
	case listed, !strings.HasPrefix(model, "claude-"), slices.Contains(claudeauth.DefaultModels, model):
		return AccessYes
	case models == nil:
		return AccessUnknown
	}
	return AccessNo
}

func (p *ClaudeProvider) Lacks(a *Account, model string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lacks[a.ID+"\x00"+strings.TrimSuffix(model, "[1m]")] = time.Now()
}

// offers are the models a surely has.
func (p *ClaudeProvider) offers(a *Account, models []string) []string {
	var out []string
	for _, m := range models {
		if p.Access(a, m) == AccessYes {
			out = append(out, m)
		}
	}
	return out
}
