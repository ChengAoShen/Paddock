package client

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// The sample's catalog (CatalogSource, CatalogInstaller): the curated
// skills and MCP servers, in the shape catalog.json is to have. Installing puts the
// item in the sample's library after a short wait; nothing is fetched.
//
// Its entries are the curated catalog's (release/research/catalog,
// curated_*.json): verified descriptions, licences, risk notes and pinned
// commits.

//go:embed mock_catalog.json
var mockCatalogJSON []byte

var (
	_ CatalogSource    = (*Mock)(nil)
	_ CatalogInstaller = (*Mock)(nil)
)

// mockCatalog is the sample catalog's state, per Mock.
type mockCatalog struct {
	installed map[string]string // item id → commit installed
	// Offline serves the copy kept from two days ago, as when the Hub
	// cannot reach the catalog; Wait holds the read back (the page's
	// loading state); Fail fails it with no copy kept.
	offline, fail bool
	wait          time.Duration
	install       time.Duration
}

// mockCatMu guards every Mock's cat.
var mockCatMu sync.Mutex

func (m *Mock) catalogState() *mockCatalog {
	mockCatMu.Lock()
	defer mockCatMu.Unlock()
	s := m.cat
	if s == nil {
		// The sample has the GitHub server installed (its library's
		// "github") and Humanizer at an older commit.
		s = &mockCatalog{installed: map[string]string{
			"mcp:github/github-mcp-server": "installed",
			"skill:blader/humanizer":       "5d1e0c94b7a3f2e8c6d4a1b9e7f3c2d1a0b8e6f4",
		}, install: 1200 * time.Millisecond}
		m.cat = s
	}
	return s
}

// SetCatalogState sets how the sample's catalog answers: offline (the
// copy kept), failing (no catalog at all), a wait before it answers and
// how long an install takes. For the pages' tests and pictures.
func (m *Mock) SetCatalogState(offline, fail bool, wait, install time.Duration) {
	s := m.catalogState()
	mockCatMu.Lock()
	s.offline, s.fail, s.wait, s.install = offline, fail, wait, install
	mockCatMu.Unlock()
}

func (m *Mock) Catalog(ctx context.Context) (*Catalog, error) {
	s := m.catalogState()
	mockCatMu.Lock()
	wait, offline, fail := s.wait, s.offline, s.fail
	installed := make(map[string]string, len(s.installed))
	for k, v := range s.installed {
		installed[k] = v
	}
	mockCatMu.Unlock()
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if fail {
		return nil, errors.New("the catalog could not be fetched and no copy is kept")
	}
	var c Catalog
	if err := json.Unmarshal(mockCatalogJSON, &c); err != nil {
		return nil, err
	}
	c.Fetched = time.Now().Add(-20 * time.Minute)
	if offline {
		c.Offline = true
		c.Fetched = time.Now().Add(-50 * time.Hour)
	}
	for i := range c.Items {
		c.Items[i].Installed = installed[c.Items[i].ID]
	}
	return &c, nil
}

func (m *Mock) catalogItem(id string) (CatalogItem, bool) {
	var c Catalog
	if json.Unmarshal(mockCatalogJSON, &c) != nil {
		return CatalogItem{}, false
	}
	i := slices.IndexFunc(c.Items, func(it CatalogItem) bool { return it.ID == id })
	if i < 0 {
		return CatalogItem{}, false
	}
	return c.Items[i], true
}

// mockExtPlaces are the sample programs' skills folders and MCP configs.
var mockExtPlaces = map[string][2]string{
	"claude": {"~/.claude/skills", "~/.claude.json"}, "codex": {"~/.codex/skills", "~/.codex/config.toml"},
	"opencode": {"~/.config/opencode/skills", "~/.config/opencode/opencode.json"}, "kimi": {"~/.kimi/skills", "~/.kimi/mcp.json"},
	"copilot": {"~/.copilot/skills", "~/.copilot/mcp-config.json"}, "goose": {"~/.agents/skills", "~/.config/goose/config.yaml"},
	"pi": {"~/.pi/agent/skills", "~/.pi/agent/mcp.json"}, "codewhale": {"~/.codewhale/skills", ""},
}

