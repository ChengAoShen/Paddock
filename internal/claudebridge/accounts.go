package claudebridge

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
	"paddock/internal/proc"
	"path/filepath"
	"runtime"
	"strings"
	"time"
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

// statePath is Claude Code's global state file for dir.
func statePath(dir string) string {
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
	b, err := os.ReadFile(statePath(dir))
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
var DefaultModels = []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2",
	"claude-opus-4-8", "claude-sonnet-4-6", "claude-haiku-4-5-20251001"}

// Models are the models Claude Code's catalog offers the account
// (<home>/cache/model-catalog/<org>-<sha256(account)[:12]>-cc.json).
func Models(dir string, in Info) []string {
	sum := sha256.Sum256([]byte(in.Account))
	path := filepath.Join(HomeDir(dir), "cache", "model-catalog", in.Org+"-"+hex.EncodeToString(sum[:])[:12]+"-cc.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return DefaultModels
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
	if json.Unmarshal(b, &cat) != nil || cat.Catalog == nil || len(cat.Catalog.Config.Models) == 0 {
		return DefaultModels
	}
	var out []string
	for _, m := range cat.Catalog.Config.Models {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	return out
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

// Renew has Claude Code renew dir's sign-in: it runs /usage there, a
// command Claude Code answers itself, asking no model and costing no
// quota, and before it Claude Code refreshes an access token that has run
// out (magpie's claude_usage_cli.go reads usage the same way). An account
// left unused for long kept its expired token, so its usage could never
// be read till a turn happened to run on it.
func (b *Bridge) Renew(ctx context.Context, dir string) error {
	bin, err := b.binary()
	if err != nil {
		return err
	}
	tmp, err := tempDir("renew-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, bin, "-p", "/usage", "--output-format", "json",
		"--tools", "", "--strict-mcp-config", "--setting-sources", "", "--settings", `{"disableDeepLinkRegistration":"disable"}`,
		"--no-session-persistence"))
	cmd.Dir = tmp
	cmd.Env = cleanEnv(os.Environ(), b.opt.Env, dir)
	cmd.Stdin = strings.NewReader("")
	out, err := cmd.Output()
	var res struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	if jerr := json.Unmarshal(bytes.TrimSpace(out), &res); jerr == nil && res.IsError {
		return fmt.Errorf("claude: %s", res.Result)
	}
	if err != nil {
		return fmt.Errorf("claude: %w", err)
	}
	return nil
}

// Warm sends dir's account one tiny turn on its cheapest model, which
// starts its 5-hour window (magpie's claude_warmup.go).
func (b *Bridge) Warm(ctx context.Context, dir string) error {
	bin, err := b.binary()
	if err != nil {
		return err
	}
	tmp, err := tempDir("warm-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, bin, "-p", "--output-format", "json", "--model", "haiku",
		"--tools", "", "--strict-mcp-config", "--setting-sources", "", "--settings", `{"disableDeepLinkRegistration":"disable"}`,
		"--no-session-persistence"))
	cmd.Dir = tmp
	cmd.Env = cleanEnv(os.Environ(), b.opt.Env, dir)
	cmd.Stdin = strings.NewReader("hi")
	out, err := cmd.Output()
	var res struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	if jerr := json.Unmarshal(bytes.TrimSpace(out), &res); jerr == nil && res.IsError {
		return fmt.Errorf("claude: %s", res.Result)
	}
	if err != nil {
		return fmt.Errorf("claude: %w", err)
	}
	return nil
}
