// Package claudeauth reads Claude Code's sign-ins: who a home is signed in
// as, the models its account has, its access token and its plan's usage,
// and where the claude program is. Anyone may use it; driving Claude Code
// as a model provider is internal/claudebridge's, for the gateway alone.
package claudeauth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"paddock/internal/proc"
)

// A Claude account is a Claude Code config directory: its global state
// file names the signed-in account, its model catalog the models the
// account has, and its sign-in (a file, or on macOS the keychain) the
// token the plan's usage is read with. Where each lives follows magpie's
// provider/account.go, claude_dirs.go and claude_code_catalog.go (MIT).

// HomeDir is the config directory of account dir: dir itself, or
// ~/.claude for Claude Code's default home ("").
func HomeDir(dir string) string {
	if dir != "" {
		return dir
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".claude")
}

// StatePath is Claude Code's global state file for dir.
func StatePath(dir string) string {
	if dir != "" {
		return filepath.Join(dir, ".claude.json")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".claude.json")
}

// Info is who an account is signed in as.
type Info struct {
	Email   string
	Plan    string // pro, max, team, enterprise...
	Org     string
	OrgName string
	Account string
}

// ErrSignedOut is ReadInfo's answer for a home signed in to no account.
var ErrSignedOut = errors.New("not signed in to a Claude account")

// SignedOut: err (from ReadInfo) says the home has no sign-in, rather
// than that its state file could not be read just then (Claude Code
// rewrites it as it runs).
func SignedOut(err error) bool {
	return errors.Is(err, ErrSignedOut) || errors.Is(err, os.ErrNotExist)
}

// ReadInfo reads the signed-in account of dir; an error means none.
func ReadInfo(dir string) (Info, error) {
	b, err := os.ReadFile(StatePath(dir))
	if err != nil {
		return Info{}, err
	}
	var st struct {
		OAuth *struct {
			Email   string `json:"emailAddress"`
			OrgType string `json:"organizationType"`
			Org     string `json:"organizationUuid"`
			OrgName string `json:"organizationName"`
			Account string `json:"accountUuid"`
		} `json:"oauthAccount"`
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return Info{}, err
	}
	if st.OAuth == nil || st.OAuth.Account == "" {
		return Info{}, ErrSignedOut
	}
	plan := strings.TrimPrefix(st.OAuth.OrgType, "claude_")
	return Info{Email: st.OAuth.Email, Plan: plan, Org: st.OAuth.Org, OrgName: st.OAuth.OrgName, Account: st.OAuth.Account}, nil
}

// DefaultModels are offered when Claude Code has kept no catalog.
var DefaultModels = []string{"claude-opus-5-6", "claude-sonnet-5-6", "claude-haiku-5-5", "claude-fable-5-2",
	"claude-opus-5-5", "claude-sonnet-5-5",
	"claude-opus-4-8", "claude-sonnet-4-6", "claude-haiku-4-5-20251001"}

// Models are the models Claude Code's catalog offers the account
// (Catalog), DefaultModels when it has kept none.
func Models(dir string, in Info) []string {
	if ms, _ := Catalog(dir, in); len(ms) > 0 {
		return ms
	}
	return DefaultModels
}

