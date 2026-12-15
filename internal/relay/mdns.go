package relay

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/ipv4"
)

// A minimal mDNS / DNS-SD responder and browser (RFC 6762, 6763) for one
// service type, enough for a phone or laptop on the same network to find
// its Hub without typing an address. Discovery is only a hint: whatever
// answers must still complete the Noise handshake with the Hub key pinned
// at pairing, so a spoofed answer can at worst waste a connection attempt.

// ServiceType is the DNS-SD service the Hub advertises.
const ServiceType = "_paddock._tcp.local."

var mdnsGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// instanceName names a Hub's service by the first five bytes of
// SHA-256(hubID): of its pin, so a phone holding only a short pairing code
// can look for it too.
func instanceName(hubID string) string {
	sum := sha256.Sum256([]byte(hubID))
	return pinInstance(sum[:])
}

func pinInstance(pin []byte) string { return "paddock-" + hex.EncodeToString(pin[:5]) }

func multicastInterfaces() []net.Interface {
	ifs, _ := net.Interfaces()
	var out []net.Interface
	for _, ifi := range ifs {
		if ifi.Flags&net.FlagUp != 0 && ifi.Flags&net.FlagMulticast != 0 {
			out = append(out, ifi)
		}
	}
	return out
}

func localIPv4s() []net.IP {
	var out []net.IP
	for _, ifi := range multicastInterfaces() {
		addrs, _ := ifi.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				if ip4 := n.IP.To4(); ip4 != nil && !ip4.IsLoopback() {
					out = append(out, ip4)
				}
			}
		}
	}
	return out
}

// Advertiser answers mDNS queries for the Hub until closed.
//
// It answers only Paddock's own names: the service type and its instance.
// The host name it puts in the SRV record (paddock-xxxx.local.) travels as
// extra records in those answers and is never answered on its own. As
// RFC 6762 asks, a multicast answer goes out on the interface the query came
// in on, at most once a second per interface, and not at all when the asker
// already lists our answer (known-answer suppression). A question that asks
// for a unicast reply, or comes from a port other than 5353, gets one.
type Advertiser struct {
	conn     *net.UDPConn
	pc       *ipv4.PacketConn
	hubID    string
	port     int
	instance string
	once     sync.Once

	mu   sync.Mutex
	last map[int]time.Time // interface index → last multicast answer
	now  func() time.Time
}

// mdnsTTL is how long askers may cache the answers, in seconds.
const mdnsTTL = 120

// mdnsEvery is the least time between two multicast answers on one
// interface (RFC 6762 §6).
const mdnsEvery = time.Second

// Advertise starts answering for hubID at port on every multicast interface.
func Advertise(hubID string, port int) (*Advertiser, error) {
	conn, err := net.ListenMulticastUDP("udp4", nil, mdnsGroup)
	if err != nil {
		return nil, err
	}
	pc := ipv4.NewPacketConn(conn)
	for _, ifi := range multicastInterfaces() {
		_ = pc.JoinGroup(&ifi, &net.UDPAddr{IP: mdnsGroup.IP})
	}
	_ = pc.SetMulticastLoopback(true)
	_ = pc.SetControlMessage(ipv4.FlagInterface, true)
	a := &Advertiser{conn: conn, pc: pc, hubID: hubID, port: port, instance: instanceName(hubID),
		last: map[int]time.Time{}, now: time.Now}
	go a.serve()
	a.announce()
	return a, nil
}

// Close stops advertising.
func (a *Advertiser) Close() error {
	var err error
	a.once.Do(func() { err = a.conn.Close() })
	return err
}

func (a *Advertiser) names() (svc, inst, host dnsmessage.Name) {
	svc = dnsmessage.MustNewName(ServiceType)
	inst = dnsmessage.MustNewName(a.instance + "." + ServiceType)
	host = dnsmessage.MustNewName(a.instance + ".local.")
	return
}

// announce sends an unsolicited answer so browsers already waiting see us.
func (a *Advertiser) announce() {
	for _, ifi := range multicastInterfaces() {
		if b, err := a.response(0, nil, ifaceIPv4s(&ifi)); err == nil && a.pc.SetMulticastInterface(&ifi) == nil {
			a.mu.Lock()
			a.last[ifi.Index] = a.now()
			a.mu.Unlock()
			_, _ = a.conn.WriteToUDP(b, mdnsGroup)
		}
	}
}

// ifaceIPv4s lists the IPv4 addresses of one interface (all of them when
// ifi is nil), loopback left out.
func ifaceIPv4s(ifi *net.Interface) []net.IP {
	if ifi == nil {
		return localIPv4s()
	}
	var out []net.IP
	addrs, _ := ifi.Addrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if ip4 := n.IP.To4(); ip4 != nil && !ip4.IsLoopback() {
				out = append(out, ip4)
			}
		}
	}
	return out
}

