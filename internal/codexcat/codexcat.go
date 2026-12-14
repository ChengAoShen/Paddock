// Package codexcat tells Codex what the models of Paddock's pool are: a
// model catalog in the shape of Codex's own models.json, which a pool
// session of Codex is started with (the model_catalog_json config key).
// Without it Codex knows nothing of group/auto or claude/claude-opus-5-5:
// it runs them on fallback metadata (a 272K window it compacts against,
// no reasoning efforts) and says so in a warning every turn.
//
// A model Codex has an entry of its own for, matched as Codex matches a
// model (Match), keeps that entry. Any other model gets the instructions
// Codex itself sends a model it does not know (Prompt), the context window
// Paddock knows for it (the gateway's list) or Unknown, and the reasoning
// efforts the gateway says it takes. A group gets the smallest window of
// the models it can route to now, and efforts only when every one of them
// takes efforts.
//
// The idea and the entry's shape come from Magpie's codexcat package; the
// entries are much smaller here: only what Codex requires of an entry and
// what changes its behaviour.
package codexcat

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"paddock/internal/modelinfo"
	"paddock/internal/proc"
)

// Prompt is the instructions codex-cli 0.172.0 sends a model its catalog
// does not list, word for word as it sent them (captured from its request
// to a fake upstream). Codex refuses a whole catalog when one entry has no
// instructions, so a model Codex has no entry for carries these: what
// Codex would have sent it anyway.
//
// Copyright OpenAI, from openai/codex (models-manager prompt.md), licensed
// under the Apache License, Version 2.0:
// https://github.com/openai/codex/blob/main/LICENSE
//
//go:embed codex_prompt.md
var Prompt string

// Unknown is the context window given a model Paddock knows no window for
// (modelinfo's).
const Unknown = modelinfo.Unknown

// Model is one model or group as the gateway lists it (/v1/models), with
// what Paddock knows of it.
type Model = modelinfo.Listed

// Own is Codex's own catalog: its entries by slug.
type Own map[string]map[string]any

// ReadOwn is the catalog the Codex at bin uses for its own models: the list
// its ChatGPT sign-in last fetched (models_cache.json in home), else the
// one built into the binary (`codex debug models --bundled`). Empty when
// neither can be read.
func ReadOwn(bin, home string) Own {
	if b, err := os.ReadFile(filepath.Join(home, "models_cache.json")); err == nil {
		if own := parse(b); len(own) > 0 {
			return own
		}
	}
	if bin == "" {
		bin = "codex"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, bin, "debug", "models", "--bundled"))
	cmd.Env = append(os.Environ(), "CODEX_HOME="+home)
	b, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parse(b)
}

func parse(b []byte) Own {
	var c struct {
		Models []map[string]any `json:"models"`
	}
	if json.Unmarshal(b, &c) != nil {
		return nil
	}
	own := Own{}
	for _, e := range c.Models {
		if s, _ := e["slug"].(string); s != "" {
			own[s] = e
		}
	}
	return own
}

// Match is the slug of own's entry Codex takes for model id: the longest
// slug that id, or id after its first "/", starts with (codex-cli 0.172.0
// takes gpt-5.5's entry for copilot/gpt-5.5 and gpt-5.5-x, none for
// a/b/gpt-5.5). "" when none.
func (own Own) Match(id string) string {
	best := ""
	try := []string{id}
	if _, rest, ok := strings.Cut(id, "/"); ok {
		try = append(try, rest)
	}
	for _, t := range try {
		for s := range own {
			if strings.HasPrefix(t, s) && len(s) > len(best) {
				best = s
			}
		}
	}
	return best
}

// Slug is the name a pool session of Codex runs model ref under: a model
// of the codex provider as Codex's own (codex/gpt-6-luna is gpt-6-luna, as
// agentcfg launches it), anything else as the ref.
func Slug(ref string) string {
	if s, ok := strings.CutPrefix(ref, "codex/"); ok && s != "" {
		return s
	}
	return ref
}

// facts are a model's window and efforts as the catalog gives them.
func facts(m Model, own Own) (window int, efforts []string) {
	if s := own.Match(Slug(m.ID)); s != "" {
		window, _ = num(own[s]["context_window"])
		efforts = levels(own[s])
		if m.Window > 0 {
			window = m.Window
		}
		return window, efforts
	}
	return m.Window, m.Efforts
}

