package providers

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"paddock/internal/config"
)

// ManagedHomes are the sign-in homes Paddock made for more accounts of a
// subscription (kind "claude": CLAUDE_CONFIG_DIRs, "codex": CODEX_HOMEs):
// the folders in <paddockHome>/accounts/<kind>/, oldest first (by name).
// One signed in before the home moved (0.0.8) keeps its old path, which
// still leads to it: Claude Code files its sign-in under that path
// (config.MovedAccount).
func ManagedHomes(paddockHome, kind string) []string {
	dir := filepath.Join(paddockHome, "accounts", kind)
	ents, err := os.ReadDir(dir) // sorted by name
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, config.MovedAccount(paddockHome, kind, e.Name()))
		}
	}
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
	// AccountHome is account id's sign-in home ("" if unknown): of an
	// account signed in at several, the one its requests use.
	AccountHome(id string) string
	RemoveAccount(id string) (home string, ok bool)
}

// HomesLister is a subscription provider whose accounts may be signed in
// at more than one home (the same person signed in twice).
type HomesLister interface {
	// AccountHomes are account id's homes, the one its requests use first.
	AccountHomes(id string) []string
}

// IsManagedHome says whether home is one Paddock made (under
// <paddockHome>/accounts/, or under the folder it moved from), which it
// may delete.
func IsManagedHome(paddockHome, home string) bool {
	under := func(top string) bool {
		root := filepath.Join(top, "accounts") + string(filepath.Separator)
		return strings.HasPrefix(filepath.Clean(home)+string(filepath.Separator), root) && filepath.Clean(home) != filepath.Clean(root)
	}
	if home == "" {
		return false
	}
	if under(paddockHome) {
		return true
	}
	from, _ := config.MovedFrom(paddockHome)
	return from != "" && under(from)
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
	return p.r.isOwn(id)
}

func (p *CodexProvider) OwnLogin(id string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.r.isOwn(id)
}

func (p *ClaudeProvider) AccountHome(id string) string { return p.dir(id) }

func (p *ClaudeProvider) AccountHomes(id string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.r.homesOf[id])
}

// RemoveAccount lets go of account id's homes but the agent's own default
// one: signed in there too, the account stays, as the user's own login.
// It returns the home its requests used.
func (p *ClaudeProvider) RemoveAccount(id string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	gone, ok := p.r.remove(id)
	if !ok || len(gone) == 0 {
		return "", ok
	}
	return gone[0], true
}

func (p *CodexProvider) AccountHome(id string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	_, home, _ := p.r.person(id)
	return home
}

func (p *CodexProvider) AccountHomes(id string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.r.homesOf[id])
}

func (p *CodexProvider) RemoveAccount(id string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	gone, ok := p.r.remove(id)
	for _, h := range gone {
		delete(p.auths, h)
	}
	if !ok || len(gone) == 0 {
		return "", ok
	}
	return gone[0], true
}
