package library

// The Extensions catalog: skills and MCP servers recommended by category,
// published as one JSON file on the project's own site
// (https://paddock.ing/catalog/v1.json, made by site/tools/catalog from the
// curated research data). The Hub fetches it, keeps the copy under its data
// folder with the ETag, asks again at most once a day (and when asked to),
// and serves it to the apps (GET /v1/catalog) with what is installed from
// it here. Offline it serves the copy it kept, with its date.
//
// Paddock links and does not redistribute: a skill is downloaded from its
// own repository at the catalog's pinned commit (catalogfetch.go), an MCP
// server is written with the catalog's pinned command or hosted URL
// (cataloginstall.go). Nothing the catalog names is ever run at install.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/agentcfg/edit"
	"paddock/internal/netproxy"
)

// CatalogSchema is the catalog format this Hub reads.
const CatalogSchema = 1

// DefaultCatalogURL is where the catalog is published.
const DefaultCatalogURL = "https://paddock.ing/catalog/v1.json"

// Catalog is the published catalog (v1.json).
type Catalog struct {
	Schema    int       `json:"schema"`
	Generated time.Time `json:"generated"`
	// Previous is when the refresh before this one was: entries added
	// since are new.
	Previous   time.Time         `json:"previous,omitzero"`
	Categories []CatalogCategory `json:"categories"`
	Items      []CatalogItem     `json:"items"`
}

// Words is a text in English and Chinese.
type Words struct {
	En string `json:"en"`
	Zh string `json:"zh"`
}

// CatalogCategory is a row of the page, in the catalog's order.
type CatalogCategory struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"` // skill | mcp
	Title Words  `json:"title"`
}

// CatalogItem is one skill, a collection of skills from one repository,
// or one MCP server.
type CatalogItem struct {
	ID       string `json:"id"` // skill:owner/repo, mcp:owner/repo[#name], mcp:name
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Summary  Words  `json:"summary"`
	Category string `json:"category"`
	// Repo is owner/name on GitHub ("" for a hosted server without one);
	// URL the page it opens.
	Repo   string `json:"repo,omitempty"`
	URL    string `json:"url"`
	Stars  int    `json:"stars,omitempty"`
	Pushed string `json:"pushed,omitempty"` // last push, YYYY-MM-DD
	Added  string `json:"added,omitempty"`  // came into the catalog, YYYY-MM-DD
	// License is the licence's name ("" for none); LicenseClass permissive,
	// copyleft, non-commercial, custom, none or service; LicenseNote it in
	// words. They are the author's terms, shown, never a reason to leave
	// an entry out.
	License      string `json:"license,omitempty"`
	LicenseClass string `json:"license_class,omitempty"`
	LicenseNote  Words  `json:"license_note,omitzero"`
	Official     bool   `json:"official,omitempty"`
	Vendor       string `json:"vendor,omitempty"`
	// Icon is the GitHub owner whose avatar the app shows for it; "" is
	// Repo's owner.
	Icon     string   `json:"icon,omitempty"`
	Verified bool     `json:"verified,omitempty"`
	Flags    []string `json:"flags,omitempty"`
	// Risk says what it makes the agent do beyond reading files (fetch
	// and run someone's script), in a sentence.
	Risk  Words   `json:"risk,omitzero"`
	Needs []Words `json:"needs,omitempty"`
	// A single skill's: when an agent uses it, and its files.
	When  Words    `json:"when,omitzero"`
	Files []string `json:"files,omitempty"`
	// Skills are a collection's (nil for a single skill), Total how many
	// its repository has.
	Skills  []CatalogSkill `json:"skills,omitempty"`
	Total   int            `json:"total,omitempty"`
	Install CatalogInstall `json:"install"`
	// An MCP server's: Auth (oauth, header, none) and what the user does
	// to sign in, in words; Secrets the environment variables it reads;
	// Params the values its command or URL needs ({name} in them).
	Auth     string          `json:"auth,omitempty"`
	AuthNote Words           `json:"auth_note,omitzero"`
	Secrets  []CatalogSecret `json:"secrets,omitempty"`
	Params   []CatalogParam  `json:"params,omitempty"`
	Notes    []Words         `json:"notes,omitempty"`
	// Caveat: the start command could not be confirmed from the project's
	// own README; installed only from the detail, with this shown.
	Caveat Words `json:"caveat,omitzero"`
	// Supports narrows the programs it is for (Paddock's ids).
	Supports []string `json:"supports,omitempty"`
}

