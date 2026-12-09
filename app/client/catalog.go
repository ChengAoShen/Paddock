package client

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// The Extensions page's catalog: skills and MCP servers recommended by
// category, chosen by GitHub stars with a person's pass, kept as one file
// (catalog.json) on the project's own domain and refreshed there; the Hub
// fetches and caches it. Nothing is built in: a source without a catalog
// shows only what is installed.
//
// The shape is the one proposed in release/research/catalog/README.md §9.
// Only the sample (Mock) serves one today; installing from it is the
// mock's (CatalogInstaller).

// CatalogSource is a source that serves the catalog.
type CatalogSource interface {
	// Catalog is the catalog as the Hub has it, with what is installed
	// from it here (CatalogItem.Installed).
	Catalog(ctx context.Context) (*Catalog, error)
}

// CatalogInstaller installs from the catalog: an item at its pinned
// commit, with the secrets it asks for (by name), into the library, from
// which the Hub gives it to every program that takes it.
type CatalogInstaller interface {
	// PlanCatalog says what installing id would do here, writing nothing.
	PlanCatalog(ctx context.Context, id string) (*CatalogPlan, error)
	InstallCatalog(ctx context.Context, id string, secrets map[string]string) error
	RemoveCatalog(ctx context.Context, id string) error
}

// CatalogPlan is what installing an item does: where the library keeps
// it and where each program gets it (a skill's folder linked into the
// program's skills folder, a server written into its MCP config).
type CatalogPlan struct {
	Keep  string        `json:"keep"`
	Links []CatalogLink `json:"links"`
}

// CatalogLink is one program's copy of an installed item.
type CatalogLink struct {
	Program string `json:"program"`
	Path    string `json:"path"`
}

// Catalog is catalog.json.
type Catalog struct {
	Schema     int               `json:"schema"`
	Generated  time.Time         `json:"generated"`
	Categories []CatalogCategory `json:"categories"`
	Items      []CatalogItem     `json:"items"`
	// Offline: the Hub could not fetch the catalog and this is the copy it
	// kept, fetched at Fetched.
	Offline bool      `json:"offline,omitempty"`
	Fetched time.Time `json:"fetched,omitzero"`
}

// CatalogCategory is a row of the page, in the catalog's order.
type CatalogCategory struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // skill | mcp
	Title Words  `json:"title"`
}

// Words is a text in English and Chinese.
type Words struct {
	En string `json:"en"`
	Zh string `json:"zh"`
}

// UnmarshalJSON reads {"en", "zh"}, or one string for both (a package
// name, a URL).
func (w *Words) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		w.En, w.Zh = s, s
		return nil
	}
	type plain Words
	return json.Unmarshal(b, (*plain)(w))
}

// In is the text in a language ("zh" or anything else for English).
func (w Words) In(lang string) string {
	if lang == "zh" && w.Zh != "" {
		return w.Zh
	}
	return w.En
}

// CatalogItem is one skill (or a collection of them) or one MCP server.
type CatalogItem struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // skill | mcp
	Name     string `json:"name"`
	Summary  Words  `json:"summary"`
	Category string `json:"category"`
	// Repo is owner/name on GitHub ("" for a hosted server with no public
	// repository); URL the page it opens.
	Repo  string `json:"repo"`
	URL   string `json:"url"`
	Stars int    `json:"stars,omitempty"`
	// Pushed is the repository's last push, YYYY-MM-DD.
	Pushed string `json:"pushed,omitempty"`
	// License is an SPDX id, "other" for terms of its own, "" for none.
	License      string   `json:"license"`
	CommercialOK *bool    `json:"commercial_ok,omitempty"`
	Official     bool     `json:"official"`
	Vendor       string   `json:"vendor,omitempty"`
	Verified     bool     `json:"verified"`
	Flags        []string `json:"flags,omitempty"`
	// Contains is how many skills a collection installs.
	Contains int            `json:"contains,omitempty"`
	Install  CatalogInstall `json:"install"`
	// Auth is a remote server's sign-in: oauth, header (a key) or none.
	Auth    string          `json:"auth,omitempty"`
	Needs   []Words         `json:"needs,omitempty"`
	Secrets []CatalogSecret `json:"secrets,omitempty"`
	// Supports narrows the programs it is for (Paddock's program ids);
	// empty is every program that takes skills (or MCP servers).
	Supports []string `json:"supports,omitempty"`
	// Files are a skill's files and sizes; SkillMD its SKILL.md, shown
	// before it is installed.
	Files   []CatalogFile `json:"files,omitempty"`
	SkillMD string        `json:"skill_md,omitempty"`

	// Installed is the commit installed here ("installed" when it has
	// none), "" when it is not; filled by the source.
	Installed string `json:"installed,omitempty"`
}

// CatalogInstall is where an item comes from: a skill's git repository,
// commit and folder; an MCP server's command or URL.
type CatalogInstall struct {
	Git       string   `json:"git,omitempty"`
	Commit    string   `json:"commit,omitempty"`
	Subpath   string   `json:"subpath,omitempty"`
	Transport string   `json:"transport,omitempty"` // stdio | http
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	URL       string   `json:"url,omitempty"`
}

// CatalogSecret is a value an item asks for before it runs.
type CatalogSecret struct {
	Name     string `json:"name"`
	Hint     Words  `json:"hint,omitzero"`
	Optional bool   `json:"optional,omitempty"`
}

// CatalogFile is a file a skill installs.
type CatalogFile struct {
	Path  string
	Bytes int64
}

// UnmarshalJSON reads a file as catalog.json writes it: [path, bytes].
func (f *CatalogFile) UnmarshalJSON(b []byte) error {
	var v []any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if len(v) > 0 {
		f.Path, _ = v[0].(string)
	}
	if len(v) > 1 {
		n, _ := v[1].(float64)
		f.Bytes = int64(n)
	}
	return nil
}

// Command is an MCP server's command line, or its URL.
func (it CatalogItem) Command() string {
	if it.Install.URL != "" {
		return it.Install.URL
	}
	return strings.TrimSpace(it.Install.Command + " " + strings.Join(it.Install.Args, " "))
}

// Update says an installed item has a newer pinned commit in the catalog.
func (it CatalogItem) Update() bool {
	return it.Installed != "" && it.Install.Commit != "" && it.Installed != "installed" && it.Installed != it.Install.Commit
}

// NonCommercial says its licence forbids commercial use.
func (it CatalogItem) NonCommercial() bool {
	return (it.CommercialOK != nil && !*it.CommercialOK) || slices.Contains(it.Flags, "nc-license")
}

// Reach is the programs here an item would reach: installed, taking
// skills (or MCP servers) by their capability records, and among the
// item's Supports when it names any.
func (it CatalogItem) Reach(w *Workspace) []Program {
	if w == nil {
		return nil
	}
	var out []Program
	for _, p := range w.Programs {
		if !p.Installed || p.Can == nil || slices.ContainsFunc(out, func(o Program) bool { return o.ID == p.ID }) {
			continue
		}
		takes := p.Can.Skills
		if it.Kind == "mcp" {
			takes = p.Can.LibraryMCP && !p.NoMCP
		}
		if takes && (len(it.Supports) == 0 || slices.Contains(it.Supports, p.ID)) {
			out = append(out, p)
		}
	}
	return out
}
