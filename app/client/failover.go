package client

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// FailoverSetter changes when the gateway switches accounts.
type FailoverSetter interface {
	SetFailover(ctx context.Context, mode string) error
}

var _ FailoverSetter = (*Live)(nil)

// TiersSetter makes a gateway group route by difficulty.
type TiersSetter interface {
	SetTiers(ctx context.Context, group string, tiers *Tiers) error
}

var _ TiersSetter = (*Live)(nil)

// SetTiers sets a group's difficulty tiers (made when missing); nil or
// empty tiers turn difficulty routing off for it.
func (l *Live) SetTiers(ctx context.Context, group string, tiers *Tiers) error {
	b, err := json.Marshal(map[string]any{"group": group, "tiers": tiers})
	if err != nil {
		return err
	}
	return l.putSettings(ctx, string(b))
}

// SetFailover sets the gateway's failover: "on", "quota" or "off".
func (l *Live) SetFailover(ctx context.Context, mode string) error {
	b, _ := json.Marshal(map[string]string{"failover": mode})
	return l.putSettings(ctx, string(b))
}

// putSettings sends one PUT /paddock/settings and refreshes the workspace.
func (l *Live) putSettings(ctx context.Context, body string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, strings.TrimRight(l.gateway.Base, "/")+"/paddock/settings",
		strings.NewReader(body))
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
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 512))
		return &importError{strings.TrimSpace("gateway: " + res.Status + " " + string(msg))}
	}
	l.notify(Change{Kind: "workspace"})
	return nil
}
