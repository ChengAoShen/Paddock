package nodes

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// DefaultHubPort is where a Hub accepts dial-in nodes.
const DefaultHubPort = "3537"

// identity is a long-lived TLS key pair with a self-signed certificate,
// pinned by its fingerprint (there is no CA: the pairing code
// authenticates the first exchange).
type identity struct {
	cert tls.Certificate
	key  ed25519.PrivateKey
	fp   string
}

func loadIdentity(dir, prefix, cn string) (*identity, error) {
	keyPath, certPath := filepath.Join(dir, prefix+".key"), filepath.Join(dir, prefix+".crt")
	kb, err1 := os.ReadFile(keyPath)
	cb, err2 := os.ReadFile(certPath)
	if err1 != nil || err2 != nil {
		_, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
		tmpl := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: cn},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(30, 0, 0),
			KeyUsage:    x509.KeyUsageDigitalSignature,
			ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, priv.Public(), priv)
		if err != nil {
			return nil, err
		}
		pk, _ := x509.MarshalPKCS8PrivateKey(priv)
		kb = pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pk})
		cb = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(keyPath, kb, 0o600); err != nil {
			return nil, err
		}
		if err := os.WriteFile(certPath, cb, 0o644); err != nil {
			return nil, err
		}
	}
	cert, err := tls.X509KeyPair(cb, kb)
	if err != nil {
		return nil, err
	}
	key, ok := cert.PrivateKey.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("identity key is not ed25519")
	}
	return &identity{cert: cert, key: key, fp: fingerprint(cert.Certificate[0])}, nil
}

func fingerprint(der []byte) string {
	s := sha256.Sum256(der)
	return hex.EncodeToString(s[:])
}

func peerFingerprint(c *tls.Conn) string {
	st := c.ConnectionState()
	if len(st.PeerCertificates) == 0 {
		return ""
	}
	return fingerprint(st.PeerCertificates[0].Raw)
}

// proof binds a pairing code to both ends' certificates: a man in the
// middle sees other certificates, so the proofs it relays do not verify.
func proof(code, label, hubFP, nodeFP string) string {
	m := hmac.New(sha256.New, []byte(normCode(code)))
	fmt.Fprintf(m, "paddock-node-join\n%s\n%s\n%s", label, hubFP, nodeFP)
	return hex.EncodeToString(m.Sum(nil))
}

func normCode(c string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(c))
}

// newCode is a one-time pairing code: 12 base32 characters (60 bits) as
// XXXX-XXXX-XXXX.
func newCode() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	s := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b[:])[:12]
	return s[:4] + "-" + s[4:8] + "-" + s[8:]
}

