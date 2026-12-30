package netproxy

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeHTTPProxy answers plain requests itself and tunnels CONNECTs to
// the address its names map to (host names that resolve nowhere else).
type fakeHTTPProxy struct {
	*httptest.Server
	mu    sync.Mutex
	seen  []string
	names map[string]string // "host:port" -> real address
	auth  string            // the Proxy-Authorization wanted, "" none
}

func newHTTPProxy(t *testing.T, names map[string]string) *fakeHTTPProxy {
	p := &fakeHTTPProxy{names: names}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		p.mu.Lock()
		p.seen = append(p.seen, r.Method+" "+host)
		p.mu.Unlock()
		if p.auth != "" && r.Header.Get("Proxy-Authorization") != p.auth {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		if r.Method != http.MethodConnect {
			io.WriteString(w, "via proxy "+r.URL.String())
			return
		}
		to, ok := p.names[host]
		if !ok {
			to = host
		}
		up, err := net.Dial("tcp", to)
		if err != nil {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.WriteHeader(http.StatusOK)
		c, buf, _ := w.(http.Hijacker).Hijack()
		go func() { io.Copy(up, buf); up.Close() }()
		io.Copy(c, up)
		c.Close()
	}))
	t.Cleanup(p.Close)
	return p
}

func (p *fakeHTTPProxy) saw() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.seen...)
}

// fakeSOCKS5 is a SOCKS5 proxy (user name and password when user is set)
// that maps names as fakeHTTPProxy does.
type fakeSOCKS5 struct {
	ln         net.Listener
	user, pass string
	names      map[string]string
	mu         sync.Mutex
	seen       []string
}

func newSOCKS5(t *testing.T, user, pass string, names map[string]string) *fakeSOCKS5 {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeSOCKS5{ln: ln, user: user, pass: pass, names: names}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func (s *fakeSOCKS5) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	hdr := make([]byte, 2)
	if _, err := io.ReadFull(r, hdr); err != nil {
		return
	}
	methods := make([]byte, hdr[1])
	io.ReadFull(r, methods)
	if s.user != "" {
		c.Write([]byte{5, 2})
		b := make([]byte, 2)
		io.ReadFull(r, b)
		u := make([]byte, b[1])
		io.ReadFull(r, u)
		l, _ := r.ReadByte()
		p := make([]byte, l)
		io.ReadFull(r, p)
		if string(u) != s.user || string(p) != s.pass {
			c.Write([]byte{1, 1})
			return
		}
		c.Write([]byte{1, 0})
	} else {
		c.Write([]byte{5, 0})
	}
	req := make([]byte, 4)
	io.ReadFull(r, req)
	var host string
	switch req[3] {
	case 1:
		b := make([]byte, 4)
		io.ReadFull(r, b)
		host = net.IP(b).String()
	case 3:
		l, _ := r.ReadByte()
		b := make([]byte, l)
		io.ReadFull(r, b)
		host = string(b)
	case 4:
		b := make([]byte, 16)
		io.ReadFull(r, b)
		host = net.IP(b).String()
	}
	pb := make([]byte, 2)
	io.ReadFull(r, pb)
	addr := net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(pb))))
	s.mu.Lock()
	s.seen = append(s.seen, addr)
	s.mu.Unlock()
	to, ok := s.names[addr]
	if !ok {
		to = addr
	}
	up, err := net.Dial("tcp", to)
	if err != nil {
		c.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer up.Close()
	c.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	go func() { io.Copy(up, r); up.Close() }()
	io.Copy(c, up)
}

func (s *fakeSOCKS5) saw() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.seen...)
}

// useHome points the package at a fresh home and clears the
// environment's proxy variables.
func useHome(t *testing.T) string {
	home := t.TempDir()
	for _, n := range Names {
		t.Setenv(n, "")
	}
	SetHome(home)
	readOS = func() sysConf { return sysConf{} }
	osCache.at = time.Time{}
	t.Cleanup(func() { SetHome(""); readOS = readSystem; osCache.at = time.Time{} })
	return home
}

func save(t *testing.T, home string, s Setting) {
	t.Helper()
	if err := Save(home, s); err != nil {
		t.Fatal(err)
	}
}

// insecure is a client through Transport that trusts test servers.
func insecure() *http.Client {
	tr := Transport().Clone()
	tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	tr.DisableKeepAlives = true
	return &http.Client{Transport: tr, Timeout: 5 * time.Second}
}