// Catalog is the whole catalog of the pool's models and groups (as the
// gateway lists them), in Codex's models.json shape.
func Catalog(models []Model, own Own) []byte {
	byID := map[string]Model{}
	for _, m := range models {
		byID[m.ID] = m
	}
	// groups first, as the app lists them, then the models
	ordered := slices.Clone(models)
	slices.SortStableFunc(ordered, func(a, b Model) int {
		return boolInt(!isGroup(a.ID)) - boolInt(!isGroup(b.ID))
	})
	var entries []map[string]any
	seen := map[string]bool{}
	for _, m := range ordered {
		slug := Slug(m.ID)
		if seen[slug] {
			continue
		}
		seen[slug] = true
		var e map[string]any
		if isGroup(m.ID) {
			window, efforts := group(m, byID, own)
			e = generic(slug, fmt.Sprintf("Paddock group of %d models", len(m.Members)), window, efforts)
		} else if s := own.Match(slug); s != "" {
			e = official(slug, s, m, own)
		} else {
			e = generic(slug, "via Paddock", or(m.Window, Unknown), m.Efforts)
		}
		e["priority"] = len(entries) + 1
		entries = append(entries, e)
	}
	b, _ := json.MarshalIndent(map[string]any{"models": entries}, "", " ")
	return b
}

// group is a group's window and efforts by modelinfo's rule for a group
// (modelinfo.Group), its members' facts as this catalog gives them (Codex's
// own entry for a model it has one for); Unknown for a group of none.
func group(g Model, byID map[string]Model, own Own) (int, []string) {
	var ms []modelinfo.Info
	for _, ref := range g.Members {
		m, ok := byID[ref]
		if !ok {
			m = Model{ID: ref}
		}
		w, es := facts(m, own)
		ms = append(ms, modelinfo.Info{Window: w, Efforts: es})
	}
	in := modelinfo.Group(ms)
	return in.WindowOr(), in.Efforts
}

// official is Codex's own entry s for the model slug runs, under slug, with
// the window the gateway knows when it knows one.
func official(slug, s string, m Model, own Own) map[string]any {
	e := make(map[string]any, len(own[s]))
	for k, v := range own[s] {
		e[k] = v
	}
	if slug != s {
		e["slug"], e["display_name"] = slug, slug
	}
	if m.Window > 0 {
		e["context_window"] = m.Window
	}
	return e
}

// generic is the entry of a model Codex has none for: the fields Codex
// requires of an entry (codex-cli 0.172.0 refuses a catalog without
// display_name, base_instructions, supported_reasoning_levels, shell_type,
// visibility, supported_in_api, priority, support_verbosity,
// truncation_policy or experimental_supported_tools), and those that
// change what it does, as its fallback for an unknown model has them: no
// apply_patch tool, so the request carries the same tools as before.
func generic(slug, desc string, window int, efforts []string) map[string]any {
	ls := []map[string]string{}
	for _, e := range efforts {
		ls = append(ls, map[string]string{"effort": e, "description": ""})
	}
	var def any
	if len(efforts) > 0 {
		def = efforts[0]
		if slices.Contains(efforts, "medium") {
			def = "medium"
		}
	}
	return map[string]any{
		"slug": slug, "display_name": slug, "description": desc,
		"base_instructions":          Prompt,
		"supported_reasoning_levels": ls, "default_reasoning_level": def,
		"supports_reasoning_summaries": len(efforts) > 0,
		"shell_type":                   "unified_exec", "visibility": "list", "supported_in_api": true,
		"support_verbosity": false, "default_verbosity": nil,
		"truncation_policy":            map[string]any{"mode": "tokens", "limit": 10000},
		"experimental_supported_tools": []string{}, "input_modalities": []string{"text", "image"},
		"supports_parallel_tool_calls": true,
		// Without the search, Codex puts every MCP tool's schema in
		// every request (120-190K tokens before the first word); with
		// it they are named in tool_search's description and handed
		// over when searched for. The gateway serves the search to any
		// model as a function (translate/toolsearch.go; magpie's
		// codexcat.go, #258).
		"supports_search_tool": true,
		// the whole window, of which Codex counts 95% as the
		// conversation's room, as every entry of its own catalog says
		"context_window": window, "effective_context_window_percent": 95,
	}
}

// levels are the efforts of an entry of Codex's own.
func levels(e map[string]any) []string {
	var out []string
	ls, _ := e["supported_reasoning_levels"].([]any)
	for _, l := range ls {
		if m, ok := l.(map[string]any); ok {
			if s, _ := m["effort"].(string); s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func num(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	}
	return 0, false
}

func isGroup(id string) bool { return strings.HasPrefix(id, "group/") }

func or(a, b int) int {
	if a > 0 {
		return a
	}
	return b
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Newest is the slug of own's newest listed model of family ("sol": the
// slugs ending in "-sol"), Codex's own order deciding (its priority: the
// smallest first); "" when own lists none.
func (own Own) Newest(family string) string {
	best, bestPri := "", 0
	for s, e := range own {
		if !strings.HasSuffix(s, "-"+family) {
			continue
		}
		if v, _ := e["visibility"].(string); v != "" && v != "list" {
			continue
		}
		p, ok := num(e["priority"])
		if !ok {
			p = 1 << 30
		}
		if best == "" || p < bestPri || p == bestPri && s > best {
			best, bestPri = s, p
		}
	}
	return best
}
