package providers

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"paddock/internal/netproxy"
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

// headerWait is how long a vendor is given to begin answering (magpie's
// upstreamHeaderWait).
var headerWait = 10 * time.Minute

// uploadBytes is the body size from which a request may still be being
// written when the health ping is due: on an uplink under about 3KB/s the
// ping's answer comes only after the body's last byte (magpie #3909).
var uploadBytes int64 = 64 << 10

// slowFor is how long, after a large body's connection was dropped for a
// lost ping, the large bodies after it go without the ping.
var slowFor = 30 * time.Minute

// uploadStall is how long a write may put no bytes on its connection
// before it is given up on, where no ping watches.
var uploadStall = time.Minute

// streamClient is a provider client through proxy (nil: none). No overall
// timeout: streams are long. A silent HTTP/2 connection is pinged and
// dropped (netproxy.CalmHTTP2), so after Wi-Fi changes or sleep a request
// fails in about 20s and routing moves on, instead of waiting for headers.
// As magpie's vendorTransport/drawsApart.
func streamClient(proxy func(*http.Request) (*url.URL, error)) *http.Client {
	any := plainTransport(proxy)
	_ = netproxy.CalmHTTP2(any)
	uploads := plainTransport(proxy)
	uploads.HTTP2 = &http.HTTP2Config{WriteByteTimeout: uploadStall}
	return &http.Client{Transport: &uploadSplit{any: any, uploads: uploads}}
}

func plainTransport(proxy func(*http.Request) (*url.URL, error)) *http.Transport {
	return &http.Transport{
		Proxy:                 proxy,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: headerWait,
		TLSHandshakeTimeout:   30 * time.Second,
		ForceAttemptHTTP2:     true,
	}
}

// uploadSplit sends every request through any (pinged), but a large body
// whose connection was dropped for a lost ping is sent once more through
// uploads (no ping, a write that moves no bytes ends it), and large bodies
// go there first until slowFor has passed: the body may still have been on
// its way on a slow uplink (magpie's drawsApart).
type uploadSplit struct {
	any, uploads *http.Transport
	slow         atomic.Int64 // when the uplink was last found slow, Unix ns
}

func (t *uploadSplit) RoundTrip(r *http.Request) (*http.Response, error) {
	big := r.Body != nil && r.Body != http.NoBody && (r.ContentLength < 0 || r.ContentLength >= uploadBytes)
	if !big {
		return t.any.RoundTrip(r)
	}
	if s := t.slow.Load(); s != 0 && time.Since(time.Unix(0, s)) < slowFor {
		return t.uploads.RoundTrip(r)
	}
	res, err := t.any.RoundTrip(r)
	if err == nil || !netproxy.LostPing(err) || r.GetBody == nil || r.Context().Err() != nil {
		return res, err
	}
	body, gerr := r.GetBody()
	if gerr != nil {
		return nil, err
	}
	t.slow.Store(time.Now().UnixNano())
	again := r.Clone(r.Context())
	again.Body = body
	return t.uploads.RoundTrip(again)
}

// CloseIdleConnections closes both transports' idle connections.
func (t *uploadSplit) CloseIdleConnections() {
	t.any.CloseIdleConnections()
	t.uploads.CloseIdleConnections()
}

// transport is the pinged transport (tests, proxy checks).
func (t *uploadSplit) transport() *http.Transport { return t.any }

// ClientOf is the client a provider's requests go through.
func ClientOf(p Provider) *http.Client {
	if c, ok := p.(interface{ Client() *http.Client }); ok && c.Client() != nil {
		return c.Client()
	}
	return HTTPClient
}
