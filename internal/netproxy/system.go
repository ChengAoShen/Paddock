package netproxy

import (
	"bufio"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---- the environment ----

// proxyNames are the variables that name a proxy; Names adds NO_PROXY.
var proxyNames = []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"}

// Names are every proxy variable, both cases.
var Names = append(append([]string(nil), proxyNames...), "NO_PROXY", "no_proxy")

func getenv(upper string) string {
	if v := os.Getenv(upper); v != "" {
		return v
	}
	return os.Getenv(strings.ToLower(upper))
}

// envSet: the environment names a proxy.
func envSet() bool {
	for _, n := range proxyNames {
		if os.Getenv(n) != "" {
			return true
		}
	}
	return false
}

// envProxy is the environment's proxy for u: HTTPS_PROXY or HTTP_PROXY by
// its scheme, else ALL_PROXY; none for an address of NO_PROXY. (Go's
// http.ProxyFromEnvironment reads the environment only once and knows no
// ALL_PROXY.)
func envProxy(u *url.URL) *url.URL {
	if skipped(strings.Split(getenv("NO_PROXY"), ","), u) {
		return nil
	}
	v := getenv("HTTP_PROXY")
	if u.Scheme == "https" {
		v = getenv("HTTPS_PROXY")
	}
	if v == "" {
		v = getenv("ALL_PROXY")
	}
	if v == "" {
		return nil
	}
	if !strings.Contains(v, "://") {
		v = "http://" + v
	}
	p, err := url.Parse(v)
	if err != nil || p.Host == "" {
		return nil
	}
	return p
}

// skipped: u's host is on a NO_PROXY list: "*" (all), a host name (and
// the names under it; a leading "." or "*." for those only), an IP
// address or range, each with an optional ":port".
func skipped(list []string, u *url.URL) bool {
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	port := u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	ip, ipErr := netip.ParseAddr(host)
	for _, e := range list {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if e == "*" {
			return true
		}
		if p, err := netip.ParsePrefix(e); err == nil {
			if ipErr == nil && p.Contains(ip.Unmap()) {
				return true
			}
			continue
		}
		if h, pt, err := net.SplitHostPort(e); err == nil {
			if pt != port {
				continue
			}
			e = h
		}
		e = strings.Trim(e, "[]")
		if a, err := netip.ParseAddr(e); err == nil {
			if ipErr == nil && a.Unmap() == ip.Unmap() {
				return true
			}
			continue
		}
		e = strings.TrimPrefix(e, "*")
		if strings.HasPrefix(e, ".") {
			if strings.HasSuffix(host, e) {
				return true
			}
			continue
		}
		if host == e || strings.HasSuffix(host, "."+e) {
			return true
		}
	}
	return false
}

// ---- the OS's setting ----

// resolver is an app's own reading of the OS's proxy (UseSystem).
var resolver struct {
	sync.Mutex
	f func(*url.URL) *url.URL
}

// UseSystem hands in a reading of the OS's proxy for a URL that is better
// than this package's (the desktop app's toolkit asks CFNetwork, WinHTTP
// or GIO, and runs PAC files). The environment still comes first.
func UseSystem(f func(*url.URL) *url.URL) {
	resolver.Lock()
	resolver.f = f
	resolver.Unlock()
}

func appResolver() func(*url.URL) *url.URL {
	resolver.Lock()
	defer resolver.Unlock()
	return resolver.f
}

// osProxy is the OS's proxy for u, nil for none.
func osProxy(u *url.URL) *url.URL {
	if f := appResolver(); f != nil {
		return f(u)
	}
	return osConf().proxyFor(u)
}

// systemPAC: the OS names a setup script that is not run here.
func systemPAC() bool {
	return appResolver() == nil && osConf().PAC != ""
}

// sysConf is an OS's static proxy setting.
type sysConf struct {
	HTTP, HTTPS, SOCKS *url.URL
	// Except are the addresses that skip the proxy: host names with *
	// wildcards, domains with a leading dot, IP ranges ("10.0.0.0/8",
	// macOS's "169.254/16"); Simple adds the names without a dot.
	Except []string
	Simple bool
	PAC    string // a setup script's address, not used
}

func (c sysConf) proxyFor(u *url.URL) *url.URL {
	if c.excepted(u.Hostname()) {
		return nil
	}
	p := c.HTTP
	if u.Scheme == "https" {
		p = c.HTTPS
	}
	if p == nil {
		p = c.SOCKS
	}
	return p
}

func (c sysConf) excepted(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	ip, ipErr := netip.ParseAddr(host)
	if c.Simple && ipErr != nil && !strings.Contains(host, ".") {
		return true
	}
	for _, e := range c.Except {
		e = strings.ToLower(strings.TrimSpace(e))
		switch {
		case e == "<local>":
			if ipErr != nil && !strings.Contains(host, ".") {
				return true
			}
		case strings.Contains(e, "/"):
			if p, err := netip.ParsePrefix(fullPrefix(e)); err == nil && ipErr == nil && p.Contains(ip.Unmap()) {
				return true
			}
		default:
			if h, _, err := net.SplitHostPort(e); err == nil {
				e = h
			}
			if strings.HasPrefix(e, ".") {
				e = "*" + e
			}
			if glob(e, host) || (strings.HasPrefix(e, "*.") && host == e[2:]) {
				return true
			}
		}
	}
	return false
}

// fullPrefix pads macOS's short IPv4 ranges: "169.254/16" is
// "169.254.0.0/16".
func fullPrefix(e string) string {
	addr, bits, _ := strings.Cut(e, "/")
	if !strings.Contains(addr, ":") {
		for strings.Count(addr, ".") < 3 {
			addr += ".0"
		}
	}
	return addr + "/" + bits
}

// glob matches s against pattern, where * is any run of characters.
func glob(pattern, s string) bool {
	before, after, ok := strings.Cut(pattern, "*")
	if !ok {
		return pattern == s
	}
	if !strings.HasPrefix(s, before) {
		return false
	}
	s = s[len(before):]
	for i := 0; i <= len(s); i++ {
		if glob(after, s[i:]) {
			return true
		}
	}
	return false
}

// The OS's setting is read again after five seconds.
var osCache struct {
	sync.Mutex
	at   time.Time
	conf sysConf
}

var readOS = readSystem // replaced by tests

func osConf() sysConf {
	osCache.Lock()
	defer osCache.Unlock()
	if time.Since(osCache.at) > 5*time.Second {
		osCache.conf, osCache.at = readOS(), time.Now()
	}
	return osCache.conf
}

// parseScutil reads `scutil --proxy` (macOS):
//
//	<dictionary> {
//	  ExceptionsList : <array> {
//	    0 : *.local
//	  }
//	  HTTPEnable : 1
//	  HTTPPort : 7890
//	  HTTPProxy : 127.0.0.1
//	  ...
//	}
func parseScutil(out string) sysConf {
	kv := map[string]string{}
	var except []string
	inExcept := false
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if inExcept {
			if line == "}" {
				inExcept = false
			} else if _, v, ok := strings.Cut(line, " : "); ok {
				except = append(except, strings.TrimSpace(v))
			}
			continue
		}
		k, v, ok := strings.Cut(line, " : ")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if k == "ExceptionsList" {
			inExcept = true
			continue
		}
		kv[k] = v
	}
	server := func(prefix, scheme string) *url.URL {
		if kv[prefix+"Enable"] != "1" || kv[prefix+"Proxy"] == "" {
			return nil
		}
		port := kv[prefix+"Port"]
		if _, err := strconv.Atoi(port); err != nil {
			return nil
		}
		return &url.URL{Scheme: scheme, Host: net.JoinHostPort(kv[prefix+"Proxy"], port)}
	}
	c := sysConf{HTTP: server("HTTP", "http"), HTTPS: server("HTTPS", "http"), SOCKS: server("SOCKS", "socks5"),
		Except: except, Simple: kv["ExcludeSimpleHostnames"] == "1"}
	if kv["ProxyAutoConfigEnable"] == "1" {
		c.PAC = kv["ProxyAutoConfigURLString"]
		if c.PAC == "" {
			c.PAC = "(script)"
		}
	}
	if kv["ProxyAutoDiscoveryEnable"] == "1" && c.PAC == "" {
		c.PAC = "(auto discovery)"
	}
	return c
}

// parseWinProxy reads Windows' ProxyServer and ProxyOverride: "host:port"
// for every scheme, or "http=host:port;https=host:port;socks=host:port".
func parseWinProxy(server, override string) sysConf {
	entry := func(s, scheme string) *url.URL {
		s = strings.TrimSpace(s)
		if s == "" {
			return nil
		}
		if !strings.Contains(s, "://") {
			s = scheme + "://" + s
		}
		u, err := ParseURL(s)
		if err != nil {
			return nil
		}
		return u
	}
	var c sysConf
	split := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == ' ' })
	}
	for _, e := range split(server) {
		k, v, ok := strings.Cut(e, "=")
		if !ok {
			if c.HTTP == nil {
				c.HTTP = entry(e, "http")
				c.HTTPS = c.HTTP
			}
			continue
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "http":
			c.HTTP = entry(v, "http")
		case "https":
			c.HTTPS = entry(v, "http")
		case "socks":
			c.SOCKS = entry(v, "socks5")
		}
	}
	c.Except = split(override)
	return c
}
