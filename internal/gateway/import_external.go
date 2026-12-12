package gateway

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"paddock/internal/config"
	"paddock/internal/providers"
)

type ExternalCandidate struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Name    string `json:"name"`
	BaseURL string `json:"base_url"`
	KeyHint string `json:"key_hint"`
	Status  string `json:"status"`
}

type ExternalScanResult struct {
	Candidates []ExternalCandidate `json:"candidates"`
	Notes      []string            `json:"notes"`
}

type externalItem struct {
	preview  ExternalCandidate
	provider config.Provider
}

type externalScanner struct {
	home    string
	self    []string
	items   []externalItem
	notes   []string
	secrets map[string]struct{}
}

// Serialize external imports across the read, merge and provider publication.
var externalImportMu sync.Mutex

func scanExternal(home string, self ...string) *externalScanner {
	s := &externalScanner{home: home, self: self, notes: []string{}, secrets: map[string]struct{}{}}
	for _, path := range []string{".cc-switch/config.json", ".cc-switch/providers.json", ".config/cc-switch/config.json"} {
		var value any
		if s.readJSON("CC Switch", path, &value) {
			s.ccSwitch(value, "")
		}
	}
	var settings map[string]any
	if s.readJSON("Claude Code", ".claude/settings.json", &settings) {
		env, _ := settings["env"].(map[string]any)
		base := externalString(env, "ANTHROPIC_BASE_URL")
		key := externalString(env, "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_API_KEY")
		if base == "" && key != "" {
			base = "https://api.anthropic.com"
		}
		s.add("Claude Code", "Claude Code", base, key, "anthropic", externalModels(settings))
	}
	s.codex()
	return s
}

func (s *externalScanner) read(source, path string) []byte {
	file, err := os.Open(filepath.Join(s.home, path))
	if err == nil {
		defer file.Close()
		const limit = 8 << 20
		data, readErr := io.ReadAll(io.LimitReader(file, limit+1))
		if readErr == nil && len(data) <= limit {
			return data
		}
	}
	note := "could not read "
	if errors.Is(err, os.ErrNotExist) {
		note = "missing "
	}
	s.notes = append(s.notes, source+": "+note+path)
	return nil
}

func (s *externalScanner) readJSON(source, path string, out any) bool {
	data := s.read(source, path)
	if data == nil {
		return false
	}
	if json.Unmarshal(data, out) != nil {
		s.notes = append(s.notes, source+": invalid JSON in "+path)
		return false
	}
	return true
}

func externalString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func externalModels(m map[string]any) []string {
	var models []string
	if model := externalString(m, "model"); model != "" {
		models = append(models, model)
	}
	switch values := m["models"].(type) {
	case []any:
		for _, v := range values {
			switch model := v.(type) {
			case string:
				if model != "" {
					models = append(models, model)
				}
			case map[string]any:
				if id := externalString(model, "id", "name"); id != "" {
					models = append(models, id)
				}
			}
		}
	case map[string]any:
		models = append(models, slices.Sorted(maps.Keys(values))...)
	}
	return models
}

func (s *externalScanner) ccSwitch(value any, label string) {
	switch v := value.(type) {
	case []any:
		for _, child := range v {
			s.ccSwitch(child, label)
		}
	case map[string]any:
		if _, wrapped := v["settingsConfig"]; wrapped {
			if settings, ok := v["settingsConfig"].(map[string]any); ok {
				env, _ := settings["env"].(map[string]any)
				if key := externalString(env, "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_API_KEY"); key != "" {
					s.add("CC Switch", externalString(v, "name"), externalString(env, "ANTHROPIC_BASE_URL"), key, "anthropic", externalModels(settings))
				}
			}
		}
		key := externalString(v, "apiKey", "api_key", "token")
		base := externalString(v, "baseUrl", "base_url", "endpoint")
		if base != "" && key != "" {
			name := externalString(v, "name")
			if name == "" {
				name = label
			}
			s.add("CC Switch", name, base, key, externalKind(externalString(v, "format", "type", "vendor"), "openai-chat"), externalModels(v))
			return
		}
		for _, k := range slices.Sorted(maps.Keys(v)) {
			if k != "settingsConfig" {
				s.ccSwitch(v[k], k)
			}
		}
	}
}