func get(t *testing.T, c *http.Client, u string) (string, error) {
	t.Helper()
	res, err := c.Get(u)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return string(b), nil
}

func TestHTTPProxy(t *testing.T) {
	home := useHome(t)
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "upstream") }))
	defer upstream.Close()
	px := newHTTPProxy(t, map[string]string{"vendor.test:443": upstream.Listener.Addr().String()})
	save(t, home, Setting{Mode: ModeCustom, URL: px.URL, NoProxy: []string{"skip.test"}})

	c := insecure()
	// a name only the proxy knows: it is reached through it
	if body, err := get(t, c, "https://vendor.test/v1"); err != nil || body != "upstream" {
		t.Fatalf("through the proxy: %q %v", body, err)
	}
	if body, err := get(t, c, "http://plain.test/x"); err != nil || !strings.HasPrefix(body, "via proxy") {
		t.Fatalf("plain http: %q %v", body, err)
	}
	// loopback is not
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "local") }))
	defer local.Close()
	if body, err := get(t, c, local.URL); err != nil || body != "local" {
		t.Fatalf("loopback: %q %v", body, err)
	}
	// nor the no-proxy list
	if p, _ := For(mustURL("https://api.skip.test/x")); p != nil {
		t.Fatalf("no-proxy host went to %v", p)
	}
	want := []string{"CONNECT vendor.test:443", "GET plain.test"}
	if got := px.saw(); !slices.Equal(got, want) {
		t.Fatalf("proxy saw %v, want %v", got, want)
	}
}

func TestSOCKS5ProxyWithPassword(t *testing.T) {
	home := useHome(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "upstream") }))
	defer upstream.Close()
	sx := newSOCKS5(t, "me", "s3cret!", map[string]string{"vendor.test:80": upstream.Listener.Addr().String()})
	save(t, home, Setting{Mode: ModeCustom, URL: "socks5://me:s3cret!@" + sx.ln.Addr().String()})
	if body, err := get(t, insecure(), "http://vendor.test/"); err != nil || body != "upstream" {
		t.Fatalf("through socks5: %q %v", body, err)
	}
	if got := sx.saw(); !slices.Equal(got, []string{"vendor.test:80"}) {
		t.Fatalf("socks5 saw %v", got)
	}
	// a wrong password: the error names no password
	save(t, home, Setting{Mode: ModeCustom, URL: "socks5://me:wrong-pw@" + sx.ln.Addr().String()})
	r := Probe(context.Background(), "http://vendor.test/")
	if r.OK() || strings.Contains(r.Err, "wrong-pw") || r.Why != "The proxy refused the user name or password" {
		t.Fatalf("probe with a wrong password: %+v", r)
	}
	if s := Now(); s.Proxy != "socks5://me:"+Hidden+"@"+sx.ln.Addr().String() || s.From != "custom" {
		t.Fatalf("status %+v", s)
	}
}

func TestSwitchAtRunTime(t *testing.T) {
	home := useHome(t)
	px := newHTTPProxy(t, nil)
	c := insecure()
	save(t, home, Setting{Mode: ModeCustom, URL: px.URL})
	get(t, c, "http://a.test/")
	save(t, home, Setting{Mode: ModeOff})
	if p, _ := For(mustURL("http://b.test/")); p != nil {
		t.Fatalf("off still uses %v", p)
	}
	// another process writes the file: read within a second or so
	b, _ := os.ReadFile(File(home))
	os.WriteFile(File(home), []byte(`{"mode":"custom","url":"`+px.URL+`"}`), 0o600)
	deadline := time.Now().Add(3 * time.Second)
	for Current().Mode != ModeCustom && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if Current().Mode != ModeCustom {
		t.Fatalf("the changed file was not read (was %s)", b)
	}
	get(t, c, "http://c.test/")
	if got := px.saw(); !slices.Equal(got, []string{"GET a.test", "GET c.test"}) {
		t.Fatalf("proxy saw %v", got)
	}
}

