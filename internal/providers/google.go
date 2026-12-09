package providers

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
	"paddock/internal/pool"
)

// Google subscriptions reached through Code Assist (cloudcode-pa), with the
// sign-ins of Antigravity CLI (agy) and of the legacy Gemini CLI. Requests
// go upstream in Gemini's format inside Code Assist's envelope. Endpoints,
// OAuth clients, the envelope and its quirks follow magpie's
// provider/google.go and gateway/codeassist.go (MIT).

type googleApp struct {
	kind         string
	clientID     string
	clientSecret string
	base         string // generation, models, quota, onboarding
	loadBase     string // loadCodeAssist
}

var (
	antigravityApp = googleApp{kind: "antigravity",
		clientID:     "1071006060591-tmhssin2h21lcre235vtolojh4g403ep.apps.googleusercontent.com",
		clientSecret: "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",
		base:         "https://daily-cloudcode-pa.googleapis.com", loadBase: "https://cloudcode-pa.googleapis.com"}
	geminiCLIApp = googleApp{kind: "gemini-cli",
		clientID:     "681255809395-oo8ft2oprdrnp9e3aqf6av3hmdib135j.apps.googleusercontent.com",
		clientSecret: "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",
		base:         "https://cloudcode-pa.googleapis.com", loadBase: "https://cloudcode-pa.googleapis.com"}
)

// Overridable in tests.
var (
	GoogleTokenURL     = "https://oauth2.googleapis.com/token"
	GoogleBaseOverride = ""
	AgyManifestURL     = "https://antigravity-hub-auto-updater-974169037036.us-central1.run.app/manifest/latest-arm64-mac.yml"
	readAgyKeyring     = defaultAgyKeyring
)

func (a googleApp) baseURL() string {
	if GoogleBaseOverride != "" {
		return GoogleBaseOverride
	}
	return a.base
}

func (a googleApp) loadURL() string {
	if GoogleBaseOverride != "" {
		return GoogleBaseOverride
	}
	return a.loadBase
}

// GoogleProvider pools Antigravity or Gemini CLI sign-ins, one account
// per Google account (roster.go). The program's own sign-in (agy's
// keychain or token file, Gemini CLI's ~/.gemini) is this machine's own
// login: it stays out of the pool unless put in (SetOwnPooled).
type GoogleProvider struct {
	id     string
	app    googleApp
	client *http.Client
	fixed  []string // models from config

	rmu     sync.RWMutex // r, auths: Reread changes them
	r       roster
	auths   map[string]*googleAuth // home -> the sign-in read there; "" is the program's own
	project string                 // the user's own, from gateway.json

	mu       sync.Mutex
	models   []string
	modelsAt time.Time
	fetching bool
}

// NewAntigravityProvider reads agy's sign-in (the keychain / keyring, else
// its token file), or the token files in c.Homes.
func NewAntigravityProvider(c config.Provider) (*GoogleProvider, error) {
	return newGoogle(c, antigravityApp)
}

// NewGeminiCLIProvider reads Gemini CLI's sign-in (~/.gemini/oauth_creds.json),
// or the credential files in c.Homes.
func NewGeminiCLIProvider(c config.Provider) (*GoogleProvider, error) {
	return newGoogle(c, geminiCLIApp)
}

func newGoogle(c config.Provider, app googleApp) (*GoogleProvider, error) {
	client, err := ClientFor(c.Proxy)
	if err != nil {
		return nil, fmt.Errorf("provider %s: %w", c.ID, err)
	}
	p := &GoogleProvider{id: c.ID, app: app, client: client, fixed: c.Models, project: c.Project, auths: map[string]*googleAuth{}}
	p.r = newRoster(app.kind, "", p.legacyID, func(id string) Auth { return googleSeat{p, id} })
	homes := []string{""}
	if len(c.Homes) > 0 {
		homes = homes[:0]
		for _, h := range c.Homes {
			homes = append(homes, expandHome(h))
		}
	}
	p.rmu.Lock()
	p.r.read(p.r.add(homes), p.readHome)
	p.r.rebuild()
	n := len(p.r.accts)
	p.rmu.Unlock()
	if n == 0 {
		return nil, fmt.Errorf("provider %s: no %s sign-in found", c.ID, app.kind)
	}
	return p, nil
}

