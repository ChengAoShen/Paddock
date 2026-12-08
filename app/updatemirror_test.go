package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestGitHubFor(t *testing.T) {
	gh := "https://github.com/ChengAoShen/Paddock/releases"
	for in, want := range map[string]string{
		"https://dl.paddock.ing/f/update-darwin-arm64.json":                   gh + "/latest/download/update-darwin-arm64.json",
		"https://dl.paddock.ing/f/paddock-0.0.6-darwin-universal.tar.gz":      gh + "/download/v0.0.6/paddock-0.0.6-darwin-universal.tar.gz",
		"https://dl.paddock.ing/f/paddock-0.0.5-to-0.0.6-windows-arm64.delta": gh + "/download/v0.0.6/paddock-0.0.5-to-0.0.6-windows-arm64.delta",
		"https://dl.paddock.ing/f/paddock_0.0.6_amd64.deb":                    gh + "/download/v0.0.6/paddock_0.0.6_amd64.deb",
		"https://dl.paddock.ing/f/paddock-0.1.0-beta.1-linux-arm64.tar.gz":    gh + "/download/v0.1.0-beta.1/paddock-0.1.0-beta.1-linux-arm64.tar.gz",
		"https://dl.paddock.ing/v0.0.5/SHA256SUMS":                            gh + "/download/v0.0.5/SHA256SUMS",
		"https://dl.paddock.ing/latest/install.sh":                            gh + "/latest/download/install.sh",
		"https://dl.paddock.ing/latest.json":                                  "",
		"https://dl.paddock.ing/x/install.sh":                                 "",
		"https://objects.githubusercontent.com/f/paddock-0.0.6-x.tar.gz":      "",
		"http://dl.paddock.ing/f/update-darwin-arm64.json":                    "",
	} {
		u, _ := url.Parse(in)
		if got := githubFor(u); got != want {
			t.Errorf("githubFor(%s) = %q, want %q", in, got, want)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func answer(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}
}

func TestMirrorTransport(t *testing.T) {
	var asked []string
	github := roundTrip(func(r *http.Request) (*http.Response, error) {
		asked = append(asked, "github "+r.URL.String())
		return answer(200, "from GitHub"), nil
	})
	get := func(mirror roundTrip, u string) string {
		t.Helper()
		asked = nil
		c := &http.Client{Transport: &mirrorTransport{mirror: roundTrip(func(r *http.Request) (*http.Response, error) {
			asked = append(asked, "mirror "+r.URL.String())
			return mirror(r)
		}), next: github}}
		resp, err := c.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	const feed = "https://dl.paddock.ing/f/update-darwin-arm64.json"

	// the mirror answers: GitHub is not asked
	if got := get(func(*http.Request) (*http.Response, error) { return answer(200, "from the mirror"), nil }, feed); got != "from the mirror" || len(asked) != 1 {
		t.Fatalf("mirror up: %q, asked %v", got, asked)
	}
	// the mirror is down, or fails: the same file from GitHub
	down := func(*http.Request) (*http.Response, error) { return nil, errors.New("connection refused") }
	if got := get(down, feed); got != "from GitHub" || asked[1] != "github https://github.com/ChengAoShen/Paddock/releases/latest/download/update-darwin-arm64.json" {
		t.Fatalf("mirror down: %q, asked %v", got, asked)
	}
	failing := func(*http.Request) (*http.Response, error) { return answer(502, "upstream error"), nil }
	if got := get(failing, "https://dl.paddock.ing/f/paddock-0.0.5-to-0.0.6-darwin-arm64.delta"); got != "from GitHub" || asked[1] != "github https://github.com/ChengAoShen/Paddock/releases/download/v0.0.6/paddock-0.0.5-to-0.0.6-darwin-arm64.delta" {
		t.Fatalf("mirror failing: %q, asked %v", got, asked)
	}
	// other hosts go straight on
	if got := get(down, "https://objects.githubusercontent.com/x"); got != "from GitHub" || len(asked) != 1 || !strings.HasPrefix(asked[0], "github ") {
		t.Fatalf("other host: %q, asked %v", got, asked)
	}

	// a request given up is not sent again elsewhere
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	asked = nil
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	tr := &mirrorTransport{mirror: roundTrip(func(r *http.Request) (*http.Response, error) { return nil, r.Context().Err() }), next: github}
	if _, err := tr.RoundTrip(req); err == nil || len(asked) != 0 {
		t.Fatalf("canceled: %v, asked %v", err, asked)
	}
}
