package main

// What a refresh asks the network, every request counted against the
// budget below. GitHub is asked through GraphQL only (no REST core or
// search calls); SKILL.md files come from raw.githubusercontent.com and
// package versions from npm and PyPI, neither of which uses GitHub's
// quota.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// The budget of one run. A run that would need more GraphQL queries or
// registry calls than this stops before it asks; SKILL.md files past
// maxRaw are not fetched and the report says so.
const (
	maxQueries     = 20  // GitHub GraphQL queries
	reposPerQuery  = 40  // repositories in one query
	treesPerQuery  = 100 // folder listings in one query
	maxPoints      = 60  // GraphQL rate-limit points spent (a query of this size costs 1)
	minRemaining   = 100 // stop when the token has fewer GraphQL points left than this (a workflow token has 1,000 an hour)
	maxRaw         = 300 // files from raw.githubusercontent.com
	maxRegistry    = 80  // npm and PyPI version lookups
	requestTimeout = 30 * time.Second
)

var errBudget = errors.New("over the run's budget")

var npmName = regexp.MustCompile(`^(@[a-z0-9][a-z0-9._~-]*/)?[a-z0-9][a-z0-9._~-]*$`)

type endpoints struct{ graphql, raw, npm, pypi string }

var liveEndpoints = endpoints{
	graphql: "https://api.github.com/graphql",
	raw:     "https://raw.githubusercontent.com",
	npm:     "https://registry.npmjs.org",
	pypi:    "https://pypi.org/pypi",
}

// fetcher asks within the budget and counts what it asked.
type fetcher struct {
	ep    endpoints
	token string
	hc    *http.Client
	// counts
	queries, points, raw, registry int
	remaining                      int // GraphQL points the token has left, -1 unknown
}

func newFetcher(ep endpoints, token string) *fetcher {
	return &fetcher{ep: ep, token: token, hc: &http.Client{Timeout: requestTimeout}, remaining: -1}
}

type gqlError struct {
	Type    string `json:"type"`
	Path    []any  `json:"path"`
	Message string `json:"message"`
}

// alias is the top-level field an error is about ("" when none).
func (e gqlError) alias() string {
	if len(e.Path) > 0 {
		if s, ok := e.Path[0].(string); ok {
			return s
		}
	}
	return ""
}

// graphql runs one query; data gets its fields (aliases) and the errors
// are returned for the caller to sort (a repository NOT_FOUND is news,
// not a failure).
func (f *fetcher) graphql(query string, data any) ([]gqlError, error) {
	if f.queries >= maxQueries {
		return nil, fmt.Errorf("%w: %d GraphQL queries", errBudget, maxQueries)
	}
	if f.points >= maxPoints {
		return nil, fmt.Errorf("%w: %d GraphQL points", errBudget, maxPoints)
	}
	if f.remaining >= 0 && f.remaining < minRemaining {
		return nil, fmt.Errorf("the token has %d GraphQL points left (the run stops under %d)", f.remaining, minRemaining)
	}
	body, _ := json.Marshal(map[string]string{"query": "query{rateLimit{cost remaining} " + query + "}"})
	req, err := http.NewRequest("POST", f.ep.graphql, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "bearer "+f.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "paddock-catalog-refresh")
	f.queries++
	resp, err := f.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GraphQL: %s: %.200s", resp.Status, b)
	}
	var out struct {
		Data   json.RawMessage `json:"data"`
		Errors []gqlError      `json:"errors"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("GraphQL: %w", err)
	}
	var rl struct {
		RateLimit *struct{ Cost, Remaining int } `json:"rateLimit"`
	}
	if len(out.Data) == 0 || string(out.Data) == "null" {
		return out.Errors, fmt.Errorf("GraphQL: no data: %v", out.Errors)
	}
	if err := json.Unmarshal(out.Data, &rl); err == nil && rl.RateLimit != nil {
		f.points += rl.RateLimit.Cost
		f.remaining = rl.RateLimit.Remaining
	} else {
		f.points++
	}
	return out.Errors, json.Unmarshal(out.Data, data)
}

// rawFile is a file of a repository at a commit; found is false for a
// 404.
func (f *fetcher) rawFile(repo, commit, path string) (text string, found bool, err error) {
	if f.raw >= maxRaw {
		return "", false, fmt.Errorf("%w: %d files", errBudget, maxRaw)
	}
	f.raw++
	u := f.ep.raw + "/" + repo + "/" + commit + "/" + escapePath(path)
	b, status, err := f.get(u, 4<<20)
	if status == http.StatusNotFound {
		return "", false, nil
	}
	return string(b), err == nil, err
}

// latest is a package's newest version on its registry.
func (f *fetcher) latest(p pkgName) (string, error) {
	if f.registry >= maxRegistry {
		return "", fmt.Errorf("%w: %d registry calls", errBudget, maxRegistry)
	}
	var u string
	switch p.Ecosystem {
	case "npm":
		if !npmName.MatchString(p.Name) {
			return "", fmt.Errorf("%q is not an npm package name", p.Name)
		}
		u = f.ep.npm + "/" + p.Name + "/latest" // the registry takes @scope/name as it is
	case "pypi":
		u = f.ep.pypi + "/" + url.PathEscape(p.Name) + "/json"
	default:
		return "", fmt.Errorf("no registry for %q", p.Ecosystem)
	}
	f.registry++
	b, _, err := f.get(u, 16<<20)
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
		Info    struct {
			Version string `json:"version"`
		} `json:"info"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		return "", fmt.Errorf("%s: %w", u, err)
	}
	if v.Version == "" {
		v.Version = v.Info.Version
	}
	if v.Version == "" {
		return "", fmt.Errorf("%s: no version", u)
	}
	return v.Version, nil
}

func (f *fetcher) get(u string, limit int64) ([]byte, int, error) {
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("User-Agent", "paddock-catalog-refresh")
	resp, err := f.hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("%s: %s", u, resp.Status)
	}
	return b, resp.StatusCode, err
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

// gqlString is s as a GraphQL string literal (the same as JSON's).
func gqlString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
