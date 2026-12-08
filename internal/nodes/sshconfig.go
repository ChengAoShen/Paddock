package nodes

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/user"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// sshTarget is a host as OpenSSH would connect to it after reading
// ~/.ssh/config.
type sshTarget struct {
	Alias          string // the name given (what Host patterns match)
	HostName       string
	User           string
	Port           string
	IdentityFiles  []string
	KnownHosts     []string
	ProxyJump      string
	IdentitiesOnly bool
}

func (t sshTarget) addr() string { return net.JoinHostPort(t.HostName, t.Port) }

// parseTarget splits "[ssh://][user@]host[:port]".
func parseTarget(s string) (userName, host, port string) {
	s = strings.TrimPrefix(s, "ssh://")
	if i := strings.LastIndexByte(s, '@'); i >= 0 {
		userName, s = s[:i], s[i+1:]
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		return userName, h, p
	}
	return userName, strings.Trim(s, "[]"), ""
}

// resolveSSH applies the user's ssh config (sshDir/config) to target.
// Values given in target win; otherwise the first value found wins, as in
// OpenSSH. Match blocks other than "Match all" are skipped.
func resolveSSH(sshDir, target string) sshTarget {
	u, host, port := parseTarget(target)
	t := sshTarget{Alias: host}
	seen := map[string]bool{}
	set := func(k, v string) {
		if k == "identityfile" || k == "userknownhostsfile" {
			for _, f := range splitArgs(v) {
				if k == "identityfile" {
					t.IdentityFiles = append(t.IdentityFiles, f)
				} else if !seen[k] {
					t.KnownHosts = append(t.KnownHosts, f)
				}
			}
			if k == "userknownhostsfile" {
				seen[k] = true
			}
			return
		}
		if seen[k] {
			return
		}
		seen[k] = true
		v = strings.Trim(v, `"`)
		switch k {
		case "hostname":
			t.HostName = v
		case "user":
			t.User = v
		case "port":
			t.Port = v
		case "proxyjump":
			t.ProxyJump = v
		case "identitiesonly":
			t.IdentitiesOnly = strings.EqualFold(v, "yes")
		}
	}
	readSSHConfig(filepath.Join(sshDir, "config"), sshDir, host, set, 0)
	if t.HostName == "" {
		t.HostName = host
	} else {
		t.HostName = strings.ReplaceAll(t.HostName, "%h", host)
	}
	if u != "" {
		t.User = u
	}
	if t.User == "" {
		if cu, err := user.Current(); err == nil {
			t.User = cu.Username
			if i := strings.LastIndexByte(t.User, '\\'); i >= 0 { // DOMAIN\user on Windows
				t.User = t.User[i+1:]
			}
		}
	}
	if port != "" {
		t.Port = port
	}
	if t.Port == "" {
		t.Port = "22"
	}
	if len(t.IdentityFiles) == 0 {
		for _, n := range []string{"id_ed25519", "id_ecdsa", "id_rsa"} {
			t.IdentityFiles = append(t.IdentityFiles, filepath.Join(sshDir, n))
		}
	}
	if len(t.KnownHosts) == 0 {
		t.KnownHosts = []string{filepath.Join(sshDir, "known_hosts")}
	}
	home := filepath.Dir(sshDir)
	expand := func(p string) string {
		p = strings.NewReplacer("%d", home, "%h", t.HostName, "%r", t.User, "%u", t.User, "%%", "%").Replace(p)
		if p == "~" || strings.HasPrefix(p, "~/") {
			p = filepath.Join(home, p[1:])
		}
		return p
	}
	for i := range t.IdentityFiles {
		t.IdentityFiles[i] = expand(t.IdentityFiles[i])
	}
	for i := range t.KnownHosts {
		t.KnownHosts[i] = expand(t.KnownHosts[i])
	}
	return t
}

func readSSHConfig(file, sshDir, host string, set func(k, v string), depth int) {
	if depth > 8 {
		return
	}
	f, err := os.Open(file)
	if err != nil {
		return
	}
	defer f.Close()
	active := true
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		k, v := splitKV(line)
		switch k {
		case "host":
			active = hostMatches(host, splitArgs(v))
		case "match":
			active = strings.EqualFold(strings.TrimSpace(v), "all")
		case "include":
			if !active {
				continue
			}
			for _, pat := range splitArgs(v) {
				if strings.HasPrefix(pat, "~/") {
					pat = filepath.Join(filepath.Dir(sshDir), pat[2:])
				} else if !filepath.IsAbs(pat) {
					pat = filepath.Join(sshDir, pat)
				}
				files, _ := filepath.Glob(pat)
				for _, inc := range files {
					readSSHConfig(inc, sshDir, host, set, depth+1)
				}
			}
		default:
			if active {
				set(k, v)
			}
		}
	}
}

