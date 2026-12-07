package client

import (
	"context"
	"net/http"
	"strings"
)

// FailoverSetter changes when the gateway switches accounts.
type FailoverSetter interface {
	SetFailover(ctx context.Context, mode string) error
}

var _ FailoverSetter = (*Live)(nil)

// SetFailover sets the gateway's failover: "on", "quota" or "off".
func (l *Live) SetFailover(ctx context.Context, mode string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, strings.TrimRight(l.gateway.Base, "/")+"/paddock/settings",
		strings.NewReader(`{"failover":"`+mode+`"}`))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &importError{"gateway: " + res.Status}
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}