// hello is the first line each side sends on a dial-in connection.
type hello struct {
	Type    string `json:"type"` // join | connect (node); ok | error (Hub)
	Name    string `json:"name,omitempty"`
	Proof   string `json:"proof,omitempty"`
	OS      string `json:"os,omitempty"`
	Arch    string `json:"arch,omitempty"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

func writeHello(w io.Writer, h hello) error {
	b, _ := json.Marshal(h)
	_, err := w.Write(append(b, '\n'))
	return err
}

// readHello reads one line byte by byte (nothing after it is consumed:
// the SSH protocol follows on the same connection).
func readHello(r io.Reader) (hello, error) {
	var h hello
	var line []byte
	b := make([]byte, 1)
	for len(line) < 64<<10 {
		if _, err := io.ReadFull(r, b); err != nil {
			return h, err
		}
		if b[0] == '\n' {
			return h, json.Unmarshal(line, &h)
		}
		line = append(line, b[0])
	}
	return h, errors.New("hello too long")
}

// JoinConfig is a dial-in node's link to its Hub (node.json).
type JoinConfig struct {
	Hub            string    `json:"hub"` // host:port
	HubFingerprint string    `json:"hub_fingerprint"`
	Name           string    `json:"name"`
	Joined         time.Time `json:"joined"`
}

// JoinFile is where a joined node keeps its JoinConfig.
func JoinFile(home string) string { return filepath.Join(home, "node.json") }

// LoadJoin reads node.json; ok is false when this machine joined no Hub.
func LoadJoin(home string) (JoinConfig, bool) {
	var c JoinConfig
	b, err := os.ReadFile(JoinFile(home))
	if err != nil || json.Unmarshal(b, &c) != nil || c.Hub == "" {
		return c, false
	}
	return c, true
}

func nodeIdentity(home string) (*identity, error) {
	host, _ := os.Hostname()
	return loadIdentity(filepath.Join(home, "node"), "node", "paddock-node "+host)
}

func withPort(addr, port string) string {
	if _, _, err := net.SplitHostPort(addr); err == nil {
		return addr
	}
	return net.JoinHostPort(strings.Trim(addr, "[]"), port)
}

// Join pairs this machine with the Hub at hubAddr using a one-time code
// shown by the Hub (`paddock node invite`), and saves node.json in home.
func Join(ctx context.Context, home, hubAddr, code, name string) (JoinConfig, error) {
	return JoinVia(ctx, nil, home, hubAddr, code, name)
}

// Dialer reaches a Hub's address: nil is a TCP connection. A desktop app
// paired with the Hub reaches it over its device link instead (a forward
// of the Hub's loopback port), which works where TCP does not (a relay).
type Dialer func(ctx context.Context, addr string) (net.Conn, error)

// JoinVia is Join with the Hub reached through dial.
func JoinVia(ctx context.Context, dial Dialer, home, hubAddr, code, name string) (JoinConfig, error) {
	id, err := nodeIdentity(home)
	if err != nil {
		return JoinConfig{}, err
	}
	hubAddr = withPort(hubAddr, DefaultHubPort)
	conn, err := dialHub(ctx, id, hubAddr, "", dial)
	if err != nil {
		return JoinConfig{}, err
	}
	defer conn.Close()
	hubFP := peerFingerprint(conn)
	if name == "" {
		name, _ = os.Hostname()
	}
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	if err := writeHello(conn, hello{Type: "join", Name: name, Proof: proof(code, "node", hubFP, id.fp), OS: runtime.GOOS, Arch: runtime.GOARCH, Version: SelfVersion()}); err != nil {
		return JoinConfig{}, err
	}
	rep, err := readHello(bufio.NewReader(conn))
	if err != nil {
		return JoinConfig{}, fmt.Errorf("hub: %w", err)
	}
	if rep.Type != "ok" {
		return JoinConfig{}, fmt.Errorf("hub refused: %s", rep.Error)
	}
	if !hmac.Equal([]byte(rep.Proof), []byte(proof(code, "hub", hubFP, id.fp))) {
		return JoinConfig{}, errors.New("the hub could not prove it knows the code: wrong address, or the connection is being intercepted")
	}
	c := JoinConfig{Hub: hubAddr, HubFingerprint: hubFP, Name: rep.Name, Joined: time.Now().UTC()}
	b, _ := json.MarshalIndent(c, "", "  ")
	if err := os.MkdirAll(home, 0o700); err != nil {
		return c, err
	}
	return c, os.WriteFile(JoinFile(home), b, 0o600)
}

// dialHub opens TLS to the Hub with this node's certificate; pin, when
// set, is the Hub certificate's fingerprint it must have. dial (nil: TCP)
// carries the connection.
func dialHub(ctx context.Context, id *identity, addr, pin string, dial Dialer) (*tls.Conn, error) {
	if dial == nil {
		d := &net.Dialer{Timeout: 20 * time.Second, KeepAlive: 15 * time.Second}
		dial = func(ctx context.Context, addr string) (net.Conn, error) { return d.DialContext(ctx, "tcp", addr) }
	}
	dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	raw, err := dial(dctx, addr)
	cancel()
	if err != nil {
		return nil, err
	}
	conn := tls.Client(raw, &tls.Config{
		Certificates:       []tls.Certificate{id.cert},
		InsecureSkipVerify: true, // self-signed: verified by pin or by the pairing proof
		MinVersion:         tls.VersionTLS13,
		ServerName:         "paddock-hub",
		VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
			if len(raw) == 0 {
				return errors.New("hub sent no certificate")
			}
			if pin != "" && fingerprint(raw[0]) != pin {
				return errors.New("hub certificate changed: re-join the hub with a new code if it was reinstalled")
			}
			return nil
		},
	})
	hctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := conn.HandshakeContext(hctx); err != nil {
		raw.Close()
		return nil, err
	}
	return conn, nil
}