// CatalogSkill is one skill of a collection.
type CatalogSkill struct {
	Name    string   `json:"name"`
	Path    string   `json:"path"` // its folder in the repository ("" the root)
	Summary Words    `json:"summary"`
	When    Words    `json:"when,omitzero"`
	Risk    Words    `json:"risk,omitzero"`
	Needs   []Words  `json:"needs,omitempty"`
	Files   []string `json:"files,omitempty"`
}

// CatalogInstall is how an item installs: a skill from its repository at
// Commit (a single skill's folder Path); an MCP server under Name, with a
// pinned Command and Args (stdio) or a hosted URL. Neither command nor URL
// is a server installed by hand from its repository.
type CatalogInstall struct {
	Commit    string   `json:"commit,omitempty"`
	Path      string   `json:"path,omitempty"`
	Name      string   `json:"name,omitempty"`
	Transport string   `json:"transport,omitempty"` // stdio | http | sse
	Command   string   `json:"command,omitempty"`
	Args      []string `json:"args,omitempty"`
	URL       string   `json:"url,omitempty"`
}

// CatalogSecret is an environment variable a server reads.
type CatalogSecret struct {
	Name     string `json:"name"`
	Hint     Words  `json:"hint,omitzero"`
	Optional bool   `json:"optional,omitempty"`
}

// CatalogParam is a value written into a server's command or URL where
// {Name} stands (a folder, an organization).
type CatalogParam struct {
	Name string `json:"name"`
	Hint Words  `json:"hint,omitzero"`
}

// Item finds an item by id.
func (c *Catalog) Item(id string) (CatalogItem, bool) {
	for _, it := range c.Items {
		if it.ID == id {
			return it, true
		}
	}
	return CatalogItem{}, false
}

// skillsOf are an item's skills, a single skill as one.
func (it CatalogItem) skillsOf() []CatalogSkill {
	if it.Kind != "skill" {
		return nil
	}
	if len(it.Skills) > 0 {
		return it.Skills
	}
	return []CatalogSkill{{Name: it.Name, Path: it.Install.Path, Summary: it.Summary, Risk: it.Risk, Files: it.Files}}
}

// Check says what makes c unusable, nil when nothing does.
func (c *Catalog) Check() error {
	if c.Schema != CatalogSchema {
		return fmt.Errorf("the catalog's format is %d; this Hub reads %d", c.Schema, CatalogSchema)
	}
	seen := map[string]bool{}
	for _, it := range c.Items {
		if it.ID == "" || seen[it.ID] {
			return fmt.Errorf("the catalog has a missing or repeated id %q", it.ID)
		}
		seen[it.ID] = true
	}
	return nil
}

// ---- where it comes from, and the copy kept ----

// catalogFile is the Hub's own settings for the catalog, in its data
// folder: a self-hosted catalog's address.
const catalogSettings = "extensions.json"

// CatalogURL is the catalog's address: PADDOCK_CATALOG_URL, else the
// setting (extensions.json's catalog_url), else DefaultCatalogURL.
func CatalogURL(e agentcfg.Env) string {
	if e.Getenv != nil {
		if u := strings.TrimSpace(e.Getenv("PADDOCK_CATALOG_URL")); u != "" {
			return u
		}
	}
	if b, _ := edit.Read(filepath.Join(e.Paddock, catalogSettings)); b != nil {
		var s struct {
			URL string `json:"catalog_url"`
		}
		if json.Unmarshal(edit.StripJSONC(b), &s) == nil && strings.TrimSpace(s.URL) != "" {
			return strings.TrimSpace(s.URL)
		}
	}
	return DefaultCatalogURL
}

// SetCatalogURL keeps a self-hosted catalog's address ("" goes back to
// the default).
func SetCatalogURL(e agentcfg.Env, u string) error {
	u = strings.TrimSpace(u)
	if u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
		return fmt.Errorf("%q isn't an http(s) address", u)
	}
	p := filepath.Join(e.Paddock, catalogSettings)
	if u == "" {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	b, _ := json.MarshalIndent(map[string]string{"catalog_url": u}, "", "  ")
	return edit.WriteAtomic(p, append(b, '\n'))
}

// catalogDir keeps the fetched catalog: v1.json, its ETag and address.
func catalogDir(e agentcfg.Env) string { return filepath.Join(e.Paddock, "catalog") }

