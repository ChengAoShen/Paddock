package workflow

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"paddock/internal/netproxy"
	"paddock/internal/proc"
)

// GitHub answers GitHub REST API GETs. Requests are conditional: given the
// ETag of the last answer, an unchanged resource comes back 304 (which
// does not count against the rate limit).
type GitHub interface {
	Get(ctx context.Context, path, etag string) (GHResponse, error)
}

// GHResponse is one answer.
type GHResponse struct {
	Status int
	Body   []byte
	ETag   string
	// PollInterval is GitHub's X-Poll-Interval (0 when absent).
	PollInterval time.Duration
}

// GitHubClient is the GitHub API with the user's existing login: GH_TOKEN
// / GITHUB_TOKEN, else `gh auth token`.
type GitHubClient struct {
	Base string // default https://api.github.com
	HTTP *http.Client

	mu    sync.Mutex
	token string
}

// NewGitHubClient makes a client.
func NewGitHubClient(c *http.Client) *GitHubClient {
	if c == nil {
		c = netproxy.Client(0)
	}
	return &GitHubClient{Base: "https://api.github.com", HTTP: c}
}

func (g *GitHubClient) tok(ctx context.Context, refresh bool) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.token != "" && !refresh {
		return g.token, nil
	}
	for _, k := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if v := os.Getenv(k); v != "" {
			g.token = v
			return v, nil
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := proc.Hide(exec.CommandContext(ctx, "gh", "auth", "token")).Output()
	if err != nil {
		return "", fmt.Errorf("no GitHub login (run `gh auth login` or set GH_TOKEN): %w", err)
	}
	g.token = strings.TrimSpace(string(out))
	return g.token, nil
}

func (g *GitHubClient) Get(ctx context.Context, path, etag string) (GHResponse, error) {
	for attempt := 0; attempt < 2; attempt++ {
		tok, err := g.tok(ctx, attempt > 0)
		if err != nil {
			return GHResponse{}, err
		}
		req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(g.Base, "/")+"/"+strings.TrimLeft(path, "/"), nil)
		if err != nil {
			return GHResponse{}, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		req.Header.Set("Authorization", "Bearer "+tok)
		if etag != "" {
			req.Header.Set("If-None-Match", etag)
		}
		res, err := g.HTTP.Do(req)
		if err != nil {
			return GHResponse{}, err
		}
		body, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
		res.Body.Close()
		if res.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue
		}
		out := GHResponse{Status: res.StatusCode, Body: body, ETag: res.Header.Get("ETag")}
		if out.ETag == "" {
			out.ETag = etag
		}
		if n, err := strconv.Atoi(res.Header.Get("X-Poll-Interval")); err == nil {
			out.PollInterval = time.Duration(n) * time.Second
		}
		if res.StatusCode != http.StatusOK && res.StatusCode != http.StatusNotModified {
			return out, fmt.Errorf("GitHub %s: %s", res.Status, truncate(string(body), 200))
		}
		return out, nil
	}
	return GHResponse{}, errors.New("GitHub: unauthorized")
}

var ghRemote = regexp.MustCompile(`github\.com[:/]+([^/]+)/([^/]+?)(?:\.git)?/?$`)

// RepoOf finds owner/name of a checkout's GitHub origin.
func RepoOf(dir string) (string, error) {
	out, err := proc.Hide(exec.Command("git", "-C", dir, "remote", "get-url", "origin")).Output()
	if err != nil {
		return "", fmt.Errorf("%s has no origin remote", dir)
	}
	m := ghRemote.FindStringSubmatch(strings.TrimSpace(string(out)))
	if m == nil {
		return "", fmt.Errorf("origin of %s is not on GitHub", dir)
	}
	return m[1] + "/" + m[2], nil
}
