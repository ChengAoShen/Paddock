package providers

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Per-provider outbound proxies. Each distinct proxy setting gets one
// client, shared by every provider that names it, so connections pool.

var (
	clientsMu sync.Mutex
	clients   = map[string]*http.Client{}
)

// ClientFor returns the HTTP client for a provider's proxy setting: "" is
// this machine's network proxy setting (HTTPClient, netproxy), "direct" or "none" no proxy, else
// an http://, https:// or socks5:// URL.
func ClientFor(proxy string) (*http.Client, error) {
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		return HTTPClient, nil
	}
	clientsMu.Lock()
	defer clientsMu.Unlock()
	if c, ok := clients[proxy]; ok {
		return c, nil
	}
	var pf func(*http.Request) (*url.URL, error)
	switch strings.ToLower(proxy) {
	case "direct", "none":
	default:
		u, err := url.Parse(proxy)
		if err != nil || u.Host == "" {
			return nil, fmt.Errorf("proxy %q is not a URL", proxy)
		}
		switch u.Scheme {
		case "http", "https", "socks5", "socks5h":
		default:
			return nil, fmt.Errorf("proxy %q: scheme must be http, https or socks5", proxy)
		}
		pf = http.ProxyURL(u)
	}
	c := streamClient(pf)
	clients[proxy] = c
	return c, nil
}

// streamClient is a provider client through proxy (nil: none). No overall
// timeout: streams are long.
func streamClient(proxy func(*http.Request) (*url.URL, error)) *http.Client {
	return &http.Client{Transport: &http.Transport{
		Proxy:                 proxy,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 5 * time.Minute,
		ForceAttemptHTTP2:     true,
	}}
}

// ClientOf is the client a provider's requests go through.
func ClientOf(p Provider) *http.Client {
	if c, ok := p.(interface{ Client() *http.Client }); ok && c.Client() != nil {
		return c.Client()
	}
	return HTTPClient
}
