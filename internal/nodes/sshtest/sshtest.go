// Package sshtest is a small SSH server for tests: public-key login,
// "exec" requests run by the local shell, direct-tcpip (local port
// forwarding) and tcpip-forward (remote port forwarding). It stands in for
// a machine's sshd.
package sshtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"sync"

	"golang.org/x/crypto/ssh"
	"paddock/internal/proc"
)

// Server is a running test SSH server.
type Server struct {
	Addr    string
	HostKey ssh.Signer
	// Env is added to the environment of commands (e.g. HOME).
	Env []string
	// Exec, if set, answers every exec request instead of the local
	// shell (a machine whose shell is not sh, such as Windows): stdout
	// and the exit status. It may run concurrently.
	Exec func(cmd string, stdin []byte) (stdout string, code int)
	// Password, if set, is accepted for any user.
	Password string
	// AuthorizedKeys, if set, is an authorized_keys file whose keys are
	// accepted too (read at each login, as sshd does).
	AuthorizedKeys string

	ln       net.Listener
	cfg      *ssh.ServerConfig
	mu       sync.Mutex
	conns    map[*ssh.ServerConn]struct{}
	forwards map[*ssh.ServerConn][]net.Listener
	refuse   bool
}

// NewKey makes an ed25519 key pair for a client or host.
func NewKey() (ssh.Signer, ed25519.PrivateKey) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	s, _ := ssh.NewSignerFromKey(priv)
	return s, priv
}

// Start serves on 127.0.0.1 (addr "" picks a port), accepting the given
// client keys.
func Start(addr string, authorized ...ssh.PublicKey) (*Server, error) {
	host, _ := NewKey()
	s := &Server{HostKey: host, conns: map[*ssh.ServerConn]struct{}{}, forwards: map[*ssh.ServerConn][]net.Listener{}}
	s.cfg = &ssh.ServerConfig{PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
		for _, k := range authorized {
			if string(k.Marshal()) == string(key.Marshal()) {
				return &ssh.Permissions{}, nil
			}
		}
		if s.AuthorizedKeys != "" {
			b, _ := os.ReadFile(s.AuthorizedKeys)
			for len(b) > 0 {
				k, _, _, rest, err := ssh.ParseAuthorizedKey(b)
				if err != nil {
					break
				}
				if string(k.Marshal()) == string(key.Marshal()) {
					return &ssh.Permissions{}, nil
				}
				b = rest
			}
		}
		return nil, errors.New("unknown key")
	}}
	s.cfg.PasswordCallback = func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
		if s.Password != "" && string(pw) == s.Password {
			return &ssh.Permissions{}, nil
		}
		return nil, errors.New("wrong password")
	}
	s.cfg.AddHostKey(host)
	if err := s.listen(addr); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Server) listen(addr string) error {
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.ln, s.Addr = ln, ln.Addr().String()
	s.mu.Unlock()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return nil
}

// Port is the server's port.
func (s *Server) Port() int {
	_, p, _ := net.SplitHostPort(s.Addr)
	n, _ := strconv.Atoi(p)
	return n
}

// Close stops the server and drops every connection.
func (s *Server) Close() {
	s.mu.Lock()
	ln := s.ln
	s.mu.Unlock()
	ln.Close()
	s.DropAll()
}

// DropAll closes every connection (as a network failure would) and
// refuses new ones until Allow.
func (s *Server) DropAll() {
	s.mu.Lock()
	s.refuse = true
	var all []*ssh.ServerConn
	for c := range s.conns {
		all = append(all, c)
	}
	s.mu.Unlock()
	for _, c := range all {
		c.Close()
	}
}

// Allow accepts connections again after DropAll.
func (s *Server) Allow() {
	s.mu.Lock()
	s.refuse = false
	s.mu.Unlock()
}

func (s *Server) serve(nc net.Conn) {
	s.mu.Lock()
	refuse := s.refuse
	s.mu.Unlock()
	if refuse {
		nc.Close()
		return
	}
	sc, chans, reqs, err := ssh.NewServerConn(nc, s.cfg)
	if err != nil {
		nc.Close()
		return
	}
	s.mu.Lock()
	s.conns[sc] = struct{}{}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, sc)
		for _, l := range s.forwards[sc] {
			l.Close()
		}
		delete(s.forwards, sc)
		s.mu.Unlock()
		sc.Close()
	}()
	go s.globalRequests(sc, reqs)
	for nch := range chans {
		switch nch.ChannelType() {
		case "session":
			go s.session(nch)
		case "direct-tcpip":
			go s.directTCPIP(nch)
		default:
			_ = nch.Reject(ssh.UnknownChannelType, "unsupported")
		}
	}
}

