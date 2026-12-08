package providers

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

// ManagedHomes are the sign-in homes Paddock made for more accounts of a
// subscription (kind "claude": CLAUDE_CONFIG_DIRs, "codex": CODEX_HOMEs):
// the folders in <paddockHome>/accounts/<kind>/, oldest first.
func ManagedHomes(paddockHome, kind string) []string {
	dir := filepath.Join(paddockHome, "accounts", kind)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out
}

// HomeAdder is a subscription provider that takes more sign-in homes
// while it runs.
type HomeAdder interface {
	AddHomes(homes []string) int
}

// AccountRemover is a subscription provider that can let go of one of
// its accounts while it runs, returning the account's home.
type AccountRemover interface {
	// AccountHome is account id's sign-in home ("" if unknown).
	AccountHome(id string) string
	RemoveAccount(id string) (home string, ok bool)
}

// IsManagedHome says whether home is one Paddock made (under
// <paddockHome>/accounts/), which it may delete.
func IsManagedHome(paddockHome, home string) bool {
	root := filepath.Join(paddockHome, "accounts") + string(filepath.Separator)
	return home != "" && strings.HasPrefix(filepath.Clean(home)+string(filepath.Separator), root) && filepath.Clean(home) != filepath.Clean(root)
}

// OwnLoginer is a subscription provider whose accounts may include the
// agent's own default sign-in (Claude Code's ~/.claude, Codex's
// CODEX_HOME): the login the user's own agents, and Paddock's direct
// sessions, use too.
type OwnLoginer interface {
	OwnLogin(id string) bool
}

func (p *ClaudeProvider) OwnLogin(id string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	dir, ok := p.dirs[id]
	return ok && dir == ""
}

func (p *CodexProvider) OwnLogin(id string) bool {
	home := p.AccountHome(id)
	return home != "" && filepath.Clean(home) == filepath.Clean(CodexHome())
}

func (p *ClaudeProvider) AccountHome(id string) string { return p.dir(id) }

func (p *ClaudeProvider) RemoveAccount(id string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	dir, ok := p.dirs[id]
	if !ok {
		return "", false
	}
	delete(p.parked, id)
	delete(p.seen, p.infos[id].Account)
	delete(p.dirs, id)
	delete(p.infos, id)
	p.accts = slices.DeleteFunc(slices.Clone(p.accts), func(a *Account) bool { return a.ID == id })
	return dir, true
}

func (p *CodexProvider) AccountHome(id string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, a := range p.accts {
		if ca, ok := a.Auth.(*codexAuth); ok && a.ID == id {
			return ca.home
		}
	}
	return ""
}

func (p *CodexProvider) RemoveAccount(id string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, a := range p.accts {
		if a.ID != id {
			continue
		}
		home := ""
		if ca, ok := a.Auth.(*codexAuth); ok {
			home = ca.home
			delete(p.seen, ca.accountID+ca.email)
		}
		p.accts = slices.DeleteFunc(slices.Clone(p.accts), func(x *Account) bool { return x.ID == id })
		return home, true
	}
	return "", false
}
