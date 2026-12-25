package client

import (
	"context"

	"paddock/internal/browser"
	"paddock/internal/config"
	"paddock/internal/modelinfo"
	"paddock/internal/netproxy"
	"paddock/internal/relver"
)

// What the pages read of this machine and of Paddock's own facts without
// a source: release versions, the network proxy, the strongest model, this
// computer's browser. Thin names over the packages that keep them, so
// the interface reads all its data through this package.

// IsDevVersion says whether v is a build from source, not a release.
func IsDevVersion(v string) bool { return relver.IsDev(v) }

// ShownVersion is v as people read it.
func ShownVersion(v string) string { return relver.Shown(v) }

// CompareVersions orders two release versions; ok is false when either
// is not one.
func CompareVersions(a, b string) (c int, ok bool) { return relver.Compare(a, b) }

// StrongestModel is the strongest of the models ids, "" when none is known.
func StrongestModel(ids []string) string { return modelinfo.Strongest(ids) }

// The network proxy this machine's connections follow.
type (
	ProxySetting = netproxy.Setting
	ProxyStatus  = netproxy.Status
	ProxyResult  = netproxy.Result
)

// The proxy's modes.
const (
	ProxySystem = netproxy.ModeSystem
	ProxyOff    = netproxy.ModeOff
	ProxyCustom = netproxy.ModeCustom
)

// LoadProxy is the saved proxy setting.
func LoadProxy() (ProxySetting, error) { return netproxy.Load(netproxy.Home()) }

// SaveProxy saves s; connections follow it from now.
func SaveProxy(s ProxySetting) error { return netproxy.Save(netproxy.Home(), s) }

// CurrentProxy is the setting in effect.
func CurrentProxy() ProxySetting { return netproxy.Current() }

// ProxyNow is what is in effect now: the mode and the proxy used.
func ProxyNow() ProxyStatus { return netproxy.Now() }

// RedactProxy is a proxy address with its password hidden.
func RedactProxy(raw string) string { return netproxy.Redact(raw) }

// UnredactProxy is the address typed, its hidden password the saved one's.
func UnredactProxy(typed, saved string) string { return netproxy.Unredact(typed, saved) }

// ProbeProxy asks a neutral address and a vendor's API through the
// setting in effect.
func ProbeProxy(ctx context.Context) []ProxyResult {
	var rs []ProxyResult
	for _, t := range netproxy.Targets {
		rs = append(rs, netproxy.Probe(ctx, t))
	}
	return rs
}

// This computer's browser, the one the agents drive here.
type (
	LocalBrowser = browser.Browser
	// BrowserSettings are its settings.
	BrowserSettings = browser.Settings
	LocalTab        = browser.Tab
)

// NewLocalBrowser is this computer's browser, under Paddock's home.
func NewLocalBrowser() *LocalBrowser { return browser.New(config.Home()) }