// readHome is roster's homeRead for a sign-in ("" the program's own, else
// a token file). A sign-in read before with the same refresh token is
// kept, with its access token and project. p.rmu is held.
func (p *GoogleProvider) readHome(h string) (person, bool, error) {
	var a *googleAuth
	var err error
	if h == "" {
		a, err = loadGoogleDefault(p.app)
	} else {
		a, err = loadGoogleFile(p.app, h)
	}
	if err != nil {
		if errors.Is(err, errSignedOut) || errors.Is(err, fs.ErrNotExist) {
			delete(p.auths, h)
			return person{}, false, nil
		}
		return person{}, false, err
	}
	email := a.email
	if old := p.auths[h]; old != nil && old.refresh == a.refresh {
		a = old
	} else {
		a.app, a.client, a.configProject = p.app, p.client, p.project
		p.auths[h] = a
	}
	// Who it is, the Google account's email, makes the id; one of no
	// known email, its sign-in.
	key, label := "\x00"+a.refresh, email
	if email != "" {
		key = strings.ToLower(email)
	} else {
		label = "Google"
	}
	a.mu.Lock()
	plan := cmp.Or(a.paidTier, a.tier)
	a.mu.Unlock()
	return person{key: key, label: label, plan: plan}, true, nil
}

// legacyID is the id the sign-in at h had before 0.0.7. p.rmu is held.
func (p *GoogleProvider) legacyID(h string) string {
	if a := p.auths[h]; a != nil {
		return shortHash(p.app.kind + ":" + a.refresh)
	}
	return ""
}

// googleSeat is an account's Auth: the sign-in of its preferred home.
type googleSeat struct {
	p  *GoogleProvider
	id string
}

func (s googleSeat) auth() (*googleAuth, error) {
	s.p.rmu.RLock()
	defer s.p.rmu.RUnlock()
	if _, h, ok := s.p.r.person(s.id); ok && s.p.auths[h] != nil {
		return s.p.auths[h], nil
	}
	return nil, errors.New("this Google sign-in is gone")
}

func (s googleSeat) Apply(ctx context.Context, h http.Header) error {
	a, err := s.auth()
	if err != nil {
		return err
	}
	return a.Apply(ctx, h)
}

func (s googleSeat) Refresh(ctx context.Context) error {
	a, err := s.auth()
	if err != nil {
		return err
	}
	return a.Refresh(ctx)
}

// gauth is account a's sign-in.
func gauth(a *Account) (*googleAuth, error) {
	if s, ok := a.Auth.(googleSeat); ok {
		return s.auth()
	}
	return nil, errors.New("not a Google account")
}

// Reread reads again who each sign-in is: a sign-in in the program itself
// (its own login) moves its home to that account.
func (p *GoogleProvider) Reread() bool {
	p.rmu.Lock()
	defer p.rmu.Unlock()
	p.r.read(p.r.homes, p.readHome)
	changed, _ := p.r.rebuild()
	return changed
}

func (p *GoogleProvider) OwnHome() (OwnHome, bool) {
	p.rmu.RLock()
	defer p.rmu.RUnlock()
	return p.r.ownHome()
}

func (p *GoogleProvider) SetOwnPooled(on bool) {
	p.rmu.Lock()
	defer p.rmu.Unlock()
	p.r.ownOut = !on
	p.r.rebuild()
}

func (p *GoogleProvider) RestoreOwn(saved OwnHome) {
	p.rmu.Lock()
	defer p.rmu.Unlock()
	p.r.restoreOwn(saved)
}

// errSignedOut: the program has no sign-in to read.
var errSignedOut = errors.New("not signed in")

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") {
		h, _ := os.UserHomeDir()
		return filepath.Join(h, p[2:])
	}
	return p
}

func geminiDir() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".gemini")
}

func loadGoogleDefault(app googleApp) (*googleAuth, error) {
	if app.kind == "gemini-cli" {
		return loadGoogleFile(app, filepath.Join(geminiDir(), "oauth_creds.json"))
	}
	if os.Getenv("GEMINI_API_KEY") != "" || os.Getenv("GOOGLE_API_KEY") != "" || os.Getenv("AGY_ADC_AUTH") != "" {
		return nil, fmt.Errorf("agy is set to use a key: %w", errSignedOut)
	}
	// the keyring holds agy's sign-in; a token file stands in where it has
	// none (WSL, Linux without D-Bus). The fresher of the two wins.
	var best *googleAuth
	if b, err := readAgyKeyring(); err == nil {
		if a, err := parseAgyToken(b); err == nil {
			best = a
		}
	}
	if a, err := loadGoogleFile(app, filepath.Join(geminiDir(), "antigravity-cli", "antigravity-oauth-token")); err == nil {
		if best == nil || a.expiry.After(best.expiry) {
			best = a
		}
	}
	if best == nil {
		return nil, fmt.Errorf("agy: %w", errSignedOut)
	}
	return best, nil
}

func defaultAgyKeyring() ([]byte, error) {
	switch runtime.GOOS {
	case "darwin":
		return exec.Command("security", "find-generic-password", "-s", "gemini", "-a", "antigravity", "-w").Output()
	case "linux":
		return exec.Command("secret-tool", "lookup", "service", "gemini", "username", "antigravity").Output()
	}
	return nil, errors.New("no keyring")
}

