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

// The sample's catalog (CatalogSource, CatalogInstaller): the published
// catalog itself (sample_catalog.json, written by site/tools/catalog with
// site/catalog/v1.json). Installing puts the item in the sample's library
// after a short wait; nothing is fetched, and the SKILL.md shown is put
// together from the catalog's own words.

//go:embed sample_catalog.json
var sampleCatalogJSON []byte

var (
	_ CatalogSource    = (*Mock)(nil)
	_ CatalogInstaller = (*Mock)(nil)
)

// mockCatalog is the sample catalog's state, per Mock.
type mockCatalog struct {
	installed map[string]string   // item id → commit installed
	skills    map[string][]string // of a collection, the skills installed
	// Offline serves the copy kept from two days ago, as when the Hub
	// cannot reach the catalog; Wait holds the read back (the page's
	// loading state); Fail fails it with no copy kept; Old answers as a
	// Hub without a catalog; InstallErr fails installs with that code.
	offline, fail, old bool
	wait, install      time.Duration
	installErr         string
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

// SetCatalogTrouble makes the sample answer as a Hub without a catalog
// (old), or fail every install with code (offline, repo-gone…).
func (m *Mock) SetCatalogTrouble(old bool, code string) {
	s := m.catalogState()
	mockCatMu.Lock()
	s.old, s.installErr = old, code
	mockCatMu.Unlock()
}

func sampleCatalog() (*Catalog, error) {
	var c Catalog
	if err := json.Unmarshal(sampleCatalogJSON, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func (m *Mock) Catalog(ctx context.Context) (*Catalog, error) {
	s := m.catalogState()
	mockCatMu.Lock()
	wait, offline, fail, old := s.wait, s.offline, s.fail, s.old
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
	switch {
	case old:
		return nil, ErrHubTooOld
	case fail:
		return nil, &CatalogError{Code: "no-catalog", Msg: "the catalog could not be fetched and no copy is kept"}
	}
	c, err := sampleCatalog()
	if err != nil {
		return nil, err
	}
	c.Fetched = time.Now().Add(-20 * time.Minute)
	if offline {
		c.Offline = true
		c.Fetched = time.Now().Add(-50 * time.Hour)
	}
	mockCatMu.Lock()
	for i := range c.Items {
		it := &c.Items[i]
		it.Installed = installed[it.ID]
		it.InstalledSkills = slices.Clone(s.skills[it.ID])
	}
	mockCatMu.Unlock()
	return c, nil
}

func (m *Mock) catalogItem(id string) (CatalogItem, bool) {
	c, err := sampleCatalog()
	if err != nil {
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

func (m *Mock) PlanCatalog(ctx context.Context, id string, skills []string) (*CatalogPlan, error) {
	it, ok := m.catalogItem(id)
	if !ok {
		return nil, fmt.Errorf("no %q in the catalog", id)
	}
	m.mu.Lock()
	ws := m.st.ws
	m.mu.Unlock()
	p := &CatalogPlan{Keep: "~/.paddock/library/skills/" + it.Name}
	switch {
	case it.Kind == "mcp":
		p.Keep = "~/.paddock/library/mcp.json"
	case len(it.Skills) > 0:
		p.Keep = "~/.paddock/library/skills/"
	}
	for _, pr := range it.Reach(&ws) {
		pl := mockExtPlaces[pr.ID]
		path := pl[0] + "/" + it.Name
		if len(it.Skills) > 0 {
			path = pl[0] + "/"
		}
		if it.Kind == "mcp" {
			path = pl[1]
		}
		if path == "" || strings.HasPrefix(path, "/") {
			path = "~/." + pr.ID + "/" + it.Kind
		}
		p.Links = append(p.Links, CatalogLink{Program: pr.ID, Path: path})
	}
	cs := m.catalogState()
	mockCatMu.Lock()
	inst := cs.installed[id]
	mockCatMu.Unlock()
	if it.Kind == "skill" && inst != "" && inst != it.Install.Commit {
		p.Changes = []SkillChange{{Skill: it.Name, Changed: []string{"SKILL.md"}, Added: []string{"references/patterns.md"}}}
	}
	return p, nil
}

// SkillMD is the skill's SKILL.md as the sample has it: its front
// matter and when it is used, from the catalog's words.
func (m *Mock) SkillMD(ctx context.Context, id, skill string) (string, error) {
	it, ok := m.catalogItem(id)
	if !ok {
		return "", fmt.Errorf("no %q in the catalog", id)
	}
	name, desc, when := it.Name, it.Summary.En, it.When.En
	for _, s := range it.Skills {
		if s.Name == skill || skill == "" && name == it.Name {
			name, desc, when = s.Name, s.Summary.En, ""
			break
		}
	}
	text := fmt.Sprintf("---\nname: %s\ndescription: %s\n---\n\n# %s\n", name, desc, name)
	if when != "" {
		text += "\n## When to use\n\n" + when + "\n"
	}
	return text, nil
}

func (m *Mock) InstallCatalog(ctx context.Context, id string, o CatalogInstallOptions) error {
	it, ok := m.catalogItem(id)
	if !ok {
		return fmt.Errorf("no %q in the catalog", id)
	}
	if it.Manual() {
		return &CatalogError{Code: "manual", Msg: it.Name + " is set up by hand"}
	}
	for _, s := range append(slices.Clone(it.Secrets), it.Params...) {
		v := o.Secrets[s.Name]
		if slices.ContainsFunc(it.Params, func(p CatalogSecret) bool { return p.Name == s.Name }) {
			v = o.Params[s.Name]
		}
		if !s.Optional && strings.TrimSpace(v) == "" {
			return &CatalogError{Code: "missing", Msg: s.Name + " is needed"}
		}
	}
	s := m.catalogState()
	mockCatMu.Lock()
	d, code := s.install, s.installErr
	mockCatMu.Unlock()
	select {
	case <-time.After(d):
	case <-ctx.Done():
		return ctx.Err()
	}
	if code != "" {
		return &CatalogError{Code: code, Msg: "the sample fails installs with " + code}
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
		li := LibraryItem{ID: "l-" + it.Kind + "-" + n, Kind: it.Kind, Name: n, Description: desc, Targets: targets, Updated: time.Now().UTC(),
			From: &LibrarySource{Catalog: it.ID, Repo: it.Repo, Commit: it.Install.Commit, License: it.LicenseNote.In(Lang()), Risk: it.Risk.In(Lang())}}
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
	if len(it.Skills) > 0 {
		if s.skills == nil {
			s.skills = map[string][]string{}
		}
		s.skills[id] = names
	}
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
	_, had := s.installed[id]
	delete(s.installed, id)
	delete(s.skills, id)
	mockCatMu.Unlock()
	if !had {
		return errors.New("nothing is installed from " + id)
	}
	m.mu.Lock()
	m.st.ws.Library = slices.DeleteFunc(m.st.ws.Library, func(x LibraryItem) bool {
		return x.Kind == it.Kind && (x.Name == it.Name || x.Name == it.Install.Name || slices.ContainsFunc(it.Skills, func(s CatalogSkill) bool { return s.Name == x.Name }))
	})
	m.notify(Change{Kind: "workspace"})
	m.mu.Unlock()
	return nil
}