func splitKV(line string) (string, string) {
	i := strings.IndexAny(line, " \t=")
	if i < 0 {
		return strings.ToLower(line), ""
	}
	k, rest := line[:i], strings.TrimLeft(line[i:], " \t")
	rest = strings.TrimLeft(strings.TrimPrefix(rest, "="), " \t")
	return strings.ToLower(k), rest
}

// splitArgs splits on spaces, keeping "double quoted" words together.
func splitArgs(s string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	for _, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case (r == ' ' || r == '\t') && !quoted:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func hostMatches(host string, patterns []string) bool {
	matched := false
	for _, p := range patterns {
		neg := strings.HasPrefix(p, "!")
		p = strings.TrimPrefix(p, "!")
		if ok, _ := path.Match(strings.ToLower(p), strings.ToLower(host)); ok {
			if neg {
				return false
			}
			matched = true
		}
	}
	return matched
}

// UnknownHostError is returned when the host's key is not in
// known_hosts: the caller shows the fingerprint to the user and retries
// with it as trust once they accept it.
type UnknownHostError struct {
	Host        string `json:"host"`
	Fingerprint string `json:"fingerprint"`
}

func (e *UnknownHostError) Error() string {
	return fmt.Sprintf("the host key of %s is not known (%s); confirm it and add the node again trusting that fingerprint", e.Host, e.Fingerprint)
}

// dialSSH connects to target the way `ssh target` would: ~/.ssh/config,
// the ssh agent and key files, known_hosts. trust is a key fingerprint
// the user accepted for a host not in known_hosts yet; it is added there.
func dialSSH(ctx context.Context, sshDir, target, trust string, cr sshCreds) (*ssh.Client, error) {
	c, err := dialSSHDepth(ctx, sshDir, target, trust, cr, 0)
	if err != nil && strings.Contains(err.Error(), "unable to authenticate") {
		return nil, &AuthError{Host: target, Tried: cr.Password != "", err: err}
	}
	return c, err
}

// sshCreds are what Paddock adds to the user's own ssh setup: the Hub's
// key, and a password while a node is being added (never stored).
type sshCreds struct {
	Key      ssh.Signer
	Password string
}

// AuthError is a host that refused every key: it needs a password once,
// to install the Hub's key (Tried: the password given was refused too).
type AuthError struct {
	Host  string
	Tried bool
	err   error
}

func (e *AuthError) Error() string {
	if e.Tried {
		return fmt.Sprintf("%s refused the password", e.Host)
	}
	return fmt.Sprintf("%s did not accept any ssh key; enter its password once to install Paddock's key", e.Host)
}

func (e *AuthError) Unwrap() error { return e.err }

func dialSSHDepth(ctx context.Context, sshDir, target, trust string, cr sshCreds, depth int) (*ssh.Client, error) {
	t := resolveSSH(sshDir, target)
	cfg := &ssh.ClientConfig{
		User:            t.User,
		Auth:            authMethods(t, cr),
		HostKeyCallback: hostKeyCallback(t, trust),
		Timeout:         20 * time.Second,
	}
	if t.ProxyJump != "" && !strings.EqualFold(t.ProxyJump, "none") && depth < 4 {
		hop := strings.TrimSpace(strings.Split(t.ProxyJump, ",")[0])
		jump, err := dialSSHDepth(ctx, sshDir, hop, "", sshCreds{Key: cr.Key}, depth+1)
		if err != nil {
			return nil, fmt.Errorf("proxy jump %s: %w", hop, err)
		}
		conn, err := jump.DialContext(ctx, "tcp", t.addr())
		if err != nil {
			jump.Close()
			return nil, err
		}
		c, chans, reqs, err := ssh.NewClientConn(conn, t.addr(), cfg)
		if err != nil {
			jump.Close()
			return nil, err
		}
		client := ssh.NewClient(c, chans, reqs)
		go func() { client.Wait(); jump.Close() }()
		return client, nil
	}
	d := net.Dialer{Timeout: 20 * time.Second, KeepAlive: 15 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", t.addr())
	if err != nil {
		return nil, err
	}
	c, chans, reqs, err := ssh.NewClientConn(conn, t.addr(), cfg)
	if err != nil {
		conn.Close()
		var uh *UnknownHostError
		if errors.As(err, &uh) {
			return nil, uh
		}
		return nil, err
	}
	return ssh.NewClient(c, chans, reqs), nil
}

func authMethods(t sshTarget, cr sshCreds) []ssh.AuthMethod {
	var signers []ssh.Signer
	var agentSigners func() ([]ssh.Signer, error)
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		if conn, err := net.Dial("unix", sock); err == nil {
			agentSigners = agent.NewClient(conn).Signers
		}
	}
	for _, f := range t.IdentityFiles {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if s, err := ssh.ParsePrivateKey(b); err == nil {
			signers = append(signers, s)
		}
		// Keys with a passphrase are used through the ssh agent.
	}
	methods := []ssh.AuthMethod{ssh.PublicKeysCallback(func() ([]ssh.Signer, error) {
		out := append([]ssh.Signer(nil), signers...)
		if agentSigners != nil {
			if more, err := agentSigners(); err == nil {
				out = append(out, more...)
			}
		}
		if cr.Key != nil {
			out = append(out, cr.Key)
		}
		return out, nil
	})}
	if pw := cr.Password; pw != "" {
		methods = append(methods, ssh.Password(pw),
			ssh.KeyboardInteractive(func(_, _ string, qs []string, echos []bool) ([]string, error) {
				ans := make([]string, len(qs))
				for i := range qs {
					if !echos[i] { // the password prompt; leave others empty
						ans[i] = pw
					}
				}
				return ans, nil
			}))
	}
	return methods
}

func hostKeyCallback(t sshTarget, trust string) ssh.HostKeyCallback {
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		var files []string
		for _, f := range t.KnownHosts {
			if _, err := os.Stat(f); err == nil {
				files = append(files, f)
			}
		}
		if len(files) > 0 {
			cb, err := knownhosts.New(files...)
			if err != nil {
				return err
			}
			err = cb(hostname, remote, key)
			var ke *knownhosts.KeyError
			if err == nil || !errors.As(err, &ke) {
				return err
			}
			if len(ke.Want) > 0 {
				return fmt.Errorf("the host key of %s changed (now %s): someone may be intercepting the connection; fix known_hosts if the change is expected", hostname, ssh.FingerprintSHA256(key))
			}
		}
		fp := ssh.FingerprintSHA256(key)
		if trust == "" || trust != fp {
			return &UnknownHostError{Host: hostname, Fingerprint: fp}
		}
		return addKnownHost(t.KnownHosts[0], hostname, key)
	}
}

