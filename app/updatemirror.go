package main

import (
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/updater"

	"paddock/internal/netproxy"
)

// The app updates from Paddock's download mirror: updates.url in mygo.json
// is https://dl.paddock.ing/f, so the updater reads
// /f/update-<target>.json there and downloads the archive or delta it
// names, /f/<name>. When the mirror does not answer, or answers with an
// error, the same file is asked of the GitHub release it mirrors, so that
// updates go on while the mirror is down. The updater still checks every
// archive's Ed25519 signature, wherever it came from.
//
// The fallback is the updater's HTTP transport (Updater.SetHTTPClient), so
// the updater keeps its own rules: HTTPS only, its deadlines and retries.

const (
	updateMirror = "dl.paddock.ing"
	// updateGitHub is the releases the mirror copies.
	updateGitHub = "https://github.com/ChengAoShen/Paddock/releases"
)

// useUpdateMirror makes the updater fall back to GitHub when the mirror
// fails (desktop only: phones update from their stores).
func useUpdateMirror() {
	// This machine's proxy setting (Settings > Network), read at each request.
	base := netproxy.Transport().Clone()
	mirror := base.Clone()
	// The mirror answers quickly or not at all: give up on it in time for
	// GitHub to answer within the updater's own 30 s for the headers.
	mirror.DialContext = (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	mirror.TLSHandshakeTimeout = 8 * time.Second
	mirror.ResponseHeaderTimeout = 12 * time.Second
	updater.SetHTTPClient(&http.Client{Transport: &mirrorTransport{mirror: mirror, next: base}})
}

// mirrorTransport sends requests for the mirror's files to the mirror, and
// to GitHub when the mirror fails; other requests (GitHub's redirects to
// its store of files) go to next.
type mirrorTransport struct {
	mirror, next http.RoundTripper
}

func (t *mirrorTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	alt := githubFor(req.URL)
	if alt == "" {
		return t.next.RoundTrip(req)
	}
	resp, err := t.mirror.RoundTrip(req)
	if err == nil && resp.StatusCode < 400 {
		return resp, nil
	}
	if req.Context().Err() != nil {
		return resp, err
	}
	why := ""
	if err != nil {
		why = err.Error()
	} else {
		why = resp.Status
		resp.Body.Close()
	}
	u, perr := url.Parse(alt)
	if perr != nil {
		return nil, perr
	}
	log.Printf("updates: %s failed (%s): trying GitHub, %s", req.URL, why, alt)
	r := req.Clone(req.Context())
	r.URL, r.Host = u, ""
	return t.next.RoundTrip(r)
}

// A version in a file name; a delta's release is the version it goes to
// (paddock-0.0.5-to-0.0.6-<target>.delta is 0.0.6's), as the mirror has it
// (deploy/dl/src/index.js).
var (
	fileDelta   = regexp.MustCompile(`-to-(\d+\.\d+\.\d+(?:-(?:alpha|beta|rc)(?:\.?\d+)*)?)-`)
	fileVersion = regexp.MustCompile(`(?:^|[-_])(\d+\.\d+\.\d+(?:-(?:alpha|beta|rc)(?:\.?\d+)*)?)(?:[-_.]|$)`)
)

// githubFor returns the address on GitHub of a file of the mirror at u,
// "" when u is not one: /f/<name> is the file of the release of the
// version in its name, or of the latest release for a name without one,
// such as update-darwin-arm64.json; /v<version>/<name> and /latest/<name>
// say which release.
func githubFor(u *url.URL) string {
	github := updateGitHub
	if u.Host != updateMirror || u.Scheme != "https" {
		return ""
	}
	where, name, ok := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return ""
	}
	tag := ""
	switch {
	case where == "latest":
	case where == "f":
		m := fileDelta.FindStringSubmatch(name)
		if m == nil {
			m = fileVersion.FindStringSubmatch(name)
		}
		if m != nil {
			tag = "v" + m[1]
		}
	case strings.HasPrefix(where, "v") && fileVersion.MatchString(where[1:]):
		tag = where
	default:
		return ""
	}
	if tag == "" {
		return github + "/latest/download/" + url.PathEscape(name)
	}
	return github + "/download/" + url.PathEscape(tag) + "/" + url.PathEscape(name)
}
