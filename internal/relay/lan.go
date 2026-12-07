package relay

import (
	"context"
	"net"
	"strconv"
	"time"

	"paddock/internal/secure"
)

// DefaultLANPort is where the Hub listens for devices on the local network
// and private networks.
const DefaultLANPort = 3537

// LANListener accepts device connections over TCP (length-framed Noise)
// and advertises itself with mDNS.
type LANListener struct {
	ln  net.Listener
	adv *Advertiser
}

// ListenLAN listens on addr (e.g. ":3537").
func ListenLAN(addr string) (*LANListener, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	return &LANListener{ln: ln}, nil
}

// Advertise announces the listener over mDNS as hubID's Hub. Failing to
// advertise is not fatal: devices fall back to known addresses.
func (l *LANListener) Advertise(hubID string) error {
	adv, err := Advertise(hubID, l.Port())
	if err != nil {
		return err
	}
	l.adv = adv
	return nil
}

// Port is the TCP port listened on.
func (l *LANListener) Port() int { return l.ln.Addr().(*net.TCPAddr).Port }

// Addr is the listening address.
func (l *LANListener) Addr() net.Addr { return l.ln.Addr() }

// Accept returns the next connection and where it came from.
func (l *LANListener) Accept() (secure.MsgConn, net.Addr, error) {
	c, err := l.ln.Accept()
	if err != nil {
		return nil, nil, err
	}
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetKeepAlivePeriod(30 * time.Second)
		_ = tc.SetNoDelay(true)
	}
	return secure.Stream(c), c.RemoteAddr(), nil
}

// Close stops listening and advertising.
func (l *LANListener) Close() error {
	if l.adv != nil {
		l.adv.Close()
	}
	return l.ln.Close()
}

// DialDirect connects to a Hub at host:port.
func DialDirect(ctx context.Context, addr string) (secure.MsgConn, error) {
	d := net.Dialer{KeepAlive: 30 * time.Second}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	return secure.Stream(c), nil
}

// Addresses lists host:port pairs a device may use to reach this machine
// directly: LAN addresses and private-network (Tailscale, ZeroTier, …)
// addresses, private and CGNAT ranges first.
func Addresses(port int) []string {
	var lan, other []string
	ifs, _ := net.Interfaces()
	for _, ifi := range ifs {
		if ifi.Flags&net.FlagUp == 0 || ifi.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := ifi.Addrs()
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := n.IP
			if ip.IsLinkLocalUnicast() || ip.IsLoopback() {
				continue
			}
			hp := net.JoinHostPort(ip.String(), strconv.Itoa(port))
			if ip4 := ip.To4(); ip4 != nil && (ip4.IsPrivate() || isCGNAT(ip4)) {
				lan = append(lan, hp)
			} else if ip.IsPrivate() || ip.To4() != nil {
				other = append(other, hp)
			}
		}
	}
	return append(lan, other...)
}

// isCGNAT reports 100.64.0.0/10, the range Tailscale uses.
func isCGNAT(ip net.IP) bool { return ip[0] == 100 && ip[1]&0xc0 == 64 }

// RouteFor names how an address is reached, for display.
func RouteFor(addr string) Route {
	host, _, _ := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	if ip == nil {
		return RouteDirect
	}
	if ip4 := ip.To4(); ip4 != nil && isCGNAT(ip4) {
		return RoutePrivate
	}
	if ip.IsPrivate() || ip.IsLoopback() {
		return RouteLAN
	}
	return RouteDirect
}