func externalKind(value, fallback string) string {
	switch strings.ToLower(value) {
	case "anthropic", "claude", "claude-code", "messages":
		return "anthropic"
	case "openai-chat", "chat", "chat_completions", "openai", "openai-compatible":
		return "openai-chat"
	case "openai-responses", "responses", "codex":
		return "openai-responses"
	default:
		return fallback
	}
}

// codexProviderTable matches [model_providers.<id>] section headers.
var codexProviderTable = regexp.MustCompile(`^\[\s*model_providers\s*\.\s*("[^"\n]+"|'[^'\n]+'|[\w-]+)\s*\]$`)

func parseCodexTOML(data []byte) (defaultModel string, table map[string]map[string]string, order []string, err error) {
	table = map[string]map[string]string{}
	section := "" // "" = root, "model_providers:<id>", or "other"
	curID := ""
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(stripTOMLComment(rawLine))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") {
			if !strings.HasSuffix(line, "]") {
				return "", nil, nil, errors.New("unclosed table header")
			}
			if m := codexProviderTable.FindStringSubmatch(line); m != nil {
				id := strings.Trim(m[1], "\"'")
				section = "provider"
				curID = id
				if _, ok := table[id]; !ok {
					table[id] = map[string]string{}
					order = append(order, id)
				}
			} else {
				section = "other"
				curID = ""
			}
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key := strings.Trim(strings.TrimSpace(k), "\"'")
		val, ok := unquoteTOMLString(strings.TrimSpace(v))
		if !ok {
			continue
		}
		switch section {
		case "":
			if key == "model" {
				defaultModel = val
			}
		case "provider":
			table[curID][key] = val
		}
	}
	return defaultModel, table, order, nil
}

func stripTOMLComment(line string) string {
	var quote byte
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if quote != 0 {
			if quote == '"' && escaped {
				escaped = false
				continue
			}
			if quote == '"' && ch == '\\' {
				escaped = true
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '#' {
			return line[:i]
		}
	}
	return line
}

func unquoteTOMLString(s string) (string, bool) {
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1], true
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		u, err := strconv.Unquote(s)
		if err != nil {
			return "", false
		}
		return u, true
	}
	return "", false
}

func (s *externalScanner) codex() {
	const source = "Codex"
	data := s.read(source, ".codex/config.toml")
	var auth map[string]any
	s.readJSON(source, ".codex/auth.json", &auth)
	if data == nil {
		return
	}
	defaultModel, table, order, err := parseCodexTOML(data)
	if err != nil {
		s.notes = append(s.notes, "Codex: invalid TOML in .codex/config.toml")
		return
	}
	for _, id := range order {
		fields := table[id]
		get := func(field string) string { return fields[field] }
		base := get("base_url")
		key := get("api_key")
		if key == "" {
			key = get("experimental_bearer_token")
		}
		if env := get("env_key"); key == "" && env != "" {
			key = os.Getenv(env)
			if key == "" {
				key = externalString(auth, env)
			}
		}
		if key == "" {
			key = externalString(auth, "OPENAI_API_KEY")
		}
		name := get("name")
		if name == "" {
			name = id
		}
		model := get("model")
		if model == "" {
			model = defaultModel
		}
		s.add(source, name, base, key, externalKind(get("wire_api"), "openai-responses"), externalModels(map[string]any{"model": model}))
	}
}

func externalHost(host string) string {
	return strings.TrimSuffix(strings.ToLower(host), ".")
}

func externalAuthority(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	return net.JoinHostPort(externalHost(u.Hostname()), port)
}

