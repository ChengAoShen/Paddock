package netproxy

import (
	"slices"
	"strings"
)

// ChildEnv is the proxy environment of a program Paddock starts, as
// "NAME=value" lines to use in place of every inherited proxy variable
// (Names; see Apply): the proxy in effect under HTTPS_PROXY, HTTP_PROXY
// and ALL_PROXY (both cases), none when there is none, and always a
// NO_PROXY with loopback, hosts (the Hub's address, as a URL or host) and
// the no-proxy list, so the program reaches Paddock's gateway directly.
func ChildEnv(hosts ...string) []string {
	st := current()
	switch st.s.Mode {
	case ModeOff:
		return childEnv(nil, nil, st.s.NoProxy, hosts)
	case ModeCustom:
		return childEnv(map[string]string{"": st.custom.String()}, nil, st.s.NoProxy, hosts)
	}
	if envSet() {
		// The environment's own, as it is (it may name a proxy per scheme).
		given := map[string]string{}
		for _, n := range proxyNames {
			if v := getenv(strings.ToUpper(n)); v != "" {
				given[strings.ToUpper(n)] = v
			}
		}
		return childEnv(given, strings.Split(getenv("NO_PROXY"), ","), st.s.NoProxy, hosts)
	}
	if p, _ := forURL(st, probeURL); p != nil {
		return childEnv(map[string]string{"": p.String()}, nil, st.s.NoProxy, hosts)
	}
	return childEnv(nil, nil, st.s.NoProxy, hosts)
}

// EnvFor is ChildEnv for a proxy of one's own (a provider's "proxy"):
// "direct" or "none" for no proxy.
func EnvFor(proxy string, hosts ...string) []string {
	switch strings.ToLower(strings.TrimSpace(proxy)) {
	case "":
		return ChildEnv(hosts...)
	case "direct", "none":
		return childEnv(nil, nil, current().s.NoProxy, hosts)
	}
	return childEnv(map[string]string{"": proxy}, nil, current().s.NoProxy, hosts)
}

// childEnv writes the lines: proxies by upper-case name ("" for all of
// them), and NO_PROXY's parts.
func childEnv(proxies map[string]string, inherited, list, hosts []string) []string {
	var out []string
	for _, n := range proxyNames {
		up := strings.ToUpper(n)
		v := proxies[up]
		if v == "" {
			v = proxies[""]
		}
		if v != "" {
			out = append(out, n+"="+v)
		}
	}
	no := []string{"127.0.0.1", "localhost", "::1"}
	add := func(h string) {
		if h = strings.TrimSpace(h); h != "" && !slices.Contains(no, h) {
			no = append(no, h)
		}
	}
	for _, h := range hosts {
		add(hostOf(h))
	}
	for _, h := range append(append([]string(nil), list...), inherited...) {
		add(h)
	}
	v := strings.Join(no, ",")
	return append(out, "NO_PROXY="+v, "no_proxy="+v)
}

// Strip is env without its proxy variables.
func Strip(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if k, _, _ := strings.Cut(kv, "="); !slices.Contains(Names, k) {
			out = append(out, kv)
		}
	}
	return out
}

// Apply is env with its proxy variables replaced by ChildEnv(hosts...).
func Apply(env []string, hosts ...string) []string {
	return append(Strip(env), ChildEnv(hosts...)...)
}

// ChromeArgs are a Chrome's command-line flags for the setting: none for
// the system's (Chrome reads the OS's itself), --no-proxy-server, or
// --proxy-server with the no-proxy list (Chrome asks for a password
// itself: it takes none on its command line).
func ChromeArgs() []string {
	st := current()
	switch st.s.Mode {
	case ModeOff:
		return []string{"--no-proxy-server"}
	case ModeCustom:
		p := *st.custom
		p.User = nil
		args := []string{"--proxy-server=" + p.String()}
		if len(st.s.NoProxy) > 0 {
			args = append(args, "--proxy-bypass-list="+strings.Join(st.s.NoProxy, ";"))
		}
		return args
	}
	return nil
}