// agyDecode undoes go-keyring's encodings.
func agyDecode(b []byte) []byte {
	s := strings.TrimSpace(string(b))
	if rest, ok := strings.CutPrefix(s, "go-keyring-base64:"); ok {
		if d, err := base64.StdEncoding.DecodeString(rest); err == nil {
			return d
		}
	}
	if rest, ok := strings.CutPrefix(s, "go-keyring-encoded:"); ok {
		if d, err := hex.DecodeString(rest); err == nil {
			return d
		}
	}
	return []byte(s)
}

func parseAgyToken(b []byte) (*googleAuth, error) {
	var t struct {
		Token struct {
			Access  string `json:"access_token"`
			Refresh string `json:"refresh_token"`
			Expiry  string `json:"expiry"`
		} `json:"token"`
		Email   string `json:"id_token_email"`
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(agyDecode(b), &t); err != nil {
		return nil, err
	}
	if t.Token.Refresh == "" {
		return nil, fmt.Errorf("no refresh token: %w", errSignedOut)
	}
	a := &googleAuth{access: t.Token.Access, refresh: t.Token.Refresh, email: t.Email}
	a.expiry, _ = time.Parse(time.RFC3339Nano, t.Token.Expiry)
	if a.email == "" {
		a.email = jwtEmail(t.IDToken)
	}
	return a, nil
}

func loadGoogleFile(app googleApp, path string) (*googleAuth, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if app.kind == "antigravity" {
		return parseAgyToken(b)
	}
	var c struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expiry  int64  `json:"expiry_date"`
		IDToken string `json:"id_token"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if c.Refresh == "" {
		return nil, fmt.Errorf("no refresh token: %w", errSignedOut)
	}
	a := &googleAuth{access: c.Access, refresh: c.Refresh, expiry: time.UnixMilli(c.Expiry), email: jwtEmail(c.IDToken)}
	var accts struct {
		Active string `json:"active"`
	}
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(path), "google_accounts.json")); err == nil && json.Unmarshal(b, &accts) == nil && accts.Active != "" {
		a.email = accts.Active
	}
	return a, nil
}

func jwtEmail(tok string) string {
	parts := strings.Split(tok, ".")
	if len(parts) < 2 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var c struct {
		Email string `json:"email"`
	}
	_ = json.Unmarshal(b, &c)
	return c.Email
}

// googleAuth is one Google sign-in. Refreshed tokens are kept in memory:
// Google's refresh tokens don't turn over, so the agent's file stays good.
type googleAuth struct {
	app    googleApp
	client *http.Client

	mu            sync.Mutex
	access        string
	refresh       string
	expiry        time.Time
	email         string
	project       string
	configProject string // the user's own, from gateway.json
	tier          string
	paidTier      string
	projectAt     time.Time
}

func (a *googleAuth) Apply(ctx context.Context, h http.Header) error {
	a.mu.Lock()
	stale := a.access == "" || time.Until(a.expiry) < 2*time.Minute
	a.mu.Unlock()
	if stale {
		if err := a.Refresh(ctx); err != nil {
			return err
		}
	}
	a.mu.Lock()
	h.Set("Authorization", "Bearer "+a.access)
	a.mu.Unlock()
	return nil
}

func (a *googleAuth) Refresh(ctx context.Context) error {
	a.mu.Lock()
	rt := a.refresh
	a.mu.Unlock()
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {rt}, "client_id": {a.app.clientID}, "client_secret": {a.app.clientSecret}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, GoogleTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := a.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != 200 {
		return fmt.Errorf("google refresh: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out struct {
		Access  string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &out); err != nil || out.Access == "" {
		return errors.New("google refresh: no access token")
	}
	a.mu.Lock()
	a.access, a.expiry = out.Access, time.Now().Add(time.Duration(out.Expires)*time.Second)
	a.mu.Unlock()
	return nil
}

func (p *GoogleProvider) ID() string   { return p.id }
func (p *GoogleProvider) Kind() string { return p.app.kind }
func (p *GoogleProvider) Accounts() []*Account {
	p.rmu.RLock()
	defer p.rmu.RUnlock()
	return p.r.accts
}
func (p *GoogleProvider) Formats(string) []Format          { return []Format{Gemini} }
func (p *GoogleProvider) Client() *http.Client             { return p.client }
func (p *GoogleProvider) Observe(*Account, *http.Response) {}

// ---- Code Assist calls ----

var agyVersion struct {
	sync.Mutex
	v  string
	at time.Time
}

// antigravityVersion is the Antigravity app's latest version, for its
// User-Agent (cached 6 hours; 2.9.1 when the manifest can't be read).
func (p *GoogleProvider) antigravityVersion(ctx context.Context) string {
	agyVersion.Lock()
	defer agyVersion.Unlock()
	if agyVersion.v != "" && time.Since(agyVersion.at) < 6*time.Hour {
		return agyVersion.v
	}
	agyVersion.v, agyVersion.at = "2.9.1", time.Now()
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, AgyManifestURL, nil)
	if err != nil {
		return agyVersion.v
	}
	req.Header.Set("User-Agent", "electron-builder")
	resp, err := p.client.Do(req)
	if err != nil {
		return agyVersion.v
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "version:"); ok && resp.StatusCode == 200 {
			agyVersion.v = strings.Trim(strings.TrimSpace(v), `"'`)
			break
		}
	}
	return agyVersion.v
}

