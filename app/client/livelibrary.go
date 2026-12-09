package client

import (
	"context"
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
		Source *struct {
			When time.Time `json:"imported"`
		} `json:"source"`
		Agents []string      `json:"agents"`
		Missed []LibraryMiss `json:"missed"`
	} `json:"mcp"`
	Skills []struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		Source      *struct {
			When time.Time `json:"imported"`
		} `json:"source"`
		Agents []string      `json:"agents"`
		Missed []LibraryMiss `json:"missed"`
	} `json:"skills"`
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
		it := LibraryItem{ID: "mcp-" + m.Name, Kind: "mcp", Name: m.Name, Description: strings.TrimSpace(desc), Targets: nonNil(m.Agents), Missed: m.Missed}
		if m.Source != nil {
			it.Updated = m.Source.When
		}
		out = append(out, it)
	}
	for _, s := range w.Skills {
		it := LibraryItem{ID: "skill-" + s.Name, Kind: "skill", Name: s.Name, Description: s.Description, Targets: nonNil(s.Agents), Missed: s.Missed}
		if s.Source != nil {
			it.Updated = s.Source.When
		}
		out = append(out, it)
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
