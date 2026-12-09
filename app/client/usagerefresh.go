package client

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// UsageRefresher asks the Hub to read every account's usage now, when
// what it has is old (POST /paddock/usage/refresh); reading says whether
// a read began. The Subscriptions page asks when it opens.
type UsageRefresher interface {
	RefreshUsage(ctx context.Context) (reading bool, err error)
	// RefreshUsageNow is the Refresh button: a read even when nothing is
	// old (an account that could not be read is tried again).
	RefreshUsageNow(ctx context.Context) (reading bool, err error)
}

var _ UsageRefresher = (*Live)(nil)

func (l *Live) RefreshUsage(ctx context.Context) (bool, error) { return l.refreshUsage(ctx, "") }

func (l *Live) RefreshUsageNow(ctx context.Context) (bool, error) {
	return l.refreshUsage(ctx, "?force=1")
}

func (l *Live) refreshUsage(ctx context.Context, q string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(l.gateway.Base, "/")+"/paddock/usage/refresh"+q, nil)
	if err != nil {
		return false, err
	}
	res, err := httpClient(l.gateway.HTTP).Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, &gatewayError{"gateway: " + res.Status} // an older Hub has no such route
	}
	var out struct {
		Reading bool `json:"reading"`
	}
	err = json.NewDecoder(res.Body).Decode(&out)
	return out.Reading, err
}
