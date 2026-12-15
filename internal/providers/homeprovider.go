package providers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"paddock/internal/pool"
)

// HomeProvider lists one program's saved accounts (a ProgramHome row):
// the person's own home, and each home Paddock made for another sign-in
// (<Paddock home>/accounts/<kind>/…). It serves no model: the program
// talks to its vendor itself, on the account a direct conversation runs
// on. It is a provider so that the gateway picks among its accounts the
// way it picks among Claude's and Codex's (direct.go: the pool's
// ordering, 先用 / 正常 / 最后用, paused), keeps what each one ran out of,
// and the Quotas page shows them; where the program's vendor says how
// much is used, PollUsage reads it (homeusage.go).
type HomeProvider struct {
	h      *ProgramHome
	client *http.Client

	mu     sync.RWMutex
	own    string
	homes  []string // every home known, the own one first
	accts  []*Account
	homeOf map[string]string   // account id -> the home its conversations run on
	homes2 map[string][]string // account id -> every home it is signed in at
	byID   map[string]*Account // every account seen: one that comes back keeps its state
	usage  homeUsage
}

// NewHomeProvider lists h's accounts: its own home and managed.
func NewHomeProvider(h *ProgramHome, managed []string) *HomeProvider {
	p := &HomeProvider{h: h, client: HTTPClient, own: h.Own(), byID: map[string]*Account{}, usage: usageOf(h)}
	if p.own != "" {
		p.homes = append(p.homes, p.own)
	}
	p.mu.Lock()
	p.addLocked(managed)
	p.rebuildLocked()
	p.mu.Unlock()
	return p
}

// Program is the program whose accounts these are.
func (p *HomeProvider) Program() *ProgramHome { return p.h }

func (p *HomeProvider) addLocked(homes []string) int {
	n := 0
	for _, h := range homes {
		if h != "" && !slices.ContainsFunc(p.homes, func(x string) bool { return samePath(x, h) }) {
			p.homes = append(p.homes, h)
			n++
		}
	}
	return n
}

// rebuildLocked reads again who each home is signed in as. One person
// signed in at two homes is one account: its conversations run on the
// first of them (the own home comes first).
func (p *HomeProvider) rebuildLocked() {
	p.homeOf, p.homes2 = map[string]string{}, map[string][]string{}
	var accts []*Account
	n := 0
	for _, home := range p.homes {
		own := samePath(home, p.own)
		if !own {
			n++
		}
		who, ok := p.h.Signed(home)
		if !ok {
			continue
		}
		id := shortHash(p.h.Kind + "\x00home\x00" + filepath.Clean(home))
		if who != "" {
			id = AccountID(p.h.Kind, strings.ToLower(who))
		}
		if _, dup := p.homeOf[id]; dup {
			p.homes2[id] = append(p.homes2[id], home)
			continue
		}
		label := who
		if label == "" {
			label = p.h.Name
			if !own {
				label = fmt.Sprintf("%s %d", p.h.Name, n)
			}
		}
		a := p.byID[id]
		if a == nil {
			a = newAccount(id, label, noAuth{}, shortHash(p.h.Kind+":"+home))
			p.byID[id] = a
		}
		a.Label = label
		p.homeOf[id] = home
		p.homes2[id] = []string{home}
		accts = append(accts, a)
	}
	p.accts = accts
}

func (p *HomeProvider) ID() string   { return p.h.Kind }
func (p *HomeProvider) Kind() string { return p.h.Kind }
func (p *HomeProvider) Billing() pool.BillingInfo {
	return pool.BillingInfo{Kind: pool.BillingPlan, Preset: p.h.Program}
}

func (p *HomeProvider) Accounts() []*Account {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.accts
}

// Models: none. The program reaches its vendor itself; the gateway never
// sends a request on these accounts.
func (p *HomeProvider) Models(context.Context) []string  { return nil }
func (p *HomeProvider) Formats(string) []Format          { return nil }
func (p *HomeProvider) Observe(*Account, *http.Response) {}

var errNotServed = errors.New("a program's own sign-in serves no requests of the gateway")

func (p *HomeProvider) Build(context.Context, *Account, Request) (*http.Request, error) {
	return nil, errNotServed
}

// Reread reads again who the homes are signed in as (a sign-in made or
// changed in one); it reports whether the accounts changed.
func (p *HomeProvider) Reread() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	before := p.keysLocked()
	p.rebuildLocked()
	return before != p.keysLocked()
}

func (p *HomeProvider) keysLocked() string {
	var b strings.Builder
	for _, a := range p.accts {
		b.WriteString(a.ID + "=" + p.homeOf[a.ID] + ";")
	}
	return b.String()
}

// AddHomes takes more homes; it returns how many new accounts they made.
func (p *HomeProvider) AddHomes(homes []string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	before := len(p.accts)
	p.addLocked(homes)
	p.rebuildLocked()
	return max(0, len(p.accts)-before)
}

func (p *HomeProvider) AccountHome(id string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.homeOf[id]
}

func (p *HomeProvider) AccountHomes(id string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.homes2[id])
}

// RemoveAccount lets go of account id's homes but the own one.
func (p *HomeProvider) RemoveAccount(id string) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	hs, ok := p.homes2[id]
	if !ok {
		return "", false
	}
	p.homes = slices.DeleteFunc(p.homes, func(h string) bool {
		return !samePath(h, p.own) && slices.ContainsFunc(hs, func(x string) bool { return samePath(x, h) })
	})
	p.rebuildLocked()
	for _, h := range hs {
		if !samePath(h, p.own) {
			return h, true
		}
	}
	return "", true
}

// OwnLogin: account id is the person's own sign-in (the program's own
// home), listed as one row like Claude's and Codex's.
func (p *HomeProvider) OwnLogin(id string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.own != "" && slices.ContainsFunc(p.homes2[id], func(h string) bool { return samePath(h, p.own) })
}

// noAuth signs nothing: the gateway sends no request on these accounts.
type noAuth struct{}

func (noAuth) Apply(context.Context, http.Header) error { return errNotServed }
func (noAuth) Refresh(context.Context) error            { return errNotServed }