func TestOffIgnoresEnvironment(t *testing.T) {
	home := useHome(t)
	px := newHTTPProxy(t, nil)
	t.Setenv("HTTPS_PROXY", px.URL)
	t.Setenv("NO_PROXY", "inner.test")
	u := mustURL("https://vendor.test/")
	if p, _ := For(u); p == nil || p.Host != mustURL(px.URL).Host {
		t.Fatalf("system mode: environment's proxy not used: %v", p)
	}
	if p, _ := For(mustURL("https://x.inner.test/")); p != nil {
		t.Fatalf("NO_PROXY not honoured: %v", p)
	}
	if s := Now(); s.From != "env" {
		t.Fatalf("status %+v", s)
	}
	save(t, home, Setting{Mode: ModeOff})
	if p, _ := For(u); p != nil {
		t.Fatalf("off used %v", p)
	}
	env := Apply([]string{"PATH=/bin", "HTTPS_PROXY=" + px.URL, "https_proxy=" + px.URL})
	for _, kv := range env {
		if strings.Contains(strings.ToLower(kv), "https_proxy") {
			t.Fatalf("off left %s in a child's environment: %v", kv, env)
		}
	}
}

func TestSystemFromOS(t *testing.T) {
	useHome(t)
	readOS = func() sysConf {
		return parseScutil(scutilSample)
	}
	if p, _ := For(mustURL("https://api.openai.com/")); p == nil || p.String() != "http://127.0.0.1:7890" {
		t.Fatalf("https: %v", p)
	}
	for _, h := range []string{"https://printer.local/", "https://10.1.2.3/", "https://intranet/", "https://169.254.3.4/", "https://foo.corp.example/"} {
		if p, _ := For(mustURL(h)); p != nil {
			t.Errorf("%s went to %v", h, p)
		}
	}
	if s := Now(); s.From != "system" || s.Proxy != "http://127.0.0.1:7890" || !s.PAC {
		t.Fatalf("status %+v", s)
	}
	UseSystem(func(*url.URL) *url.URL { return nil })
	defer UseSystem(nil)
	if s := Now(); s.PAC || s.Proxy != "" {
		t.Fatalf("with the app's resolver: %+v", s)
	}
}

const scutilSample = `<dictionary> {
  ExceptionsList : <array> {
    0 : *.local
    1 : 169.254/16
    2 : 10.0.0.0/8
    3 : .corp.example
  }
  ExcludeSimpleHostnames : 1
  FTPPassive : 1
  HTTPEnable : 1
  HTTPPort : 7890
  HTTPProxy : 127.0.0.1
  HTTPSEnable : 1
  HTTPSPort : 7890
  HTTPSProxy : 127.0.0.1
  ProxyAutoConfigEnable : 1
  ProxyAutoConfigURLString : http://wpad.example/proxy.pac
  SOCKSEnable : 1
  SOCKSPort : 7891
  SOCKSProxy : 127.0.0.1
}
`

func TestParseScutil(t *testing.T) {
	c := parseScutil(scutilSample)
	if c.HTTP.String() != "http://127.0.0.1:7890" || c.HTTPS.String() != "http://127.0.0.1:7890" || c.SOCKS.String() != "socks5://127.0.0.1:7891" {
		t.Fatalf("%+v", c)
	}
	if !c.Simple || c.PAC != "http://wpad.example/proxy.pac" || len(c.Except) != 4 {
		t.Fatalf("%+v", c)
	}
	if c := parseScutil("<dictionary> {\n  HTTPEnable : 0\n}\n"); c.HTTP != nil || c.HTTPS != nil || c.PAC != "" {
		t.Fatalf("nothing set: %+v", c)
	}
}

func TestParseWinProxy(t *testing.T) {
	c := parseWinProxy("http=proxy:80;https=proxy:443;socks=s:1080", "<local>;*.corp;10.*")
	if c.HTTP.String() != "http://proxy:80" || c.HTTPS.String() != "http://proxy:443" || c.SOCKS.String() != "socks5://s:1080" {
		t.Fatalf("%+v", c)
	}
	if !c.excepted("intranet") || !c.excepted("a.corp") || c.excepted("example.com") {
		t.Fatalf("bypass list: %+v", c)
	}
	if c := parseWinProxy("127.0.0.1:7890", ""); c.HTTPS.String() != "http://127.0.0.1:7890" {
		t.Fatalf("one for all: %+v", c)
	}
}