func (s *externalScanner) add(source, name, base, key, kind string, models []string) {
	key = strings.TrimSpace(key)
	if key != "" {
		s.secrets[key] = struct{}{}
	}
	if base == "" || key == "" {
		s.notes = append(s.notes, source+": provider missing an endpoint or key")
		return
	}
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		s.notes = append(s.notes, source+": provider has an unsupported endpoint")
		return
	}
	host := externalHost(u.Hostname())
	ip, _ := netip.ParseAddr(host)
	loopback := host == "localhost" || strings.HasSuffix(host, ".localhost") || ip.Unmap().IsLoopback() || ip.IsUnspecified()
	for _, self := range s.self {
		if target, err := url.Parse(self); err == nil && target.Host != "" && externalAuthority(target) == externalAuthority(u) {
			loopback = true
		}
	}
	if loopback {
		s.notes = append(s.notes, source+": local gateway endpoint skipped")
		return
	}
	base = strings.TrimRight(u.String(), "/")
	if name == "" {
		name = host
	}
	// Hash identifying metadata and credentials together so a changed entry
	// requires a fresh preview before it can be selected.
	pc := config.Provider{Kind: kind, BaseURL: base, Keys: []string{key}, Models: models}
	identity, _ := json.Marshal([]any{source, name, pc})
	id := fmt.Sprintf("%x", sha256.Sum256(identity))
	if slices.ContainsFunc(s.items, func(item externalItem) bool { return item.preview.ID == id }) {
		return
	}
	pc.ID = "external-" + id[:16]
	preview := ExternalCandidate{ID: id, Source: source, Name: name, BaseURL: base, KeyHint: "…", Status: "new"}
	if len(key) > 8 {
		preview.KeyHint += key[len(key)-4:]
	}
	s.items = append(s.items, externalItem{preview, pc})
}

func (s *externalScanner) preview(item externalItem) ExternalCandidate {
	p := item.preview
	// Metadata is also untrusted. Never echo credentials repeated in a label
	// or embedded in a URL path by the source.
	decodedURL, _ := url.PathUnescape(p.BaseURL)
	for key := range s.secrets {
		if strings.Contains(p.Name, key) {
			p.Name = p.Source
		}
		if strings.Contains(p.BaseURL, key) || strings.Contains(decodedURL, key) {
			p.BaseURL = "…"
		}
		if strings.Contains(p.KeyHint, key) {
			p.KeyHint = "…"
		}
	}
	return p
}

func sameExternalEndpoint(a, b string) bool {
	u, err := url.Parse(a)
	v, otherErr := url.Parse(b)
	return err == nil && otherErr == nil && u.Host != "" && v.Host != "" &&
		u.Scheme == v.Scheme && externalAuthority(u) == externalAuthority(v) &&
		strings.TrimRight(strings.TrimSuffix(strings.TrimRight(u.Path, "/"), "/v1"), "/") ==
			strings.TrimRight(strings.TrimSuffix(strings.TrimRight(v.Path, "/"), "/v1"), "/")
}

func externalDuplicate(candidate config.Provider, existing []config.Provider) bool {
	for _, pc := range existing {
		if pc.ID == candidate.ID || slices.Contains(pc.Keys, candidate.Keys[0]) {
			return true
		}
		if sameExternalEndpoint(pc.BaseURL, candidate.BaseURL) {
			return true
		}
		for _, base := range pc.Endpoints {
			if sameExternalEndpoint(base, candidate.BaseURL) {
				return true
			}
		}
		if preset, ok := providers.PresetByID(pc.Preset); ok {
			if plan, ok := preset.PlanByID(pc.Plan); ok {
				for _, base := range []string{plan.Anthropic, plan.Responses, plan.Chat} {
					if sameExternalEndpoint(base, candidate.BaseURL) {
						return true
					}
				}
			}
		}
		if pc.Preset == "" && pc.BaseURL == "" && len(pc.Endpoints) == 0 {
			switch pc.Kind {
			case "anthropic":
				if sameExternalEndpoint("https://api.anthropic.com", candidate.BaseURL) {
					return true
				}
			case "openai-chat", "openai-responses":
				if sameExternalEndpoint("https://api.openai.com/v1", candidate.BaseURL) {
					return true
				}
			}
		}
	}
	return false
}

func (g *Gateway) externalSettings(path string) (map[string]json.RawMessage, []json.RawMessage, []config.Provider, error) {
	doc := map[string]json.RawMessage{}
	var raw []json.RawMessage
	existing := g.cfg.Providers
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			if err := json.Unmarshal(b, &doc); err != nil || doc == nil {
				return nil, nil, nil, errors.New("invalid gateway settings")
			}
			if field := doc["providers"]; field != nil {
				err = json.Unmarshal(field, &raw)
				if err != nil {
					return nil, nil, nil, err
				}
				existing = nil
				for _, entry := range raw {
					var pc config.Provider
					if err := json.Unmarshal(entry, &pc); err != nil {
						return nil, nil, nil, err
					}
					existing = append(existing, pc)
				}
				return doc, raw, existing, nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, nil, nil, err
		}
	}
	for _, pc := range existing {
		entry, _ := json.Marshal(pc)
		raw = append(raw, entry)
	}
	return doc, raw, existing, nil
}