// Catalog is what Claude Code last learned the account may use, and when:
// <home>/cache/model-catalog/<org>-<sha256(account)[:12]>-cc.json, in the
// account's own home or, for an account that was once signed in there, the
// default one; the newer of the two. None is nil.
func Catalog(dir string, in Info) (models []string, at time.Time) {
	sum := sha256.Sum256([]byte(in.Account))
	name := in.Org + "-" + hex.EncodeToString(sum[:])[:12] + "-cc.json"
	homes := []string{HomeDir(dir)}
	if dir != "" {
		homes = append(homes, HomeDir(""))
	}
	for _, h := range homes {
		path := filepath.Join(h, "cache", "model-catalog", name)
		fi, err := os.Stat(path)
		if err != nil || !fi.ModTime().After(at) {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var cat struct {
			Catalog *struct {
				Config struct {
					Models []struct {
						ID string `json:"id"`
					} `json:"models"`
				} `json:"config"`
			} `json:"catalog"`
		}
		if json.Unmarshal(b, &cat) != nil || cat.Catalog == nil {
			continue
		}
		var out []string
		for _, m := range cat.Catalog.Config.Models {
			if m.ID != "" {
				out = append(out, m.ID)
			}
		}
		if len(out) > 0 {
			models, at = out, fi.ModTime()
		}
	}
	return models, at
}

// keychainService is the item Claude Code keeps dir's sign-in in on macOS.
func keychainService(dir string) string {
	if dir == "" {
		return "Claude Code-credentials"
	}
	sum := sha256.Sum256([]byte(dir))
	return "Claude Code-credentials-" + hex.EncodeToString(sum[:])[:8]
}

// readKeychain is overridden in tests.
var readKeychain = func(service string) ([]byte, error) {
	if runtime.GOOS != "darwin" {
		return nil, errors.New("no keychain")
	}
	name := os.Getenv("USER")
	if name == "" {
		if u, err := user.Current(); err == nil {
			name = u.Username
		}
	}
	return proc.Hide(exec.Command("security", "find-generic-password", "-s", service, "-a", name, "-w")).Output()
}

// ErrExpired is Token's answer for an access token past its expiry: Claude
// Code renews it the next time it runs (Renew).
var ErrExpired = errors.New("Claude sign-in expired (Claude Code renews it on its next run)")

// Token is dir's OAuth access token, read under Claude Code's refresh
// locks. Paddock never refreshes it: Claude Code does, as it runs.
func Token(dir string) (string, error) {
	release, err := refreshLocks(HomeDir(dir))
	if err != nil {
		return "", err
	}
	defer release()
	b, err := os.ReadFile(filepath.Join(HomeDir(dir), ".credentials.json"))
	if err != nil || !bytes.Contains(b, []byte("accessToken")) {
		if kb, kerr := readKeychain(keychainService(dir)); kerr == nil {
			b, err = bytes.TrimSpace(kb), nil
		}
	}
	if err != nil {
		return "", fmt.Errorf("no Claude sign-in found: %w", err)
	}
	var c struct {
		OAuth struct {
			Access    string `json:"accessToken"`
			ExpiresAt int64  `json:"expiresAt"`
		} `json:"claudeAiOauth"`
	}
	if err := json.Unmarshal(b, &c); err != nil || c.OAuth.Access == "" {
		return "", errors.New("Claude sign-in unreadable")
	}
	if c.OAuth.ExpiresAt > 0 && time.UnixMilli(c.OAuth.ExpiresAt).Before(time.Now()) {
		return "", ErrExpired
	}
	return c.OAuth.Access, nil
}

// UsageURL is Anthropic's plan usage endpoint for OAuth sign-ins.
var UsageURL = "https://api.anthropic.com/api/oauth/usage"

// Usage asks Anthropic how much of each plan window dir's account has used.
func Usage(ctx context.Context, client *http.Client, dir string) ([]Limit, error) {
	tok, err := Token(dir)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, UsageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("User-Agent", "claude-cli/2.1 (external, cli)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("usage: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, err
	}
	var out []Limit
	for kind, raw := range m {
		var w struct {
			Utilization *float64 `json:"utilization"`
			ResetsAt    string   `json:"resets_at"`
		}
		if json.Unmarshal(raw, &w) != nil || w.Utilization == nil {
			continue
		}
		l := Limit{Kind: kind, Used: *w.Utilization}
		if t, err := time.Parse(time.RFC3339, w.ResetsAt); err == nil {
			l.ResetsAt = t
		}
		out = append(out, l)
	}
	return out, nil
}

// Find locates the claude binary: $PADDOCK_CLAUDE_BIN, PATH, then where
// the native installer and npm put it.
func Find() (string, error) {
	if p := os.Getenv("PADDOCK_CLAUDE_BIN"); p != "" {
		return p, nil
	}
	if p, err := exec.LookPath("claude"); err == nil {
		return p, nil
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		filepath.Join(home, ".local", "bin", "claude"),
		filepath.Join(home, ".claude", "local", "claude"),
		"/opt/homebrew/bin/claude", "/usr/local/bin/claude",
	} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p, nil
		}
	}
	return "", errors.New("claude (Claude Code) is not installed")
}

// Limit is one plan window as Claude Code tells it.
type Limit struct {
	Kind     string // five_hour, seven_day, seven_day_opus, ...
	Used     float64
	ResetsAt time.Time
	Status   string // allowed | allowed_warning | rejected | ""
}