func (s *Server) globalRequests(sc *ssh.ServerConn, reqs <-chan *ssh.Request) {
	for r := range reqs {
		switch r.Type {
		case "tcpip-forward":
			var p struct {
				Addr string
				Port uint32
			}
			if ssh.Unmarshal(r.Payload, &p) != nil {
				_ = r.Reply(false, nil)
				continue
			}
			ln, err := net.Listen("tcp", net.JoinHostPort(p.Addr, strconv.Itoa(int(p.Port))))
			if err != nil {
				_ = r.Reply(false, nil)
				continue
			}
			s.mu.Lock()
			s.forwards[sc] = append(s.forwards[sc], ln)
			s.mu.Unlock()
			port := uint32(ln.Addr().(*net.TCPAddr).Port)
			var reply []byte
			if p.Port == 0 {
				reply = binary.BigEndian.AppendUint32(nil, port)
			}
			_ = r.Reply(true, reply)
			go func() {
				for {
					c, err := ln.Accept()
					if err != nil {
						return
					}
					go func() {
						ra := c.RemoteAddr().(*net.TCPAddr)
						payload := ssh.Marshal(struct {
							Addr       string
							Port       uint32
							OriginAddr string
							OriginPort uint32
						}{p.Addr, port, ra.IP.String(), uint32(ra.Port)})
						ch, creqs, err := sc.OpenChannel("forwarded-tcpip", payload)
						if err != nil {
							c.Close()
							return
						}
						go ssh.DiscardRequests(creqs)
						pipe(ch, c)
					}()
				}
			}()
		case "cancel-tcpip-forward":
			_ = r.Reply(true, nil)
		default:
			if r.WantReply {
				_ = r.Reply(r.Type == "keepalive@openssh.com", nil)
			}
		}
	}
}

func (s *Server) directTCPIP(nch ssh.NewChannel) {
	var p struct {
		Host       string
		Port       uint32
		OriginHost string
		OriginPort uint32
	}
	if err := ssh.Unmarshal(nch.ExtraData(), &p); err != nil {
		_ = nch.Reject(ssh.Prohibited, "bad request")
		return
	}
	c, err := net.Dial("tcp", net.JoinHostPort(p.Host, strconv.Itoa(int(p.Port))))
	if err != nil {
		_ = nch.Reject(ssh.ConnectionFailed, err.Error())
		return
	}
	ch, reqs, err := nch.Accept()
	if err != nil {
		c.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	pipe(ch, c)
}

func (s *Server) session(nch ssh.NewChannel) {
	ch, reqs, err := nch.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	var env []string
	for r := range reqs {
		switch r.Type {
		case "env":
			var kv struct{ K, V string }
			if ssh.Unmarshal(r.Payload, &kv) == nil {
				env = append(env, kv.K+"="+kv.V)
			}
			_ = r.Reply(true, nil)
		case "exec":
			var p struct{ Command string }
			if ssh.Unmarshal(r.Payload, &p) != nil {
				_ = r.Reply(false, nil)
				return
			}
			_ = r.Reply(true, nil)
			if s.Exec != nil {
				// a scripted machine: the command, its stdin, and
				// what it prints and exits with
				in, _ := io.ReadAll(ch)
				out, code := s.Exec(p.Command, in)
				_, _ = io.WriteString(ch, out)
				_, _ = ch.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, uint32(code)))
				return
			}
			cmd := proc.Hide(exec.Command("/bin/sh", "-c", p.Command))
			cmd.Env = append(append(os.Environ(), s.Env...), env...)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = ch, ch, ch.Stderr()
			code := 0
			if err := cmd.Run(); err != nil {
				code = 1
				var ee *exec.ExitError
				if errors.As(err, &ee) {
					code = ee.ExitCode()
				} else {
					fmt.Fprintln(ch.Stderr(), err)
				}
			}
			_, _ = ch.SendRequest("exit-status", false, binary.BigEndian.AppendUint32(nil, uint32(code)))
			return
		default:
			if r.WantReply {
				_ = r.Reply(false, nil)
			}
		}
	}
}

func pipe(a io.ReadWriteCloser, b net.Conn) {
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(a, b)
		if cw, ok := a.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(b, a)
		if tc, ok := b.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
		done <- struct{}{}
	}()
	<-done
	<-done
	a.Close()
	b.Close()
}
