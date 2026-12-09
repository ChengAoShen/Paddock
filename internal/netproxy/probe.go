package netproxy

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"
)

// Targets are what the settings' Test asks: a neutral address and a
// vendor's API (which answers 401 without an account: reachable).
var Targets = []string{"https://cp.cloudflare.com/generate_204", "https://api.anthropic.com/v1/models"}

// Result is one probe's answer.
type Result struct {
	URL    string
	Status int // the HTTP status; 0 when none came
	Took   time.Duration
	// Why is what went wrong in a few plain English words (the app
	// translates them), "" when the address answered.
	Why string
	Err string // the error itself, the proxy's password hidden
}

// OK: the address answered (any HTTP status).
func (r Result) OK() bool { return r.Status != 0 }

// Probe makes one small request to target through the setting in use.
func Probe(ctx context.Context, target string) Result {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r := Result{URL: target}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		r.Why, r.Err = "Not an address", err.Error()
		return r
	}
	c := &http.Client{Transport: Transport(), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	start := time.Now()
	res, err := c.Do(req)
	r.Took = time.Since(start)
	if err != nil {
		r.Why, r.Err = Why(err), Mask(err.Error())
		return r
	}
	res.Body.Close()
	r.Status = res.StatusCode
	return r
}

// Why says what a connection error means, in a few plain English words.
func Why(err error) string {
	s := strings.ToLower(err.Error())
	var dns *net.DNSError
	var op *net.OpError
	proxy := strings.Contains(s, "proxyconnect") || strings.Contains(s, "socks connect")
	switch {
	case strings.Contains(s, "proxy authentication required") || strings.Contains(s, "407") ||
		strings.Contains(s, "username/password authentication failed"):
		return "The proxy refused the user name or password"
	case proxy && errors.As(err, &dns):
		return "The proxy's address was not found"
	case proxy && (strings.Contains(s, "refused") || strings.Contains(s, "timeout") || strings.Contains(s, "deadline")):
		return "Cannot connect to the proxy"
	case errors.As(err, &dns):
		return "The address was not found"
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(s, "timeout") || strings.Contains(s, "deadline"):
		return "No answer in time"
	case strings.Contains(s, "refused"):
		return "The connection was refused"
	case strings.Contains(s, "tls") || strings.Contains(s, "x509") || strings.Contains(s, "certificate"):
		return "The secure connection failed"
	case proxy:
		return "The proxy failed"
	case errors.As(err, &op):
		return "The connection failed"
	}
	return "The request failed"
}