func TestChildEnv(t *testing.T) {
	home := useHome(t)
	save(t, home, Setting{Mode: ModeCustom, URL: "http://u:p@proxy.example:3128", NoProxy: []string{"git.corp"}})
	env := ChildEnv("http://hub.lan:3535")
	for _, want := range []string{"HTTPS_PROXY=http://u:p@proxy.example:3128", "http_proxy=http://u:p@proxy.example:3128",
		"ALL_PROXY=http://u:p@proxy.example:3128", "NO_PROXY=127.0.0.1,localhost,::1,hub.lan,git.corp"} {
		if !slices.Contains(env, want) {
			t.Errorf("missing %s in %v", want, env)
		}
	}
	save(t, home, Setting{Mode: ModeOff})
	t.Setenv("HTTPS_PROXY", "http://inherited:1")
	got := Apply([]string{"HTTPS_PROXY=http://inherited:1", "HOME=/h"})
	if !slices.Equal(got, []string{"HOME=/h", "NO_PROXY=127.0.0.1,localhost,::1", "no_proxy=127.0.0.1,localhost,::1"}) {
		t.Fatalf("off: %v", got)
	}
	// system with the environment's proxy: kept, NO_PROXY gains loopback
	save(t, home, Setting{Mode: ModeSystem})
	t.Setenv("NO_PROXY", "a.example")
	got = ChildEnv()
	if !slices.Contains(got, "HTTPS_PROXY=http://inherited:1") || !slices.Contains(got, "NO_PROXY=127.0.0.1,localhost,::1,a.example") || slices.Contains(got, "HTTP_PROXY=http://inherited:1") {
		t.Fatalf("system: %v", got)
	}
	if e := EnvFor("direct"); slices.ContainsFunc(e, func(s string) bool { return strings.Contains(s, "inherited") }) {
		t.Fatalf("a provider's direct: %v", e)
	}
}

func TestRedact(t *testing.T) {
	raw := "http://me:pa%40ss@proxy.example:8080"
	r := Redact(raw)
	if r != "http://me:"+Hidden+"@proxy.example:8080" {
		t.Fatal(r)
	}
	if got := Unredact(r, raw); got != raw {
		t.Fatalf("unredact: %s", got)
	}
	if got := Unredact("http://me:"+Hidden+"@other:1", raw); strings.Contains(got, "pa") {
		t.Fatalf("another host got the password: %s", got)
	}
	if err := (Setting{Mode: ModeCustom, URL: "ftp://x:1"}).Check(); err == nil {
		t.Fatal("ftp accepted")
	}
	if err := (Setting{Mode: ModeCustom, URL: "http://u:secret@x"}).Check(); err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("no port: %v", err)
	}
}

// A port with 407 in it is not the proxy's answer 407.
func TestWhyProxyAuth(t *testing.T) {
	for text, want := range map[string]string{
		`Get "https://vendor.test/": proxyconnect tcp: dial tcp 127.0.0.1:40747: connect: connection refused`: "Cannot connect to the proxy",
		`Get "https://vendor.test/": Proxy Authentication Required`:                                           "The proxy refused the user name or password",
	} {
		if got := Why(errors.New(text)); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

func TestProbeUnreachableProxy(t *testing.T) {
	home := useHome(t)
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := ln.Addr().String()
	ln.Close()
	save(t, home, Setting{Mode: ModeCustom, URL: "http://" + addr})
	r := Probe(context.Background(), "https://vendor.test/")
	if r.OK() || r.Why != "Cannot connect to the proxy" {
		t.Fatalf("%+v", r)
	}
	px := newHTTPProxy(t, nil)
	save(t, home, Setting{Mode: ModeCustom, URL: px.URL})
	if r := Probe(context.Background(), "http://vendor.test/"); !r.OK() || r.Status != 200 {
		t.Fatalf("%+v", r)
	}
}

func TestChromeArgs(t *testing.T) {
	home := useHome(t)
	if a := ChromeArgs(); a != nil {
		t.Fatal(a)
	}
	save(t, home, Setting{Mode: ModeCustom, URL: "socks5://u:p@h:1", NoProxy: []string{"a", "b"}})
	if a := ChromeArgs(); !slices.Equal(a, []string{"--proxy-server=socks5://h:1", "--proxy-bypass-list=a;b"}) {
		t.Fatal(a)
	}
}

func mustURL(s string) *url.URL {
	u, err := url.Parse(s)
	if err != nil {
		panic(err)
	}
	return u
}
