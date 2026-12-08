package providers

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Who an account is, the same way wherever its sign-in is read: the
// pool's own accounts (Identifier) and the sign-ins found on other
// machines (internal/poolshare) compare by it, so one account is never
// pooled twice. An identity is no secret, but it is hashed before it
// leaves the machine (poolshare.Key).
//
//   - codex: the ChatGPT account id and email (CodexProvider's seen key);
//   - claude: the account's uuid (ClaudeProvider's seen key);
//   - copilot: the GitHub login, in lower case.

// Identifier is a subscription provider that says who each account is.
type Identifier interface {
	// Identity is account id's identity ("" when unknown).
	Identity(id string) string
}

func (p *CodexProvider) Identity(id string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, a := range p.accts {
		if ca, ok := a.Auth.(*codexAuth); ok && a.ID == id {
			return ca.accountID + ca.email
		}
	}
	return ""
}

func (p *ClaudeProvider) Identity(id string) string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.infos[id].Account
}

func (p *CopilotProvider) Identity(id string) string {
	p.amu.RLock()
	defer p.amu.RUnlock()
	for _, a := range p.accts {
		if a.ID == id && p.seen["user:"+strings.ToLower(a.Label)] {
			return strings.ToLower(a.Label)
		}
	}
	return ""
}

// CodexWho is who a Codex auth.json's contents are signed in as: the
// account's email, plan and identity. Nothing of the tokens is returned.
func CodexWho(b []byte) (email, plan, identity string, err error) {
	var f codexAuthFile
	if err := json.Unmarshal(b, &f); err != nil {
		return "", "", "", err
	}
	if f.AuthMode == "apikey" || f.Tokens == nil || f.Tokens.AccessToken == "" {
		return "", "", "", errors.New("no ChatGPT sign-in")
	}
	claims := jwtClaims(f.Tokens.IDToken)
	auth, _ := claims["https://api.openai.com/auth"].(map[string]any)
	account := f.Tokens.AccountID
	if account == "" {
		account, _ = auth["chatgpt_account_id"].(string)
	}
	email, _ = claims["email"].(string)
	plan, _ = auth["chatgpt_plan_type"].(string)
	if account+email == "" {
		return "", "", "", errors.New("the ChatGPT sign-in names no account")
	}
	return email, plan, account + email, nil
}

// CodexHomeWho reads CodexWho from home's auth.json.
func CodexHomeWho(home string) (email, plan, identity string, err error) {
	b, err := os.ReadFile(filepath.Join(home, "auth.json"))
	if err != nil {
		return "", "", "", err
	}
	return CodexWho(b)
}

// CopilotDir is where Copilot's editors keep their GitHub sign-ins
// (apps.json, hosts.json): $XDG_CONFIG_HOME/github-copilot, by default
// ~/.config/github-copilot.
func CopilotDir() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		h, _ := os.UserHomeDir()
		dir = filepath.Join(h, ".config")
	}
	return filepath.Join(dir, "github-copilot")
}
