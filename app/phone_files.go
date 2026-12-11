package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
)

// loopbackFileProxy serves filesHandler() on 127.0.0.1:0 behind a per-launch
// 32-byte secret path prefix so mobile WebViews (PDF, HTML, media with Range
// streaming) can read decrypted deliverables from an E2EE Hub without exposing
// them to other apps on the device.
type loopbackFileProxy struct {
	mu      sync.Mutex
	addr    string
	token   string
	ln      net.Listener
	srv     *http.Server
	handler http.Handler
}

var phoneFiles = &loopbackFileProxy{}

func (p *loopbackFileProxy) startLocked() error {
	if p.addr != "" {
		return nil
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	tok := hex.EncodeToString(raw[:])
	h := p.handler
	if h == nil {
		h = filesHandler()
	}
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rest, ok := strings.CutPrefix(r.URL.Path, "/")
		if !ok {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		got, tail, ok := strings.Cut(rest, "/")
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(tok)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + tail
		h.ServeHTTP(w, r2)
	})
	srv := &http.Server{Handler: mux}
	p.ln, p.srv, p.addr, p.token = ln, srv, ln.Addr().String(), tok
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("phone file proxy: %v", err)
		}
	}()
	return nil
}

// URL turns a relative filesHandler path ("/_files/..." or "/_play/...") into
// an authenticated loopback URL for mobile WebViews.
func (p *loopbackFileProxy) URL(rel string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.startLocked(); err != nil {
		log.Printf("phone file proxy start: %v", err)
		return rel
	}
	if !strings.HasPrefix(rel, "/") {
		rel = "/" + rel
	}
	return "http://" + p.addr + "/" + p.token + rel
}

func (p *loopbackFileProxy) close() {
	p.mu.Lock()
	srv, ln := p.srv, p.ln
	p.srv, p.ln, p.addr, p.token = nil, nil, "", ""
	p.mu.Unlock()
	if srv != nil {
		_ = srv.Close()
	}
	if ln != nil {
		_ = ln.Close()
	}
}