func (m *Mock) PlanCatalog(ctx context.Context, id string) (*CatalogPlan, error) {
	it, ok := m.catalogItem(id)
	if !ok {
		return nil, fmt.Errorf("no %q in the catalog", id)
	}
	m.mu.Lock()
	ws := m.st.ws
	m.mu.Unlock()
	p := &CatalogPlan{Keep: "~/.paddock/library/skills/" + it.Name}
	if it.Kind == "mcp" {
		p.Keep = "~/.paddock/library/mcp.json"
	}
	for _, pr := range it.Reach(&ws) {
		pl := mockExtPlaces[pr.ID]
		path := pl[0] + "/" + it.Name
		if it.Kind == "mcp" {
			path = pl[1]
		}
		if path == "" || strings.HasPrefix(path, "/") {
			path = "~/." + pr.ID + "/" + it.Kind
		}
		p.Links = append(p.Links, CatalogLink{Program: pr.ID, Path: path})
	}
	return p, nil
}

func (m *Mock) InstallCatalog(ctx context.Context, id string, o CatalogInstallOptions) error {
	it, ok := m.catalogItem(id)
	if !ok {
		return fmt.Errorf("no %q in the catalog", id)
	}
	for _, s := range it.Secrets {
		if !s.Optional && strings.TrimSpace(o.Secrets[s.Name]) == "" {
			return fmt.Errorf("%s is needed", s.Name)
		}
	}
	s := m.catalogState()
	mockCatMu.Lock()
	d := s.install
	mockCatMu.Unlock()
	select {
	case <-time.After(d):
	case <-ctx.Done():
		return ctx.Err()
	}
	m.mu.Lock()
	ws := m.st.ws
	targets := []string{}
	for _, p := range it.Reach(&ws) {
		targets = append(targets, p.ID)
	}
	names := []string{it.Name}
	if len(it.Skills) > 0 {
		names = nil
		for _, s := range it.Skills {
			names = append(names, s.Name)
		}
		if len(o.Skills) > 0 {
			names = o.Skills
		}
	}
	for _, n := range names {
		desc := it.Summary.In(Lang())
		if n != it.Name {
			desc = it.Name
		}
		li := LibraryItem{ID: "l-" + it.Kind + "-" + n, Kind: it.Kind, Name: n, Description: desc, Targets: targets, Updated: time.Now().UTC()}
		if i := slices.IndexFunc(m.st.ws.Library, func(x LibraryItem) bool { return x.Kind == it.Kind && x.Name == n }); i >= 0 {
			m.st.ws.Library[i] = li
		} else {
			m.st.ws.Library = append(m.st.ws.Library, li)
		}
	}
	m.mu.Unlock()
	commit := it.Install.Commit
	if commit == "" {
		commit = "installed"
	}
	mockCatMu.Lock()
	s.installed[id] = commit
	mockCatMu.Unlock()
	m.mu.Lock()
	m.notify(Change{Kind: "workspace"})
	m.mu.Unlock()
	return nil
}

func (m *Mock) RemoveCatalog(ctx context.Context, id string) error {
	it, ok := m.catalogItem(id)
	if !ok {
		return fmt.Errorf("no %q in the catalog", id)
	}
	s := m.catalogState()
	mockCatMu.Lock()
	delete(s.installed, id)
	mockCatMu.Unlock()
	m.mu.Lock()
	m.st.ws.Library = slices.DeleteFunc(m.st.ws.Library, func(x LibraryItem) bool {
		return x.Kind == it.Kind && (x.Name == it.Name || slices.ContainsFunc(it.Skills, func(s CatalogSkill) bool { return s.Name == x.Name }))
	})
	m.notify(Change{Kind: "workspace"})
	m.mu.Unlock()
	return nil
}

func init() {
	mockZh["Rewrites text so it no longer sounds machine-written."] = "改写文本，去掉“AI 腔”。"
}