func (p *GoogleProvider) userAgent(ctx context.Context, model string) string {
	if p.app.kind == "antigravity" {
		return fmt.Sprintf("antigravity/hub/%s %s/%s", p.antigravityVersion(ctx), runtime.GOOS, runtime.GOARCH)
	}
	if model == "" {
		model = "gemini-2.5-pro"
	}
	plat := map[string]string{"windows": "win32"}[runtime.GOOS]
	if plat == "" {
		plat = runtime.GOOS
	}
	arch := map[string]string{"amd64": "x64"}[runtime.GOARCH]
	if arch == "" {
		arch = runtime.GOARCH
	}
	return fmt.Sprintf("GeminiCLI/0.61.0/%s (%s; %s; terminal)", model, plat, arch)
}

// call posts one Code Assist method.
func (p *GoogleProvider) call(ctx context.Context, a *Account, base, method string, body any, out any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1internal:"+method, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", p.userAgent(ctx, ""))
	if err := a.Auth.Apply(ctx, req.Header); err != nil {
		return err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: HTTP %d: %s", method, resp.StatusCode, truncateStr(string(rb), 300))
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(rb, out)
}

func truncateStr(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// ensureProject finds the account's Code Assist project, onboarding it to
// its default tier when it has none (loadCodeAssist, onboardUser); kept an
// hour.
func (p *GoogleProvider) ensureProject(ctx context.Context, a *Account) (string, error) {
	ga, err := gauth(a)
	if err != nil {
		return "", err
	}
	ga.mu.Lock()
	if ga.project != "" && !ga.projectAt.IsZero() && time.Since(ga.projectAt) < time.Hour {
		proj := ga.project
		ga.mu.Unlock()
		return proj, nil
	}
	userProj := ga.configProject
	ga.mu.Unlock()
	meta := map[string]any{"ideType": "IDE_UNSPECIFIED", "platform": "PLATFORM_UNSPECIFIED", "pluginType": "GEMINI"}
	if p.app.kind == "antigravity" {
		meta = map[string]any{"ideType": "ANTIGRAVITY"}
	}
	body := map[string]any{"metadata": meta}
	if userProj != "" && p.app.kind == "gemini-cli" {
		meta["duetProject"] = userProj
		body["cloudaicompanionProject"] = userProj
	}
	var load struct {
		Project     json.RawMessage `json:"cloudaicompanionProject"`
		CurrentTier *struct {
			ID string `json:"id"`
		} `json:"currentTier"`
		PaidTier *struct {
			ID string `json:"id"`
		} `json:"paidTier"`
		AllowedTiers []struct {
			ID        string `json:"id"`
			IsDefault bool   `json:"isDefault"`
		} `json:"allowedTiers"`
	}
	if err := p.call(ctx, a, p.app.loadURL(), "loadCodeAssist", body, &load); err != nil {
		return "", err
	}
	proj := projectID(load.Project)
	tier, paid := "", ""
	if load.CurrentTier != nil {
		tier = load.CurrentTier.ID
	}
	if load.PaidTier != nil {
		paid = load.PaidTier.ID
	}
	if proj == "" && p.app.kind == "gemini-cli" && load.CurrentTier != nil {
		proj = userProj
	}
	if proj == "" {
		tierID := "free-tier"
		for _, t := range load.AllowedTiers {
			if t.IsDefault {
				tierID = t.ID
			}
		}
		var onboard map[string]any
		if p.app.kind == "antigravity" {
			onboard = map[string]any{"tier_id": tierID, "metadata": map[string]any{"ide_type": "ANTIGRAVITY", "ide_version": p.antigravityVersion(ctx), "ide_name": "antigravity"}}
		} else {
			onboard = map[string]any{"tierId": tierID, "metadata": meta}
			if userProj != "" {
				onboard["cloudaicompanionProject"] = userProj
			}
		}
		for i := 0; i < 5 && proj == ""; i++ {
			var op struct {
				Done     bool `json:"done"`
				Response struct {
					Project json.RawMessage `json:"cloudaicompanionProject"`
				} `json:"response"`
			}
			if err := p.call(ctx, a, p.app.baseURL(), "onboardUser", onboard, &op); err != nil {
				return "", err
			}
			if op.Done {
				proj = projectID(op.Response.Project)
				break
			}
			select {
			case <-time.After(2 * time.Second):
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		if tier == "" {
			tier = tierID
		}
	}
	if proj == "" {
		return "", errors.New("Code Assist gave this account no project (set \"project\" in gateway.json)")
	}
	ga.mu.Lock()
	ga.project, ga.tier, ga.paidTier, ga.projectAt = proj, tier, paid, time.Now()
	ga.mu.Unlock()
	plan := paid
	if plan == "" {
		plan = tier
	}
	a.SetPlan(plan)
	return proj, nil
}

func projectID(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var o struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &o)
	return o.ID
}

// ---- models ----

var (
	antigravityFallback = []string{"gemini-pro-agent", "gemini-3.1-pro-low", "gemini-3-flash", "gemini-3.1-flash-lite",
		"claude-opus-4-6-thinking", "claude-sonnet-4-6", "gpt-oss-120b-medium"}
	geminiCLIModels = []string{"gemini-3.1-pro-preview", "gemini-3-pro-preview", "gemini-3-flash-preview",
		"gemini-2.5-pro", "gemini-2.5-flash", "gemini-2.5-flash-lite"}
	antigravityHidden = map[string]bool{"chat_20706": true, "chat_23310": true, "tab_flash_lite_preview": true,
		"tab_jump_flash_lite_preview": true, "gemini-2.5-flash-thinking": true, "gemini-2.5-pro": true}
)

func (p *GoogleProvider) Models(ctx context.Context) []string {
	if len(p.fixed) > 0 {
		return p.fixed
	}
	if p.app.kind == "gemini-cli" {
		return geminiCLIModels
	}
	p.mu.Lock()
	have, at, fetching := p.models, p.modelsAt, p.fetching
	stale := time.Since(at) > time.Hour
	if stale && !fetching {
		p.fetching = true
	}
	p.mu.Unlock()
	if stale && !fetching {
		fetch := func() {
			fctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			var ms []string
			err := errSignedOut
			accts := p.Accounts()
			if len(accts) > 0 {
				ms, _, err = p.fetchModels(fctx, accts[0])
			}
			p.mu.Lock()
			if err == nil && len(ms) > 0 {
				p.models = ms
			}
			if len(accts) > 0 { // none in the pool: asked again once one is
				p.modelsAt = time.Now()
			}
			p.fetching = false
			p.mu.Unlock()
		}
		if at.IsZero() {
			fetch() // the first listing waits for the account's own list
			p.mu.Lock()
			have = p.models
			p.mu.Unlock()
		} else {
			go fetch()
		}
	}
	if len(have) == 0 {
		return antigravityFallback
	}
	return have
}

type agyModel struct {
	Disabled  bool `json:"disabled"`
	QuotaInfo *struct {
		Remaining *float64 `json:"remainingFraction"`
		ResetTime string   `json:"resetTime"`
	} `json:"quotaInfo"`
}

// fetchModels asks Antigravity which models the account has
// (fetchAvailableModels), with their quota.
func (p *GoogleProvider) fetchModels(ctx context.Context, a *Account) ([]string, map[string]agyModel, error) {
	proj, err := p.ensureProject(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	ga, err := gauth(a)
	if err != nil {
		return nil, nil, err
	}
	ga.mu.Lock()
	tiers := []string{ga.paidTier, ga.tier}
	ga.mu.Unlock()
	var out struct {
		Models map[string]agyModel `json:"models"`
	}
	err = errors.New("no tier answered")
	for _, t := range append(tiers, "") {
		if t == "free-tier" || t == "legacy-tier" {
			continue
		}
		body := map[string]any{"project": proj}
		if t != "" {
			body["entitlement"] = map[string]any{"userTier": t}
		}
		if err = p.call(ctx, a, p.app.baseURL(), "fetchAvailableModels", body, &out); err == nil {
			break
		}
	}
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	for id, m := range out.Models {
		if m.Disabled || antigravityHidden[id] || strings.HasPrefix(id, "chat_") || strings.HasPrefix(id, "tab_") {
			continue
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, out.Models, nil
}

// ---- requests ----

func (p *GoogleProvider) Build(ctx context.Context, a *Account, r Request) (*http.Request, error) {
	proj, err := p.ensureProject(ctx, a)
	if err != nil {
		return nil, err
	}
	var body map[string]any
	if err := json.Unmarshal(r.Body, &body); err != nil {
		return nil, err
	}
	delete(body, "model")
	shapeCodeAssist(body, p.app.kind, r.Model)
	env := map[string]any{"model": r.Model, "project": proj, "request": body}
	if p.app.kind == "antigravity" {
		env["userAgent"] = "antigravity"
		env["requestType"] = "agent"
		env["requestId"] = "agent-" + randID(12)
		body["sessionId"] = googleSession(body, r.Session)
	} else {
		env["user_prompt_id"] = randID(12)
	}
	eb, _ := json.Marshal(env)
	req, err := newReq(ctx, p.app.baseURL()+"/v1internal:streamGenerateContent?alt=sse", eb)
	if err != nil {
		return nil, err
	}
	req.Header.Del("Accept")
	req.Header.Set("User-Agent", p.userAgent(ctx, r.Model))
	if err := a.Auth.Apply(ctx, req.Header); err != nil {
		return nil, err
	}
	return req, nil
}

func randID(n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b)
}

// googleSession is the conversation's session id, the same for every turn:
// "-" and a number from the first user text (magpie's antigravity session).
func googleSession(body map[string]any, session string) string {
	seed := session
	if seed == "" {
		if cs, ok := body["contents"].([]any); ok {
			for _, c := range cs {
				cm, _ := c.(map[string]any)
				if cm["role"] != "user" {
					continue
				}
				parts, _ := cm["parts"].([]any)
				for _, pt := range parts {
					if t, ok := pt.(map[string]any)["text"].(string); ok && t != "" {
						seed = t
						break
					}
				}
				if seed != "" {
					break
				}
			}
		}
	}
	sum := sha256.Sum256([]byte(seed))
	return fmt.Sprintf("-%d", binary.BigEndian.Uint64(sum[:8])&0x7fffffffffffffff)
}

const skipSignature = "skip_thought_signature_validator"

var badToolID = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// shapeCodeAssist fits a Gemini request to what Code Assist accepts for
// the app and model (magpie's codeassist.go quirks).
func shapeCodeAssist(body map[string]any, kind, model string) {
	claude := strings.HasPrefix(model, "claude-")
	agy := kind == "antigravity"
	contents, _ := body["contents"].([]any)
	for _, c := range contents {
		cm, _ := c.(map[string]any)
		parts, _ := cm["parts"].([]any)
		var kept []any
		for _, pt := range parts {
			pm, _ := pt.(map[string]any)
			if pm == nil {
				continue
			}
			if th, _ := pm["thought"].(bool); th {
				continue // thinking is never sent back
			}
			if fc, ok := pm["functionCall"].(map[string]any); ok {
				if s, _ := pm["thoughtSignature"].(string); s == "" {
					pm["thoughtSignature"] = skipSignature
				}
				if agy {
					if id, ok := fc["id"].(string); ok {
						fc["id"] = badToolID.ReplaceAllString(id, "_")
					}
				}
			}
			if fr, ok := pm["functionResponse"].(map[string]any); ok && agy {
				if id, ok := fr["id"].(string); ok {
					fr["id"] = badToolID.ReplaceAllString(id, "_")
				}
				if resp, ok := fr["response"].(map[string]any); ok {
					if v, ok := resp["output"]; ok && len(resp) == 1 {
						fr["response"] = map[string]any{"result": v}
					} else if v, ok := resp["error"]; ok && len(resp) == 1 {
						fr["response"] = map[string]any{"result": v}
					}
				}
			}
			if claude && agy {
				delete(pm, "thoughtSignature")
				if _, ok := pm["functionCall"]; ok {
					pm["thoughtSignature"] = skipSignature
				}
			}
			kept = append(kept, pm)
		}
		if len(kept) == 0 {
			kept = []any{map[string]any{"text": "."}}
		}
		cm["parts"] = kept
	}
	if len(contents) > 0 {
		if first, _ := contents[0].(map[string]any); first["role"] == "model" {
			contents = append([]any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "[Continuing from previous AI thoughts...]"}}}}, contents...)
		}
		if last, _ := contents[len(contents)-1].(map[string]any); last["role"] == "model" {
			contents = append(contents, map[string]any{"role": "user", "parts": []any{map[string]any{"text": "Continue."}}})
		}
		body["contents"] = contents
	}
	if si, ok := body["systemInstruction"].(map[string]any); ok {
		si["role"] = "user"
	}
	if tools, ok := body["tools"].([]any); ok {
		for _, t := range tools {
			tm, _ := t.(map[string]any)
			decls, _ := tm["functionDeclarations"].([]any)
			for _, d := range decls {
				dm, _ := d.(map[string]any)
				if !agy {
					continue
				}
				schema := dm["parametersJsonSchema"]
				if schema == nil {
					schema = dm["parameters"]
				}
				delete(dm, "parametersJsonSchema")
				dm["parameters"] = plainSchema(schema, defsOf(schema), 0)
			}
		}
		if claude && agy {
			body["toolConfig"] = map[string]any{"functionCallingConfig": map[string]any{"mode": "VALIDATED"}}
		}
	}
	gc, _ := body["generationConfig"].(map[string]any)
	if gc == nil {
		gc = map[string]any{}
		body["generationConfig"] = gc
	}
	if agy && !claude {
		delete(gc, "maxOutputTokens")
	}
	th, _ := gc["thinkingConfig"].(map[string]any)
	switch {
	case strings.HasPrefix(model, "gpt-oss"):
		delete(gc, "thinkingConfig")
	case claude:
		if !strings.Contains(model, "thinking") {
			delete(gc, "thinkingConfig")
		} else {
			budget := 8192
			if th != nil {
				if b, ok := th["thinkingBudget"].(float64); ok && b > 0 {
					budget = int(b)
				}
			}
			gc["thinkingConfig"] = map[string]any{"thinkingBudget": budget, "includeThoughts": true}
			gc["maxOutputTokens"] = budget + 32000
		}
	case strings.HasPrefix(model, "gemini-3") || model == "gemini-pro-agent":
		level := "high"
		if th != nil {
			if b, ok := th["thinkingBudget"].(float64); ok && b > 0 && b <= 4096 {
				level = "low"
			}
		}
		gc["thinkingConfig"] = map[string]any{"thinkingLevel": level, "includeThoughts": true}
	default:
		if th == nil {
			th = map[string]any{}
		}
		th["includeThoughts"] = true
		gc["thinkingConfig"] = th
	}
}