// Served is the catalog as the Hub serves it to the apps.
type Served struct {
	Catalog *Catalog `json:"catalog"`
	// Fetched is when the copy kept was last fetched or confirmed;
	// Offline says the catalog could not be reached and this is that copy
	// (Error why).
	Fetched time.Time `json:"fetched"`
	Offline bool      `json:"offline,omitempty"`
	Error   string    `json:"error,omitempty"`
	URL     string    `json:"url"`
	// Installed maps an item's id to the commit installed from it
	// ("installed" for a hosted server, which has none); Skills to the
	// skills of a collection installed.
	Installed map[string]string   `json:"installed"`
	Skills    map[string][]string `json:"installed_skills,omitempty"`
}

// catalogEvery is how often the catalog is asked for again.
var catalogEvery = 24 * time.Hour

// maxCatalogBytes bounds the catalog file.
const maxCatalogBytes = 16 << 20

var (
	catMu       sync.Mutex
	catalogHTTP = netproxy.Client(30 * time.Second)
)

// ErrNoCatalog: the catalog could not be fetched and no copy is kept.
var ErrNoCatalog = errors.New("the catalog could not be fetched and no copy is kept on this Hub")

// LoadCatalog is the catalog: the copy kept when it is less than a day
// old (and refresh is not asked), else fetched again (a conditional
// request with the copy's ETag: unchanged, the copy is kept and its time
// touched). Offline it is the copy kept, marked so. It writes only when
// it fetched: nothing at rest.
func LoadCatalog(ctx context.Context, e agentcfg.Env, refresh bool) (*Served, error) {
	catMu.Lock()
	defer catMu.Unlock()
	u := CatalogURL(e)
	dir := catalogDir(e)
	file, tagFile, urlFile := filepath.Join(dir, "v1.json"), filepath.Join(dir, "v1.etag"), filepath.Join(dir, "v1.url")
	kept, _ := edit.Read(file)
	keptURL, _ := edit.Read(urlFile)
	var fetched time.Time
	if fi, err := os.Stat(file); err == nil {
		fetched = fi.ModTime()
	}
	if kept != nil && strings.TrimSpace(string(keptURL)) != u {
		kept = nil // another catalog's copy
	}
	out := &Served{URL: u, Fetched: fetched}
	if kept != nil && !refresh && time.Since(fetched) < catalogEvery {
		c, err := parseCatalog(kept)
		if err == nil {
			out.Catalog = c
			return out, nil
		}
		kept = nil
	}
	etag := ""
	if kept != nil {
		if b, _ := edit.Read(tagFile); b != nil {
			etag = strings.TrimSpace(string(b))
		}
	}
	body, newTag, notModified, ferr := fetchCatalog(ctx, u, etag)
	switch {
	case ferr == nil && notModified:
		now := time.Now()
		_ = os.Chtimes(file, now, now)
		out.Fetched = now
		body = kept
	case ferr == nil:
		if _, err := parseCatalog(body); err != nil {
			ferr = err
			break
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if err := edit.WriteAtomic(file, body); err != nil {
			return nil, err
		}
		_ = edit.WriteAtomic(urlFile, []byte(u+"\n"))
		if newTag != "" {
			_ = edit.WriteAtomic(tagFile, []byte(newTag+"\n"))
		} else {
			_ = os.Remove(tagFile)
		}
		out.Fetched = time.Now()
	}
	if ferr != nil {
		if kept == nil {
			return nil, fmt.Errorf("%w: %v", ErrNoCatalog, ferr)
		}
		out.Offline, out.Error, body = true, ferr.Error(), kept
	}
	c, err := parseCatalog(body)
	if err != nil {
		return nil, err
	}
	out.Catalog = c
	return out, nil
}

func parseCatalog(b []byte) (*Catalog, error) {
	var c Catalog
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("the catalog isn't valid JSON: %w", err)
	}
	if err := c.Check(); err != nil {
		return nil, err
	}
	return &c, nil
}

func fetchCatalog(ctx context.Context, u, etag string) (body []byte, tag string, notModified bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", false, err
	}
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := catalogHTTP.Do(req)
	if err != nil {
		return nil, "", false, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		return nil, etag, true, nil
	case http.StatusOK:
	default:
		return nil, "", false, fmt.Errorf("%s: HTTP %d", u, resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalogBytes+1))
	if err != nil {
		return nil, "", false, err
	}
	if len(b) > maxCatalogBytes {
		return nil, "", false, fmt.Errorf("%s is larger than %d MiB", u, maxCatalogBytes>>20)
	}
	return b, resp.Header.Get("ETag"), false, nil
}
