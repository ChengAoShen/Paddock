package client

import (
	"io"
	"net/http"
	"strings"
)

// RefusedError is the Hub refusing a request of this device over the
// device link (internal/remote: a 403 with X-Paddock-Refusal). Its Error
// is a sentence for people; Raw is what the Hub said, for the log.
type RefusedError struct {
	Hub  string // the Hub's name
	Code string // hub_only, needs_full…
	Raw  string
}

func (e *RefusedError) Error() string {
	return e.Hub + " does not allow this from another machine"
}

// refusalHeader is remote.RefusalHeader.
const refusalHeader = "X-Paddock-Refusal"

// refusingTransport turns the Hub's refusals into RefusedError, so no
// page shows the Hub's raw answer.
type refusingTransport struct {
	next http.RoundTripper
	hub  string
}

func (t *refusingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	res, err := t.next.RoundTrip(r)
	if err != nil || res.StatusCode != http.StatusForbidden {
		return res, err
	}
	code := res.Header.Get(refusalHeader)
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	body := strings.TrimSpace(string(b))
	if code == "" {
		// agentd's or the gateway's own 403: theirs to say
		res.Body.Close()
		res.Body = io.NopCloser(strings.NewReader(string(b)))
		return res, nil
	}
	res.Body.Close()
	return nil, &RefusedError{Hub: t.hub, Code: code, Raw: body}
}
