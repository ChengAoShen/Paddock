package team

import (
	"net"
	"sync"

	"paddock/internal/changed"
)

// The team Hubs this process serves, by agentd's address. Parts of the
// Hub assembled in one process (internal/localhost: the desktop app,
// `paddock hub --all`) reach the team layer here, in-process, rather than
// over loopback HTTP to their own API; a part whose agentd runs in
// another process finds none and uses the API.
var (
	localMu sync.Mutex
	local   = map[string]*Hub{}
	// LocalChanged is notified when a Hub is registered or leaves.
	LocalChanged changed.Signal
)

// localKey is addr with a loopback or unspecified host as 127.0.0.1, so
// ":3536", "localhost:3536" and "127.0.0.1:3536" are one key.
func localKey(addr string) string {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	ip := net.ParseIP(host)
	if host == "" || host == "localhost" || ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, port)
}

// Register records that h is the team layer of the agentd served at
// addr in this process; the returned function takes it back.
func Register(addr string, h *Hub) func() {
	k := localKey(addr)
	localMu.Lock()
	local[k] = h
	localMu.Unlock()
	LocalChanged.Notify()
	return func() {
		localMu.Lock()
		if local[k] == h {
			delete(local, k)
		}
		localMu.Unlock()
		LocalChanged.Notify()
	}
}

// Local is the team Hub of the agentd at addr when this process serves
// it, else nil.
func Local(addr string) *Hub {
	localMu.Lock()
	defer localMu.Unlock()
	return local[localKey(addr)]
}
