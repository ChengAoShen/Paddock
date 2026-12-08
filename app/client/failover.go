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

// AccountsRescanner has the gateway pick up accounts signed in to the
// homes Paddock manages; restart: a subscription new to the gateway
// needs Paddock restarted.
type AccountsRescanner interface {
	RescanAccounts(ctx context.Context) (added int, restart bool, err error)
}

// StrategySetter sets how a provider's accounts take turns.
type StrategySetter interface {
	SetStrategy(ctx context.Context, provider, strategy string) error
}

var (
	_ AccountsRescanner = (*Live)(nil)
	_ StrategySetter    = (*Live)(nil)
)

func (l *Live) RescanAccounts(ctx context.Context) (int, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(l.gateway.Base, "/")+"/paddock/accounts/rescan", nil)
	if err != nil {
		return 0, false, err
	}
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return 0, false, err
	}
	defer res.Body.Close()
	var out struct {
		Added   int  `json:"added"`
		Restart bool `json:"restart"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
		return 0, false, err
	}
	l.notify(Change{Kind: "workspace"})
	return out.Added, out.Restart, nil
}

// SetStrategy sets provider's account order: smart (""), order, rotate,
// usage or pace.
func (l *Live) SetStrategy(ctx context.Context, provider, strategy string) error {
	b, _ := json.Marshal(map[string]string{"provider": provider, "strategy": strategy})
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
