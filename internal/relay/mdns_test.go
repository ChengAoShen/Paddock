package relay

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func TestMDNSAdvertiseBrowse(t *testing.T) {
	hubID := "test-hub-" + time.Now().Format("150405.000000")
	adv, err := Advertise(hubID, 45678)
	if err != nil {
		t.Skipf("multicast unavailable: %v", err)
	}
	defer adv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	addrs, err := Browse(ctx, hubID)
	if err != nil {
		if len(localIPv4s()) == 0 {
			t.Skipf("no LAN interface: %v", err)
		}
		t.Fatal(err)
	}
	if !strings.HasSuffix(addrs[0], ":45678") {
		t.Fatalf("addrs %v", addrs)
	}
	// Another hub's ID does not match.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel2()
	if a, err := Browse(ctx2, "someone-else"); err == nil {
		t.Fatalf("found a hub that is not there: %v", a)
	}
}

// query builds an mDNS query for name/type; qu sets the unicast-response
// bit; known adds our PTR record as a known answer with that TTL.
func query(t *testing.T, name string, typ dnsmessage.Type, qu bool, known *dnsmessage.Name, ttl uint32) []byte {
	t.Helper()
	b := dnsmessage.NewBuilder(nil, dnsmessage.Header{})
	_ = b.StartQuestions()
	class := dnsmessage.ClassINET
	if qu {
		class |= 1 << 15
	}
	_ = b.Question(dnsmessage.Question{Name: dnsmessage.MustNewName(name), Type: typ, Class: class})
	if known != nil {
		_ = b.StartAnswers()
		_ = b.PTRResource(dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName(name), Class: dnsmessage.ClassINET, TTL: ttl}, dnsmessage.PTRResource{PTR: *known})
	}
	out, err := b.Finish()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func testAdvertiser() *Advertiser {
	now := time.Unix(1000, 0)
	a := &Advertiser{hubID: "hub-x", port: 3537, instance: instanceName("hub-x"), last: map[int]time.Time{}}
	a.now = func() time.Time { return now }
	return a
}

// The responder answers only Paddock's service and instance, never its
// host name or other names, and multicasts at most once a second per
// interface.
func TestMDNSDecide(t *testing.T) {
	a := testAdvertiser()
	clock := time.Unix(1000, 0)
	a.now = func() time.Time { return clock }
	_, inst, host := a.names()
	const mport = 5353

	if r, _, _ := a.decide(query(t, host.String(), dnsmessage.TypeA, false, nil, 0), mport, 1); r != replyNone {
		t.Fatalf("answered the host name: %v", r)
	}
	if r, _, _ := a.decide(query(t, "ChengAos-Mac-Mini.local.", dnsmessage.TypeA, false, nil, 0), mport, 1); r != replyNone {
		t.Fatalf("answered another name: %v", r)
	}
	if r, _, _ := a.decide(query(t, "_airplay._tcp.local.", dnsmessage.TypePTR, false, nil, 0), mport, 1); r != replyNone {
		t.Fatalf("answered another service: %v", r)
	}
	if r, _, _ := a.decide(query(t, ServiceType, dnsmessage.TypePTR, false, nil, 0), mport, 1); r != replyMulticast {
		t.Fatalf("service query: %v", r)
	}
	// A second query within the second, on the same interface: no answer.
	clock = clock.Add(400 * time.Millisecond)
	if r, _, _ := a.decide(query(t, inst.String(), dnsmessage.TypeSRV, false, nil, 0), mport, 1); r != replyNone {
		t.Fatalf("multicast twice within a second: %v", r)
	}
	// Another interface has its own budget.
	if r, _, _ := a.decide(query(t, ServiceType, dnsmessage.TypePTR, false, nil, 0), mport, 2); r != replyMulticast {
		t.Fatalf("other interface: %v", r)
	}
	clock = clock.Add(time.Second)
	if r, _, _ := a.decide(query(t, inst.String(), dnsmessage.TypeTXT, false, nil, 0), mport, 1); r != replyMulticast {
		t.Fatalf("after a second: %v", r)
	}
	clock = clock.Add(2 * time.Second)
	// Known-answer suppression: the asker holds our record with enough TTL.
	if r, _, _ := a.decide(query(t, ServiceType, dnsmessage.TypePTR, false, &inst, mdnsTTL), mport, 1); r != replyNone {
		t.Fatalf("known answer not suppressed: %v", r)
	}
	// An almost expired known answer is refreshed.
	if r, _, _ := a.decide(query(t, ServiceType, dnsmessage.TypePTR, false, &inst, 10), mport, 1); r != replyMulticast {
		t.Fatalf("stale known answer: %v", r)
	}
	// QU bit and legacy port: unicast, not rate limited, ID echoed.
	if r, _, qs := a.decide(query(t, ServiceType, dnsmessage.TypePTR, true, nil, 0), mport, 1); r != replyUnicast || len(qs) != 1 {
		t.Fatalf("QU query: %v %v", r, qs)
	}
	if r, _, _ := a.decide(query(t, ServiceType, dnsmessage.TypePTR, false, nil, 0), 54321, 1); r != replyUnicast {
		t.Fatalf("legacy query: %v", r)
	}
}

// A response carries only the addresses it is given (the asking
// interface's), and still parses for the browser.
func TestMDNSResponseAddrs(t *testing.T) {
	a := testAdvertiser()
	b, err := a.response(0, nil, []net.IP{net.IPv4(192, 168, 1, 7)})
	if err != nil {
		t.Fatal(err)
	}
	port, ok := parseAnswer(b, a.instance, func(id string) bool { return id == "hub-x" })
	if !ok || port != 3537 {
		t.Fatalf("parse: %d %v", port, ok)
	}
	var p dnsmessage.Parser
	_, _ = p.Start(b)
	_ = p.SkipAllQuestions()
	as := 0
	for {
		h, err := p.AnswerHeader()
		if err != nil {
			break
		}
		if h.Type == dnsmessage.TypeA {
			as++
		}
		_ = p.SkipAnswer()
	}
	if as != 1 {
		t.Fatalf("%d A records, want 1", as)
	}
}
