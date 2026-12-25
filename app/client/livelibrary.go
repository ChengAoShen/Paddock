package client

import (
	"context"
	"net/url"
	"strings"
	"time"
)

// wireListing is agentd's GET /v1/library (internal/library Listing).
type wireListing struct {
	Instructions   int      `json:"instructions"`
	InstructionsIn []string `json:"instructions_in"`
	MCP            []struct {
		Name   string `json:"name"`
		Runs   string `json:"runs"`
		Server struct {
			URL string `json:"url"`
		} `json:"server"`
		Source *wireProv     `json:"source"`
		Agents []string      `json:"agents"`
		Missed []LibraryMiss `json:"missed"`
		Needs  []string      `json:"needs_key"`
	} `json:"mcp"`
	Skills []struct {
		Name        string        `json:"name"`
		Description string        `json:"description"`
		Source      *wireProv     `json:"source"`
		Agents      []string      `json:"agents"`
		Missed      []LibraryMiss `json:"missed"`
	} `json:"skills"`
}

// wireProv is where a library item came from (internal/library
// Provenance).
type wireProv struct {
	Kind    string    `json:"kind"`
	Source  string    `json:"source"`
	Commit  string    `json:"commit"`
	Catalog string    `json:"catalog"`
	License string    `json:"license"`
	Risk    string    `json:"risk"`
	When    time.Time `json:"imported"`
}

// from is the catalog entry it was installed from, nil for none.
func (p *wireProv) from() *LibrarySource {
	if p == nil || p.Catalog == "" {
		return nil
	}
	s := &LibrarySource{Catalog: p.Catalog, Commit: p.Commit, License: p.License, Risk: p.Risk}
	if !strings.Contains(p.Source, "://") {
		s.Repo = p.Source
	}
	return s
}

// Library is the Hub's library as the Library page lists it: each item
// with the programs the last sync gave it to. Nil when agentd has none
// (an older one, or an error).
func (a *Agentd) Library(ctx context.Context) []LibraryItem {
	var w wireListing
	if err := a.do(ctx, "GET", "/v1/library", nil, &w); err != nil {
		return nil
	}
	out := []LibraryItem{}
	if w.Instructions > 0 {
		out = append(out, LibraryItem{ID: "instructions", Kind: "instructions", Name: "AGENTS.md", Targets: nonNil(w.InstructionsIn)})
	}
	for _, m := range w.MCP {
		desc := m.Runs
		if m.Server.URL != "" {
			desc = m.Server.URL
		}
		it := LibraryItem{ID: "mcp-" + m.Name, Kind: "mcp", Name: m.Name, Description: strings.TrimSpace(desc), Targets: nonNil(m.Agents), Missed: m.Missed, NeedsKey: m.Needs}
		if m.Source != nil {
			it.Updated, it.From = m.Source.When, m.Source.from()
		}
		out = append(out, it)
	}
	for _, s := range w.Skills {
		it := LibraryItem{ID: "skill-" + s.Name, Kind: "skill", Name: s.Name, Description: s.Description, Targets: nonNil(s.Agents), Missed: s.Missed}
		if s.Source != nil {
			it.Updated, it.From = s.Source.When, s.Source.from()
		}
		out = append(out, it)
	}
	return out
}

// SwitchServer turns a server on or off for one program. A Hub from before
// the switches is ErrOldHub: it answers the mux's own 404.
func (l *Live) SwitchServer(ctx context.Context, name, program string, on bool) error {
	err := oldHub(l.agentd.do(ctx, "POST", "/v1/library/mcp/"+url.PathEscape(name)+"/switch", map[string]any{"agent": program, "on": on}, nil))
	l.wake() // the library changed, or the switch goes back
	return err
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