func (a *Advertiser) response(id uint16, q []dnsmessage.Question, ips []net.IP) ([]byte, error) {
	svc, inst, host := a.names()
	hdr := dnsmessage.ResourceHeader{Class: dnsmessage.ClassINET | 1<<15, TTL: mdnsTTL} // cache-flush bit
	bld := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: id, Response: true, Authoritative: true})
	bld.EnableCompression()
	if err := bld.StartQuestions(); err != nil {
		return nil, err
	}
	for _, x := range q {
		if err := bld.Question(x); err != nil {
			return nil, err
		}
	}
	if err := bld.StartAnswers(); err != nil {
		return nil, err
	}
	h := hdr
	h.Name, h.Class = svc, dnsmessage.ClassINET // shared record: no cache-flush
	if err := bld.PTRResource(h, dnsmessage.PTRResource{PTR: inst}); err != nil {
		return nil, err
	}
	h = hdr
	h.Name = inst
	if err := bld.SRVResource(h, dnsmessage.SRVResource{Target: host, Port: uint16(a.port)}); err != nil {
		return nil, err
	}
	if err := bld.TXTResource(h, dnsmessage.TXTResource{TXT: []string{"id=" + a.hubID, "v=1"}}); err != nil {
		return nil, err
	}
	h.Name = host
	for _, ip := range ips {
		var v [4]byte
		copy(v[:], ip.To4())
		if err := bld.AResource(h, dnsmessage.AResource{A: v}); err != nil {
			return nil, err
		}
	}
	return bld.Finish()
}

// A reply is what serve decided to do with one query.
type reply int

const (
	replyNone      reply = iota
	replyUnicast         // to the asker only (legacy port, or the QU bit)
	replyMulticast       // to the group, on the interface it came in on
)

