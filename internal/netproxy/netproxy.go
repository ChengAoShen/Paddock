// Package netproxy is the one place Paddock connects to the internet
// through: its HTTP clients, and the proxy variables of the programs it
// starts, follow this machine's network proxy setting, kept in
// $PADDOCK_HOME/network.json and read again when that file changes (so a
// change applies to new connections without a restart).
//
// The setting is one of:
//
//   - system (the default): the environment's HTTPS_PROXY, HTTP_PROXY,
//     ALL_PROXY and NO_PROXY when any is set, else the OS's proxy (macOS:
//     System Settings, read with scutil; Windows: the user's Internet
//     settings; Linux: the environment only). An app may hand in the OS's
//     own resolver (UseSystem), which also runs PAC files.
//   - off: no proxy; inherited proxy variables are ignored and taken away
//     from the programs Paddock starts.
//   - custom: one http://, https:// or socks5:// URL, with an optional
//     user:password, and a list of addresses that skip it.
//
// Loopback, link-local and .local addresses never go through a proxy, nor
// do the addresses of the no-proxy list. Paddock's own links (to the Hub,
// a node, a device on the local network, SSH) do not use this package.
package netproxy

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"paddock/internal/config"
)

// The modes of a Setting.
const (
	ModeSystem = "system"
	ModeOff    = "off"
	ModeCustom = "custom"
)

// Setting is this machine's network proxy.
type Setting struct {
	// Mode is ModeSystem (also ""), ModeOff or ModeCustom.
	Mode string `json:"mode,omitempty"`
	// URL is the custom proxy: http://, https:// or socks5://, with an
	// optional user:password@.
	URL string `json:"url,omitempty"`
	// NoProxy are addresses reached directly: host names (a leading dot
	// or "*." for every name under a domain), IP addresses, CIDR ranges.
	NoProxy []string `json:"no_proxy,omitempty"`
}

// Normal is s with its mode spelled out and its lists trimmed.
func (s Setting) Normal() Setting {
	switch s.Mode {
	case ModeOff, ModeCustom:
	default:
		s.Mode = ModeSystem
	}
	s.URL = strings.TrimSpace(s.URL)
	var np []string
	for _, h := range s.NoProxy {
		for _, f := range strings.FieldsFunc(h, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\n' }) {
			np = append(np, f)
		}
	}
	s.NoProxy = np
	return s
}

// Check says what is wrong with s, nil when nothing is.
func (s Setting) Check() error {
	s = s.Normal()
	if s.Mode != ModeCustom {
		return nil
	}
	_, err := ParseURL(s.URL)
	return err
}

// ParseURL reads a proxy's address: http://, https://, socks5:// (or
// socks5h://) with a host and port.
func ParseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("no proxy address")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" {
		return nil, fmt.Errorf("%q is not a proxy address (like http://127.0.0.1:7890)", Redact(raw))
	}
	switch u.Scheme = strings.ToLower(u.Scheme); u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, fmt.Errorf("%q: a proxy address starts with http://, https:// or socks5://", Redact(raw))
	}
	if u.Port() == "" {
		return nil, fmt.Errorf("%q: the proxy address needs a port", Redact(raw))
	}
	return &url.URL{Scheme: u.Scheme, User: u.User, Host: u.Host}, nil
}

// File is the setting's file in Paddock's home.
func File(home string) string { return filepath.Join(home, "network.json") }

// Load reads the setting kept in home; no file is the default (system).
func Load(home string) (Setting, error) {
	b, err := os.ReadFile(File(home))
	if errors.Is(err, os.ErrNotExist) {
		return Setting{Mode: ModeSystem}, nil
	}
	if err != nil {
		return Setting{Mode: ModeSystem}, err
	}
	var s Setting
	if err := json.Unmarshal(b, &s); err != nil {
		return Setting{Mode: ModeSystem}, fmt.Errorf("%s: %w", File(home), err)
	}
	return s.Normal(), nil
}

// Save keeps s in home (readable by this user only: it may hold a
// password); this process uses it at once, others within a second.
func Save(home string, s Setting) error {
	s = s.Normal()
	if err := s.Check(); err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := File(home) + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, File(home)); err != nil {
		return err
	}
	cur.Lock()
	cur.checked = time.Time{}
	cur.Unlock()
	return nil
}

// ---- the setting in use ----

// state is the setting this process uses, read from its file.
type state struct {
	s      Setting
	custom *url.URL // ModeCustom's proxy
}

var cur struct {
	sync.Mutex
	home    string // "" is config.Home()
	checked time.Time
	mod     time.Time
	size    int64
	st      *state
}

// SetHome reads the setting from home instead of config.Home() (tests).
func SetHome(home string) {
	cur.Lock()
	cur.home, cur.checked, cur.st = home, time.Time{}, nil
	cur.Unlock()
}

// Home is the folder the setting is read from.
func Home() string {
	cur.Lock()
	defer cur.Unlock()
	return homeLocked()
}

func homeLocked() string {
	if cur.home != "" {
		return cur.home
	}
	return config.Home()
}

// current is the setting in use, its file looked at again at most once a
// second.
func current() *state {
	cur.Lock()
	defer cur.Unlock()
	if cur.st != nil && time.Since(cur.checked) < time.Second {
		return cur.st
	}
	cur.checked = time.Now()
	home := homeLocked()
	fi, err := os.Stat(File(home))
	var mod time.Time
	var size int64
	if err == nil {
		mod, size = fi.ModTime(), fi.Size()
	}
	if cur.st != nil && mod.Equal(cur.mod) && size == cur.size {
		return cur.st
	}
	s, _ := Load(home) // an unreadable file is the default
	cur.mod, cur.size, cur.st = mod, size, build(s)
	return cur.st
}

