package client

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// KindLAN is the kind of a pool borrowed from another machine's Hub on
// the local network (internal/lanshare): in Subscriptions it shows as
// "From <that machine>".
const KindLAN = "lan-pool"

// LANShare is Settings › Privacy's sharing of the pool on the local
// network (GET /paddock/share): the switch, where the Hub listens, the
// machines that may borrow it, and the pools of other machines this one
// uses.
type LANShare struct {
	On        bool        `json:"on"`
	Listening bool        `json:"listening"`
	Addrs     []string    `json:"addrs,omitempty"`
	Problem   *LANProblem `json:"problem,omitempty"`
	Peers     []LANPeer   `json:"peers"`
	Sources   []LANSource `json:"sources"`
}

// LANProblem is why the Hub does not share (sharing was turned off): its
// port is another program's (InUse), or its listener failed.
type LANProblem struct {
	Port  int    `json:"port,omitempty"`
	InUse bool   `json:"in_use,omitempty"`
	Error string `json:"error"`
}

// LANPeer is a machine that may borrow this Hub's pool.
type LANPeer struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Platform string    `json:"platform,omitempty"`
	PairedAt time.Time `json:"paired_at"`
	Limits   LANLimits `json:"limits"`
	Today    LANUse    `json:"today"`
	Total    LANUse    `json:"total"`
	LastUsed time.Time `json:"last_used,omitzero"`
}

// LANLimits are what a machine may use a day (0: no limit).
type LANLimits struct {
	RequestsDay int   `json:"requests_day,omitempty"`
	TokensDay   int64 `json:"tokens_day,omitempty"`
}

// LANUse is what a machine used.
type LANUse struct {
	Requests  int   `json:"requests"`
	TokensIn  int64 `json:"tokens_in"`
	TokensOut int64 `json:"tokens_out"`
}

// LANSource is another machine's pool this one uses.
type LANSource struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	First    bool      `json:"first,omitempty"`
	Models   int       `json:"models"`
	PairedAt time.Time `json:"paired_at"`
}

// LANOffer is a one-time code for a machine to join.
type LANOffer struct {
	Code    string    `json:"code"`
	Link    string    `json:"link"`
	Expires time.Time `json:"expires"`
}

// LANSharer shares the pool on the local network, and borrows others'.
type LANSharer interface {
	LANShare(ctx context.Context) (*LANShare, error)
	SetLANShare(ctx context.Context, on bool) error
	LANOffer(ctx context.Context) (*LANOffer, error)
	SetPeerLimits(ctx context.Context, id string, l LANLimits) error
	RemovePeer(ctx context.Context, id string) error
	JoinPool(ctx context.Context, code string) error
	SetSourceFirst(ctx context.Context, id string, first bool) error
	LeavePool(ctx context.Context, id string) error
}

var (
	_ LANSharer = (*Live)(nil)
	_ LANSharer = (*Mock)(nil)
)

// share sends one request to the gateway's /paddock/share routes.
func (l *Live) share(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(l.gateway.Base, "/")+"/paddock/share"+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound && path == "" {
		return ErrUnsupported // a gateway from before sharing
	}
	if res.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return &gatewayError{strings.TrimSpace(fmt.Sprintf("%s %s", res.Status, msg))}
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out)
	}
	if method != http.MethodGet {
		l.notify(Change{Kind: "workspace"})
	}
	return nil
}

func (l *Live) LANShare(ctx context.Context) (*LANShare, error) {
	var s LANShare
	return &s, l.share(ctx, http.MethodGet, "", nil, &s)
}

func (l *Live) SetLANShare(ctx context.Context, on bool) error {
	return l.share(ctx, http.MethodPut, "", map[string]bool{"on": on}, nil)
}

func (l *Live) LANOffer(ctx context.Context) (*LANOffer, error) {
	var o LANOffer
	return &o, l.share(ctx, http.MethodPost, "/offers", nil, &o)
}

func (l *Live) SetPeerLimits(ctx context.Context, id string, lim LANLimits) error {
	return l.share(ctx, http.MethodPut, "/peers/"+url.PathEscape(id), lim, nil)
}

func (l *Live) RemovePeer(ctx context.Context, id string) error {
	return l.share(ctx, http.MethodDelete, "/peers/"+url.PathEscape(id), nil, nil)
}

func (l *Live) JoinPool(ctx context.Context, code string) error {
	return l.share(ctx, http.MethodPost, "/sources", map[string]string{"code": strings.TrimSpace(code)}, nil)
}

func (l *Live) SetSourceFirst(ctx context.Context, id string, first bool) error {
	return l.share(ctx, http.MethodPut, "/sources/"+url.PathEscape(id), map[string]bool{"first": first}, nil)
}

func (l *Live) LeavePool(ctx context.Context, id string) error {
	return l.share(ctx, http.MethodDelete, "/sources/"+url.PathEscape(id), nil, nil)
}
