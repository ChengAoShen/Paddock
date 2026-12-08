package nodes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"
)

// What a Paddock updating itself (internal/selfupdate) reads of the
// releases, from the same servers as the CLI a Hub fetches for its nodes
// (fetch), in the same order.

// ReleaseName is a release version as a machine reports it: 0.0.6, or
// "dev" for a build from source.
func ReleaseName(v string) string {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" || v == "dev" || v == "0.0.0" {
		return "dev"
	}
	return v
}

// releaseBases are where release files are, in the order they are asked:
// <base>/v<version>/<name>.
//
// NOTE for the merge with the download mirror (dl.paddock.ing): once
// binary.go has its sources(), this returns their bases, in their order.
func (s BinarySource) releaseBases() []string {
	base := s.Releases
	if base == "" {
		base = DefaultReleases
	}
	return []string{strings.TrimSuffix(base, "/")}
}

func (s BinarySource) client() *http.Client {
	if s.HTTP != nil {
		return s.HTTP
	}
	return &http.Client{Timeout: 10 * time.Minute}
}

// LatestRelease is the version of the latest release: from the first
// server that says, as the mirror does (<base>/latest.json, {"version"}),
// or GitHub (the redirect of /releases/latest to its tag).
func (s BinarySource) LatestRelease(ctx context.Context) (string, error) {
	var failed []string
	for _, base := range s.releaseBases() {
		v, err := s.latestFrom(ctx, base)
		if err == nil {
			return v, nil
		}
		failed = append(failed, err.Error())
	}
	return "", fmt.Errorf("could not learn the latest release: %s", strings.Join(failed, "; "))
}

func (s BinarySource) latestFrom(ctx context.Context, base string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	hc := s.client()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/latest.json", nil)
	if resp, err := hc.Do(req); err == nil {
		var l struct {
			Version string `json:"version"`
			Tag     string `json:"tag"`
		}
		ok := resp.StatusCode == http.StatusOK && json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&l) == nil
		resp.Body.Close()
		if v := strings.TrimPrefix(nonEmptyStr(l.Version, l.Tag), "v"); ok && v != "" {
			return v, nil
		}
	}
	// GitHub: …/releases/download is the base; …/releases/latest redirects
	// to …/releases/tag/v<version>.
	root, ok := strings.CutSuffix(base, "/download")
	if !ok {
		return "", fmt.Errorf("%s does not name its latest release", base)
	}
	nr := *hc
	nr.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, root+"/latest", nil)
	resp, err := nr.Do(req)
	if err != nil {
		return "", err
	}
	resp.Body.Close()
	loc := resp.Header.Get("Location")
	i := strings.LastIndex(loc, "/tag/")
	if resp.StatusCode/100 != 3 || i < 0 {
		return "", fmt.Errorf("%s/latest: %s", root, resp.Status)
	}
	return strings.TrimPrefix(loc[i+len("/tag/"):], "v"), nil
}

func nonEmptyStr(ss ...string) string {
	for _, s := range ss {
		if s != "" {
			return s
		}
	}
	return ""
}

// ReleaseFile is a small file of release version (SHA256SUMS,
// SHA256SUMS.sig), at most limit bytes, from the first server that has it.
// An error that is fs.ErrNotExist: no server has it.
func (s BinarySource) ReleaseFile(ctx context.Context, version, name string, limit int64) ([]byte, error) {
	v := strings.TrimPrefix(version, "v")
	var failed []string
	missing := 0
	bases := s.releaseBases()
	for _, base := range bases {
		ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v"+v+"/"+name, nil)
		resp, err := s.client().Do(req)
		if err != nil {
			cancel()
			failed = append(failed, err.Error())
			continue
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		resp.Body.Close()
		cancel()
		switch {
		case resp.StatusCode == http.StatusNotFound:
			missing++
			failed = append(failed, base+": no "+name)
		case resp.StatusCode != http.StatusOK:
			failed = append(failed, fmt.Sprintf("%s/v%s/%s: %s", base, v, name, resp.Status))
		case err != nil:
			failed = append(failed, err.Error())
		case int64(len(b)) > limit:
			failed = append(failed, name+" is too large")
		default:
			return b, nil
		}
	}
	err := errors.New(strings.Join(failed, "; "))
	if missing == len(bases) {
		err = fmt.Errorf("release %s has no %s: %w", v, name, fs.ErrNotExist)
	}
	return nil, err
}

// FetchCLI downloads release version's CLI for goos/goarch to dst, as a
// Hub does for its nodes (fetch): checked against the SHA256SUMS of the
// server it came from. A caller that needs more (a signature) checks dst
// again itself.
func (s BinarySource) FetchCLI(version, goos, goarch, dst string, progress func(string)) error {
	if progress == nil {
		progress = func(string) {}
	}
	s.Version = strings.TrimPrefix(version, "v")
	return s.fetch(goos, goarch, dst, progress)
}

// CLIAsset is the name of release version's CLI for a platform
// (paddock-cli-<version>-<os>-<arch>[.exe]).
func CLIAsset(version, goos, goarch string) string {
	return cliAsset(strings.TrimPrefix(version, "v"), goos, goarch)
}