func defsOf(schema any) map[string]any {
	m, _ := schema.(map[string]any)
	if d, ok := m["$defs"].(map[string]any); ok {
		return d
	}
	d, _ := m["definitions"].(map[string]any)
	return d
}

var plainKeys = map[string]bool{"description": true, "nullable": true, "required": true, "pattern": true, "minimum": true,
	"maximum": true, "minLength": true, "maxLength": true, "minItems": true, "maxItems": true, "propertyOrdering": true,
	"type": true, "properties": true, "items": true, "enum": true}

// plainSchema is a JSON schema in the subset Antigravity takes: $ref
// resolved, allOf merged, anyOf/oneOf folded into nullable, one type a
// node, string enums, only the keys it knows (magpie's plainSchema).
func plainSchema(v any, defs map[string]any, depth int) map[string]any {
	m, ok := v.(map[string]any)
	if !ok || depth > 12 {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	if ref, ok := m["$ref"].(string); ok {
		name := ref[strings.LastIndex(ref, "/")+1:]
		if d, ok := defs[name]; ok {
			return plainSchema(d, defs, depth+1)
		}
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	src := map[string]any{}
	for k, x := range m {
		src[k] = x
	}
	if all, ok := src["allOf"].([]any); ok {
		for _, part := range all {
			pm := plainSchema(part, defs, depth+1)
			for k, x := range pm {
				if k == "properties" {
					props, _ := src["properties"].(map[string]any)
					if props == nil {
						props = map[string]any{}
					}
					for pk, pv := range x.(map[string]any) {
						props[pk] = pv
					}
					src["properties"] = props
				} else if _, has := src[k]; !has {
					src[k] = x
				}
			}
		}
	}
	nullable := false
	for _, k := range []string{"anyOf", "oneOf"} {
		vs, ok := src[k].([]any)
		if !ok {
			continue
		}
		var pick any
		for _, x := range vs {
			if xm, ok := x.(map[string]any); ok && xm["type"] == "null" {
				nullable = true
				continue
			}
			if pick == nil {
				pick = x
			}
		}
		if pick != nil {
			pm := plainSchema(pick, defs, depth+1)
			for kk, x := range pm {
				if _, has := src[kk]; !has || kk == "type" {
					src[kk] = x
				}
			}
		}
	}
	out := map[string]any{}
	switch t := src["type"].(type) {
	case string:
		out["type"] = t
	case []any:
		for _, x := range t {
			if s, _ := x.(string); s == "null" {
				nullable = true
			} else if s != "" && out["type"] == nil {
				out["type"] = s
			}
		}
	}
	if out["type"] == nil {
		if _, ok := src["properties"]; ok {
			out["type"] = "object"
		} else if _, ok := src["items"]; ok {
			out["type"] = "array"
		} else {
			out["type"] = "string"
		}
	}
	for k, x := range src {
		if !plainKeys[k] || k == "type" {
			continue
		}
		switch k {
		case "properties":
			props := map[string]any{}
			if pm, ok := x.(map[string]any); ok {
				for pk, pv := range pm {
					props[pk] = plainSchema(pv, defs, depth+1)
				}
			}
			out[k] = props
		case "items":
			out[k] = plainSchema(x, defs, depth+1)
		case "enum":
			var es []any
			if xs, ok := x.([]any); ok {
				for _, e := range xs {
					if s, ok := e.(string); ok && s != "" {
						es = append(es, s)
					}
				}
			}
			if len(es) > 0 {
				out[k] = es
				out["type"] = "string"
			}
		default:
			out[k] = x
		}
	}
	if out["type"] == "object" {
		if _, ok := out["properties"]; !ok {
			out["properties"] = map[string]any{}
		}
	}
	if nullable {
		out["nullable"] = true
	}
	return out
}

// ---- quota ----

// PollUsage reads each account's quota: Antigravity's pools
// (retrieveUserQuotaSummary, else each model's quotaInfo), Gemini CLI's
// per-model daily buckets (retrieveUserQuota).
func (p *GoogleProvider) PollUsage(ctx context.Context) error {
	var last error
	for _, a := range p.Accounts() {
		var err error
		if p.app.kind == "antigravity" {
			err = p.pollAntigravity(ctx, a)
		} else {
			err = p.pollGeminiCLI(ctx, a)
		}
		if err != nil {
			a.State.QuotaFailed(err.Error())
			last = err
		}
	}
	return last
}

func usedOf(remaining *float64) float64 {
	if remaining == nil {
		return 100
	}
	return (1 - *remaining) * 100
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func (p *GoogleProvider) pollAntigravity(ctx context.Context, a *Account) error {
	proj, err := p.ensureProject(ctx, a)
	if err != nil {
		return err
	}
	var sum struct {
		Groups []struct {
			DisplayName string `json:"displayName"`
			Buckets     []struct {
				Window    string   `json:"window"`
				Remaining *float64 `json:"remainingFraction"`
				ResetTime string   `json:"resetTime"`
				Disabled  bool     `json:"disabled"`
			} `json:"buckets"`
		} `json:"groups"`
	}
	if err := p.call(ctx, a, p.app.baseURL(), "retrieveUserQuotaSummary", map[string]any{"project": proj}, &sum); err == nil && len(sum.Groups) > 0 {
		for _, g := range sum.Groups {
			name := strings.TrimSuffix(strings.TrimSpace(g.DisplayName), " Models")
			name = strings.ReplaceAll(strings.ReplaceAll(name, "Claude and GPT models", "Claude & GPT"), "Claude and GPT", "Claude & GPT")
			for _, b := range g.Buckets {
				if b.Disabled {
					continue
				}
				w := pool.Window{UsedPercent: usedOf(b.Remaining), ResetAt: parseTime(b.ResetTime), Minutes: 5 * 60}
				if b.Window == "weekly" {
					w.Minutes = 7 * 24 * 60
				}
				w.Kind = pool.KindOf(w.Minutes)
				a.State.SetWindow(name+" "+w.Kind, w)
			}
		}
		return nil
	}
	_, models, err := p.fetchModels(ctx, a)
	if err != nil {
		return err
	}
	for id, m := range models {
		if m.QuotaInfo == nil || m.Disabled || strings.HasPrefix(id, "chat_") || strings.HasPrefix(id, "tab_") {
			continue
		}
		a.State.SetWindow(id, pool.Window{Kind: pool.Kind5h, Minutes: 5 * 60, UsedPercent: usedOf(m.QuotaInfo.Remaining), ResetAt: parseTime(m.QuotaInfo.ResetTime)})
	}
	return nil
}

func (p *GoogleProvider) pollGeminiCLI(ctx context.Context, a *Account) error {
	proj, err := p.ensureProject(ctx, a)
	if err != nil {
		return err
	}
	var q struct {
		Buckets []struct {
			ModelID   string   `json:"modelId"`
			Remaining *float64 `json:"remainingFraction"`
			ResetTime string   `json:"resetTime"`
		} `json:"buckets"`
	}
	if err := p.call(ctx, a, p.app.baseURL(), "retrieveUserQuota", map[string]any{"project": proj}, &q); err != nil {
		return err
	}
	for _, b := range q.Buckets {
		if b.ModelID == "" || strings.HasSuffix(b.ModelID, "_vertex") {
			continue
		}
		a.State.SetWindow(b.ModelID, pool.Window{Kind: pool.KindDay, Minutes: 24 * 60, UsedPercent: usedOf(b.Remaining), ResetAt: parseTime(b.ResetTime)})
	}
	return nil
}