// decide reads one packet and says how to answer it. It answers only
// questions for the service type or our instance, skips a query whose
// known answers already hold our PTR record with at least half its TTL
// left, and keeps multicast answers at least mdnsEvery apart per
// interface (ifindex). The returned questions are the ones to echo in a
// unicast reply.
func (a *Advertiser) decide(pkt []byte, fromPort, ifindex int) (reply, uint16, []dnsmessage.Question) {
	svc, inst, _ := a.names()
	var p dnsmessage.Parser
	hdr, err := p.Start(pkt)
	if err != nil || hdr.Response {
		return replyNone, 0, nil
	}
	qs, err := p.AllQuestions()
	if err != nil {
		return replyNone, 0, nil
	}
	svcName, instName := strings.ToLower(svc.String()), strings.ToLower(inst.String())
	var ours []dnsmessage.Question
	unicast := fromPort != mdnsGroup.Port
	for _, q := range qs {
		name := strings.ToLower(q.Name.String())
		switch {
		case name == svcName && (q.Type == dnsmessage.TypePTR || q.Type == dnsmessage.TypeALL):
		case name == instName && (q.Type == dnsmessage.TypeSRV || q.Type == dnsmessage.TypeTXT || q.Type == dnsmessage.TypeALL):
		default:
			continue
		}
		ours = append(ours, q)
		if q.Class&(1<<15) != 0 {
			unicast = true // QU: the asker wants a unicast reply
		}
	}
	if len(ours) == 0 {
		return replyNone, 0, nil
	}
	if a.knownAnswer(&p, svcName, instName) {
		return replyNone, 0, nil
	}
	if unicast {
		return replyUnicast, hdr.ID, ours
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	if t, ok := a.last[ifindex]; ok && now.Sub(t) < mdnsEvery {
		return replyNone, 0, nil
	}
	a.last[ifindex] = now
	return replyMulticast, 0, nil
}

// knownAnswer reports whether the query's answer section already holds
// our PTR record with at least half its TTL left (RFC 6762 §7.1).
func (a *Advertiser) knownAnswer(p *dnsmessage.Parser, svcName, instName string) bool {
	for {
		h, err := p.AnswerHeader()
		if err != nil {
			return false
		}
		if h.Type != dnsmessage.TypePTR || strings.ToLower(h.Name.String()) != svcName {
			_ = p.SkipAnswer()
			continue
		}
		r, err := p.PTRResource()
		if err != nil {
			return false
		}
		if strings.ToLower(r.PTR.String()) == instName && h.TTL >= mdnsTTL/2 {
			return true
		}
	}
}

func (a *Advertiser) serve() {
	buf := make([]byte, 9000)
	for {
		n, cm, src, err := a.pc.ReadFrom(buf)
		if err != nil {
			return
		}
		from, ok := src.(*net.UDPAddr)
		if !ok {
			continue
		}
		ifindex := 0
		if cm != nil {
			ifindex = cm.IfIndex
		}
		what, id, qs := a.decide(buf[:n], from.Port, ifindex)
		if what == replyNone {
			continue
		}
		var ifi *net.Interface
		if ifindex > 0 {
			ifi, _ = net.InterfaceByIndex(ifindex)
		}
		ips := ifaceIPv4s(ifi)
		switch what {
		case replyUnicast:
			// Legacy unicast (RFC 6762 §6.7) echoes the ID and question;
			// a QU reply from port 5353 may too.
			if b, err := a.response(id, qs, ips); err == nil {
				_, _ = a.conn.WriteToUDP(b, from)
			}
		case replyMulticast:
			b, err := a.response(0, nil, ips)
			if err != nil {
				continue
			}
			if ifi != nil {
				if a.pc.SetMulticastInterface(ifi) != nil {
					continue
				}
			}
			_, _ = a.conn.WriteToUDP(b, mdnsGroup)
		}
	}
}

// Browse asks the local network for the Hub with hubID and returns the
// host:port addresses that answered, waiting at most until ctx ends (it
// returns early, shortly after the first answer).
func Browse(ctx context.Context, hubID string) ([]string, error) {
	return browse(ctx, instanceName(hubID), func(id string) bool { return id == hubID })
}

// BrowsePin is Browse for a Hub known by its pin (SHA-256 of its ID,
// truncated: pairing.HubPin), as a short pairing code gives it.
func BrowsePin(ctx context.Context, pin []byte) ([]string, error) {
	if len(pin) < 5 {
		return nil, errors.New("mdns: short pin")
	}
	return browse(ctx, pinInstance(pin), func(id string) bool {
		sum := sha256.Sum256([]byte(id))
		return bytes.HasPrefix(sum[:], pin)
	})
}

func browse(ctx context.Context, want string, match func(id string) bool) ([]string, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	pc := ipv4.NewPacketConn(conn)
	bld := dnsmessage.NewBuilder(nil, dnsmessage.Header{ID: uint16(time.Now().UnixNano())})
	_ = bld.StartQuestions()
	_ = bld.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(ServiceType), Type: dnsmessage.TypePTR, Class: dnsmessage.ClassINET})
	q, err := bld.Finish()
	if err != nil {
		return nil, err
	}
	sent := false
	for _, ifi := range multicastInterfaces() {
		if pc.SetMulticastInterface(&ifi) == nil {
			if _, err := conn.WriteToUDP(q, mdnsGroup); err == nil {
				sent = true
			}
		}
	}
	if !sent {
		return nil, errors.New("mdns: no multicast interface")
	}
	found := map[string]bool{}
	var out []string
	buf := make([]byte, 9000)
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(time.Second)
	}
	for {
		_ = conn.SetReadDeadline(deadline)
		n, src, err := conn.ReadFromUDP(buf)
		if err != nil {
			break
		}
		port, idOK := parseAnswer(buf[:n], want, match)
		if !idOK || port == 0 {
			continue
		}
		addr := net.JoinHostPort(src.IP.String(), strconv.Itoa(port))
		if !found[addr] {
			found[addr] = true
			out = append(out, addr)
			// Give other interfaces a moment, then stop.
			if d := time.Now().Add(150 * time.Millisecond); d.Before(deadline) {
				deadline = d
			}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("mdns: hub not found on the local network")
	}
	return out, nil
}

// parseAnswer reads the SRV port and checks the TXT id of instance.
func parseAnswer(b []byte, instance string, match func(id string) bool) (port int, ok bool) {
	var p dnsmessage.Parser
	hdr, err := p.Start(b)
	if err != nil || !hdr.Response {
		return 0, false
	}
	_ = p.SkipAllQuestions()
	prefix := strings.ToLower(instance + ".")
	for {
		h, err := p.AnswerHeader()
		if err != nil {
			break
		}
		name := strings.ToLower(h.Name.String())
		switch {
		case h.Type == dnsmessage.TypeSRV && strings.HasPrefix(name, prefix):
			r, err := p.SRVResource()
			if err != nil {
				return 0, false
			}
			port = int(r.Port)
		case h.Type == dnsmessage.TypeTXT && strings.HasPrefix(name, prefix):
			r, err := p.TXTResource()
			if err != nil {
				return 0, false
			}
			for _, t := range r.TXT {
				if id, isID := strings.CutPrefix(t, "id="); isID && match(id) {
					ok = true
				}
			}
		default:
			_ = p.SkipAnswer()
		}
	}
	return port, ok
}
