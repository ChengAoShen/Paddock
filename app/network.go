package main

import (
	"net/http"
	"net/url"

	sysproxy "github.com/egoist/mygo/netproxy"

	"paddock/internal/netproxy"
)

// The proxy setting's "follow the system" asks the toolkit, which reads
// the OS's own answer for each address (CFNetwork, WinHTTP, GIO) and runs
// PAC files; without it (the CLI) Paddock reads the OS's static setting.
func init() {
	netproxy.UseSystem(func(u *url.URL) *url.URL {
		p, _ := sysproxy.Proxy(&http.Request{URL: u})
		return p
	})
}