func addKnownHost(file, hostname string, key ssh.PublicKey) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = fmt.Fprintln(f, knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key))
	return err
}

// portOf parses a port, 0 when not a number.
func portOf(s string) int { n, _ := strconv.Atoi(s); return n }

// SSHHost is a host the user's ssh config names, as the add-a-machine
// sheet offers it.
type SSHHost struct {
	Alias    string `json:"alias"`
	HostName string `json:"host_name,omitempty"`
	User     string `json:"user,omitempty"`
}

// ConfigHosts lists the Host names in sshDir/config (and the files it
// includes) that name one machine: no patterns.
func ConfigHosts(sshDir string) []SSHHost {
	seen := map[string]bool{}
	var out []SSHHost
	var walk func(file string, depth int)
	walk = func(file string, depth int) {
		if depth > 8 {
			return
		}
		f, err := os.Open(file)
		if err != nil {
			return
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || line[0] == '#' {
				continue
			}
			k, v := splitKV(line)
			switch k {
			case "host":
				for _, h := range splitArgs(v) {
					if h == "" || strings.ContainsAny(h, "*?!") || seen[h] {
						continue
					}
					seen[h] = true
					t := resolveSSH(sshDir, h)
					hn := t.HostName
					if hn == h {
						hn = ""
					}
					out = append(out, SSHHost{Alias: h, HostName: hn, User: t.User})
				}
			case "include":
				for _, pat := range splitArgs(v) {
					if strings.HasPrefix(pat, "~/") {
						pat = filepath.Join(filepath.Dir(sshDir), pat[2:])
					} else if !filepath.IsAbs(pat) {
						pat = filepath.Join(sshDir, pat)
					}
					files, _ := filepath.Glob(pat)
					for _, inc := range files {
						walk(inc, depth+1)
					}
				}
			}
		}
	}
	walk(filepath.Join(sshDir, "config"), 0)
	return out
}

// ConfigHosts lists the hosts in the Hub's ssh config.
func (h *Hub) ConfigHosts() []SSHHost { return ConfigHosts(h.opts.SSHDir) }
