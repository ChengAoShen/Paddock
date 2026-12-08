package client

import (
	"io"
	"net/http"
	"strings"
)

// RefusedError is the Hub refusing a request of this device over the
// device link (internal/remote: a 403 with X-Paddock-Refusal, or from a
// Hub before that, "forbidden: device permission is …"). Its Error is a
// sentence for people; Raw is what the Hub said, for the log.
type RefusedError struct {
	Hub  string // the Hub's name
	Code string // hub_only, needs_full…; "" from an older Hub
	Raw  string
	// OldHub: a Hub from before devices with full permission could manage
	// its subscriptions refused one that has it.
	OldHub bool
}

func (e *RefusedError) Error() string {
	if e.OldHub {
		return "Update Paddock on " + e.Hub + " to manage subscriptions from here; until then add them on that machine"
	}
	return e.Hub + " does not allow this from another machine"
}

// refusalHeader is remote.RefusalHeader.
const refusalHeader = "X-Paddock-Refusal"

// oldRefusal starts what a Hub before refusalHeader answers.
const oldRefusal = "forbidden: device permission is "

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
	if code == "" && !strings.HasPrefix(body, oldRefusal) {
		// agentd's or the gateway's own 403: theirs to say
		res.Body.Close()
		res.Body = io.NopCloser(strings.NewReader(string(b)))
		return res, nil
	}
	res.Body.Close()
	e := &RefusedError{Hub: t.hub, Code: code, Raw: body}
	// An older Hub let devices only read its gateway: refusing a full
	// device a gateway request is what a newer one would allow.
	if code == "" && r.URL.Host == "gateway" && strings.TrimPrefix(body, oldRefusal) == `"full"` {
		e.OldHub = true
	}
	return nil, e
}