func build(s Setting) *state {
	st := &state{s: s.Normal()}
	if st.s.Mode == ModeCustom {
		if u, err := ParseURL(st.s.URL); err == nil {
			st.custom = u
		} else {
			st.s.Mode = ModeOff // a broken address is no proxy, not the system's
		}
	}
	return st
}

// Current is the setting in use.
func Current() Setting { return current().s }

// ---- the proxy of a request ----

// Proxy is an http.Transport's Proxy: the proxy for req, nil to connect
// directly.
func Proxy(req *http.Request) (*url.URL, error) { return For(req.URL) }

// For is the proxy for a URL (http, https, ws or wss), nil for none.
func For(u *url.URL) (*url.URL, error) {
	p, _ := forURL(current(), u)
	return p, nil
}

// forURL is the proxy for u and where it comes from: "custom", "env",
// "system" or "" (none).
func forURL(st *state, u *url.URL) (*url.URL, string) {
	u = httpURL(u)
	if Direct(u.Hostname()) {
		return nil, ""
	}
	if skipped(st.s.NoProxy, u) {
		return nil, ""
	}
	switch st.s.Mode {
	case ModeOff:
		return nil, ""
	case ModeCustom:
		return copyURL(st.custom), "custom"
	}
	if envSet() {
		return envProxy(u), "env"
	}
	return copyURL(osProxy(u)), "system"
}

func httpURL(u *url.URL) *url.URL {
	scheme := map[string]string{"ws": "http", "wss": "https"}[u.Scheme]
	if scheme == "" {
		return u
	}
	c := *u
	c.Scheme = scheme
	return &c
}

func copyURL(u *url.URL) *url.URL {
	if u == nil {
		return nil
	}
	c := *u
	return &c
}

// Direct reports whether host is always reached without a proxy:
// loopback, link-local and unspecified addresses, localhost and .local
// names.
func Direct(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}

// ---- clients ----

var (
	trOnce sync.Once
	tr     *http.Transport
)

// Transport is the shared transport whose Proxy follows the setting. Clone
// it to change its other settings (the clone follows the setting too).
// Go's transport keys idle connections by their proxy, so none opened
// through a previous proxy is reused once the setting changes.
func Transport() *http.Transport {
	trOnce.Do(func() {
		tr = http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = Proxy
	})
	return tr
}

// Client is an HTTP client through Transport; timeout 0 is none.
func Client(timeout time.Duration) *http.Client {
	return &http.Client{Transport: Transport(), Timeout: timeout}
}

// Local is a client that never uses a proxy, not even the environment's:
// for Paddock's own services (the gateway, agentd, a Hub on the local
// network).
var Local = &http.Client{Transport: localTransport()}

func localTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return t
}

// ---- what is in effect ----

// Status is what the setting means now, for a vendor's address.
type Status struct {
	Mode string // the setting's mode
	// Proxy is the proxy in use, its password hidden; "" none.
	Proxy string
	// From is where it comes from: "custom", "env", "system" or "".
	From string
	// PAC: the system names a setup script (PAC file), which is not
	// used here (UseSystem was not given a resolver that runs it).
	PAC bool
}

// probeURL is the address Status asks about.
var probeURL = &url.URL{Scheme: "https", Host: "api.anthropic.com", Path: "/"}

// Now is the status of the setting in use.
func Now() Status {
	st := current()
	p, from := forURL(st, probeURL)
	s := Status{Mode: st.s.Mode, From: from}
	if p != nil {
		s.Proxy = Redact(p.String())
	}
	if st.s.Mode == ModeSystem && from == "system" && !envSet() {
		s.PAC = systemPAC()
	}
	return s
}

// ---- passwords ----

// Hidden stands for a proxy password in what is shown.
const Hidden = "****"

// Redact is a proxy address with its password hidden.
func Redact(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User == nil {
		return raw
	}
	if _, has := u.User.Password(); !has {
		return raw
	}
	return u.Scheme + "://" + url.User(u.User.Username()).String() + ":" + Hidden + "@" + u.Host + strings.TrimSuffix(u.EscapedPath(), "/")
}

// Unredact is a typed proxy address with a hidden password put back from
// the saved one, when it is the same proxy and user.
func Unredact(typed, saved string) string {
	t, err := url.Parse(strings.TrimSpace(typed))
	if err != nil || t.User == nil {
		return typed
	}
	if pw, _ := t.User.Password(); pw != Hidden {
		return typed
	}
	s, err := url.Parse(saved)
	if err != nil || s.User == nil || s.Host != t.Host || s.User.Username() != t.User.Username() {
		return typed
	}
	t.User = s.User
	return t.String()
}

// Mask hides the custom proxy's password wherever it appears in s (an
// error's text).
func Mask(s string) string {
	st := current()
	if st.custom != nil && st.custom.User != nil {
		if pw, ok := st.custom.User.Password(); ok && pw != "" {
			s = strings.ReplaceAll(s, url.UserPassword("", pw).String()[1:], Hidden)
			s = strings.ReplaceAll(s, pw, Hidden)
		}
	}
	return s
}

// hostOf is the host of a URL or host:port, or s.
func hostOf(s string) string {
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		return u.Hostname()
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		return h
	}
	return s
}