func (g *Gateway) scanExternalRequest(r *http.Request) *externalScanner {
	home, err := os.UserHomeDir()
	if err != nil {
		return &externalScanner{notes: []string{"Tool configuration home is unavailable"}}
	}
	return scanExternal(home, "http://"+g.cfg.Listen, "http://"+r.Host, "https://"+r.Host)
}

func (g *Gateway) scanExternalConfigs(w http.ResponseWriter, r *http.Request) {
	s := g.scanExternalRequest(r)
	externalImportMu.Lock()
	defer externalImportMu.Unlock()
	_, _, existing, err := g.externalSettings(SettingsPath())
	if err != nil {
		http.Error(w, "Could not read gateway settings", http.StatusInternalServerError)
		return
	}
	result := ExternalScanResult{Candidates: []ExternalCandidate{}, Notes: s.notes}
	for _, item := range s.items {
		p := s.preview(item)
		if externalDuplicate(item.provider, existing) || g.provider(item.provider.ID) != nil {
			p.Status = "exists"
		}
		result.Candidates = append(result.Candidates, p)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(result)
}

// Protect source directories even when the gateway settings path was
// redirected through a symlink or configured to live beside a tool config.
func externalWritePath(path, home string) bool {
	path, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	resolved := externalRealPath(path)
	for _, dir := range []string{".claude", ".codex", ".cc-switch", ".config/cc-switch"} {
		root := filepath.Join(home, dir)
		for _, pair := range [][2]string{{path, root}, {resolved, externalRealPath(root)}} {
			rel, err := filepath.Rel(pair[1], pair[0])
			if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return false
			}
		}
	}
	return true
}

func externalRealPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(externalRealPath(parent), filepath.Base(path))
}

func (g *Gateway) applyExternalConfigs(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []string `json:"ids"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "Expected selected provider IDs", http.StatusBadRequest)
		return
	}
	s := g.scanExternalRequest(r)
	selected := make(map[string]config.Provider, len(s.items))
	for _, item := range s.items {
		selected[item.preview.ID] = item.provider
	}
	externalImportMu.Lock()
	defer externalImportMu.Unlock()
	path := SettingsPath()
	doc, raw, existing, err := g.externalSettings(path)
	if err != nil {
		http.Error(w, "Could not read gateway settings", http.StatusInternalServerError)
		return
	}
	added, skipped := []string{}, []string{}
	var built []*providers.KeyProvider
	g.pmu.Lock()
	defer g.pmu.Unlock()
	for _, id := range req.IDs {
		pc, ok := selected[id]
		if !ok || g.byID[pc.ID] != nil || externalDuplicate(pc, existing) {
			skipped = append(skipped, id)
			continue
		}
		p, err := providers.NewKeyProvider(pc)
		if err != nil {
			skipped = append(skipped, id)
			continue
		}
		entry, _ := json.Marshal(pc)
		raw = append(raw, entry)
		existing = append(existing, pc)
		built = append(built, p)
		added = append(added, id)
	}
	if len(built) > 0 {
		if path == "" || s.home == "" || !externalWritePath(path, s.home) {
			http.Error(w, "Gateway settings path unavailable for import", http.StatusInternalServerError)
			return
		}
		doc["providers"], _ = json.Marshal(raw)
		data, _ := json.MarshalIndent(doc, "", "  ")
		if err := writeExternalAtomic(path, append(data, '\n')); err != nil {
			http.Error(w, "Could not save gateway settings", http.StatusInternalServerError)
			return
		}
		g.providers = slices.Clip(g.providers)
		for _, p := range built {
			g.providers = append(g.providers, p)
			g.byID[p.ID()] = p
			g.keyed[p.ID()] = true
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string][]string{"added": added, "skipped": skipped})
}

func writeExternalAtomic(path string, data []byte) error {
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".paddock-import-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(0o600); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
