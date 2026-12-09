package nui

import (
	"sync"

	"paddock/app/client"
)

// Paddock's versions as the pages say them: each machine's release, and
// how the Hub this machine joined compares with it.

// ReleaseText is a machine's release for its card: "Paddock 0.0.6",
// "Development build", or "" when the machine does not say (older than
// 0.0.6).
func ReleaseText(v string) string {
	switch {
	case v == "":
		return ""
	case client.IsDevVersion(v):
		return T("Development build")
	}
	return "Paddock " + client.ShownVersion(v)
}

// HubRelease is the release the Hub of w runs: as its machine reports it
// among the machines, else as it says of itself; "" when it does not say.
func HubRelease(w *client.Workspace) string {
	if w == nil {
		return ""
	}
	for _, d := range w.Devices {
		if d.Kind == "hub" && d.Perm == "" && d.Release != "" {
			return d.Release
		}
	}
	return w.Hub.Release
}

// HubOlder says how the joined Hub's release compares with this
// machine's: -1 older, 1 newer, 0 the same or not comparable (a
// development build on either side). A Hub that does not say its release
// is older than 0.0.6, so older than any release here.
func HubOlder(w *client.Workspace, this string) int {
	if w == nil || w.Source != "hub" || client.IsDevVersion(this) {
		return 0
	}
	hub := HubRelease(w)
	if hub == "" {
		return -1
	}
	c, ok := client.CompareVersions(hub, this)
	if !ok {
		return 0
	}
	return c
}

// versions is what ErrText says of an older Hub: the joined Hub's name
// and release, and this machine's, as the last workspace read had them.
var versions struct {
	sync.Mutex
	hub, hubRel, this string
}

func noteVersions(w *client.Workspace, this string) {
	versions.Lock()
	defer versions.Unlock()
	versions.hub, versions.hubRel, versions.this = "", "", this
	if w != nil && w.Source == "hub" {
		versions.hub, versions.hubRel = MachineName(w.Hub.Name), HubRelease(w)
	}
}

// OlderHubText names both versions: "{hub} runs 0.0.5; this machine runs
// 0.0.6".
func OlderHubText(hub, hubRel, this string) string {
	if hub == "" {
		hub = T("The Hub")
	}
	switch {
	case hubRel == "" && this != "" && !client.IsDevVersion(this):
		return T("{0} runs an older Paddock; this machine runs {1}", hub, client.ShownVersion(this))
	case hubRel == "" || this == "":
		return T("{0} runs an older Paddock", hub)
	}
	return T("{0} runs {1}; this machine runs {2}", hub, ShownRelease(hubRel), ShownRelease(this))
}

// ShownRelease is a release in a sentence: 0.0.6, or "a development
// build".
func ShownRelease(v string) string {
	if client.IsDevVersion(v) {
		return T("a development build")
	}
	return client.ShownVersion(v)
}

// olderHubNow is OlderHubText for the workspace last read.
func olderHubNow() string {
	versions.Lock()
	defer versions.Unlock()
	return OlderHubText(versions.hub, versions.hubRel, versions.this)
}
