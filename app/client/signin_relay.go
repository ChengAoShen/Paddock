package client

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// A sign-in runs on the Hub (internal/signin), but the browser that
// signs in may be on a joined machine: the vendor sends it back to
// localhost on the machine it runs on, where the Hub's listener is not.
// The app there listens on that port itself and hands what the browser
// brought to the Hub, as pasting the page's address does.

// ErrNoCallback: the sign-in's page sends the browser to no port on
// this machine (Copilot's device code; Claude's page showing a code).
var ErrNoCallback = errors.New("the sign-in sends the browser back to no port here")

// RelayPages is what the browser shows once the callback is handed on,
// in the app's language.
type RelayPages struct {
	Done   string // "Signed in. Go back to Paddock."
	Failed string // "The sign-in did not finish. Go back to Paddock."
}

// RelayWait bounds a relay the app forgets to close: a sign-in waits 10
// minutes on the Hub.
var RelayWait = 11 * time.Minute

// CallbackRelay listens on a sign-in's loopback callback port on this
// machine and hands the address the browser comes back to to the Hub.
type CallbackRelay struct {
	srvs []*http.Server
	lns  []net.Listener // closed here too: a Serve not yet running would let go late
	stop chan struct{}
	once sync.Once

	mu   sync.Mutex // one callback handed on at a time
	done bool       // the Hub took one: later ones are told so
}

// redirectOf is the loopback port and path a sign-in's page sends the
// browser back to.
func redirectOf(s *SignIn) (port, path string, ok bool) {
	u, err := url.Parse(s.URL)
	if err != nil {
		return "", "", false
	}
	r, err := url.Parse(u.Query().Get("redirect_uri"))
	if err != nil || r.Scheme != "http" || r.Port() == "" {
		return "", "", false
	}
	switch strings.ToLower(r.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
	default:
		return "", "", false
	}
	path = r.Path
	if path == "" {
		path = "/"
	}
	return r.Port(), path, true
}

// RelayCallback listens on the loopback port s's page sends the browser
// back to; a callback that comes is given to paste whole (the Hub's
// /paddock/signin/{id}/paste), and result hears how that went. It
// fails with ErrNoCallback, or when the port is taken: then the paste
// box is the way. The address is never logged: it carries the code.
func RelayCallback(s *SignIn, paste func(ctx context.Context, text string) (*SignIn, error),
	result func(*SignIn, error), pages RelayPages) (*CallbackRelay, error) {
	port, path, ok := redirectOf(s)
	if !ok || s.State != "waiting" {
		return nil, ErrNoCallback
	}
	// "localhost" may be either address to the browser: IPv4 is needed,
	// IPv6 is had when it can be
	ln4, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return nil, fmt.Errorf("port %s is taken on this machine", port)
	}
	lns := []net.Listener{ln4}
	if ln6, err := net.Listen("tcp", net.JoinHostPort("::1", port)); err == nil {
		lns = append(lns, ln6)
	}
	r := &CallbackRelay{lns: lns, stop: make(chan struct{})}
	mux := http.NewServeMux()
	mux.HandleFunc(path, func(w http.ResponseWriter, req *http.Request) {
		r.callback(w, req, port, paste, result, pages)
	})
	for _, ln := range lns {
		srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
		r.srvs = append(r.srvs, srv)
		go func() { _ = srv.Serve(ln) }()
	}
	wait := RelayWait
	go func() {
		select {
		case <-r.stop:
		case <-time.After(wait):
			r.Close()
		}
	}()
	return r, nil
}

func (r *CallbackRelay) callback(w http.ResponseWriter, req *http.Request, port string,
	paste func(context.Context, string) (*SignIn, error), result func(*SignIn, error), pages RelayPages) {
	// only the browser's own visit: a page of a rebound name gets nothing
	switch h, p, _ := net.SplitHostPort(req.Host); {
	case p != port:
		http.NotFound(w, req)
		return
	case h == "localhost", h == "127.0.0.1", h == "::1":
	default:
		http.NotFound(w, req)
		return
	}
	if req.Method != http.MethodGet || req.URL.RawQuery == "" {
		http.NotFound(w, req)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done {
		relayPage(w, true, pages.Done, "")
		return
	}
	text := "http://localhost:" + port + req.URL.RequestURI()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	s, err := paste(ctx, text)
	if err == nil && s != nil && s.State == "failed" {
		err = errors.New(s.Message)
	}
	if result != nil {
		result(s, err)
	}
	if err != nil {
		// the Hub's reason, never the address
		relayPage(w, false, pages.Failed, err.Error())
		return
	}
	r.done = true
	relayPage(w, true, pages.Done, "")
	go r.Close() // after this page: Close lets it finish
}

// Close stops listening; the sign-in ended, was canceled or timed out.
func (r *CallbackRelay) Close() {
	if r == nil {
		return
	}
	r.once.Do(func() {
		close(r.stop)
		// the port goes at once; a browser being answered still gets its page
		for _, ln := range r.lns {
			_ = ln.Close()
		}
		for _, srv := range r.srvs {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				if srv.Shutdown(ctx) != nil {
					_ = srv.Close()
				}
			}()
		}
	})
}

// relayPage is the browser's last page: title, and why when it failed.
func relayPage(w http.ResponseWriter, ok bool, title, why string) {
	status := http.StatusOK
	if !ok {
		status = http.StatusBadRequest
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>Paddock</title>
<body style="font:15px -apple-system,system-ui,sans-serif;display:grid;place-items:center;height:90vh;margin:0;color:#222">
<div style="text-align:center"><h2 style="margin:0 0 8px">%s</h2><p style="color:#666;margin:0">%s</p></div>`,
		html.EscapeString(title), html.EscapeString(why))
}
