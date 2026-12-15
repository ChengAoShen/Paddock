package client

import (
	"net"
	"net/url"
	"runtime"
)

// noHostName is this device's name when the system gives none (a
// phone's): "This Mac" only on a Mac.
func noHostName() string {
	if runtime.GOOS == "darwin" {
		return "This Mac"
	}
	return "This device"
}

// hubAddress is the Hub machine's address for the device list when no
// node list says it: the loopback when the Hub is this machine; else the
// host the app reaches it at, or "" when that is a loopback end of a
// relay or a tunnel (it is not the Hub's address).
func hubAddress(kind, base string) string {
	if kind != "hub" {
		return "127.0.0.1"
	}
	u, err := url.Parse(base)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); host == "localhost" || ip != nil && ip.IsLoopback() {
		return ""
	}
	return host
}
