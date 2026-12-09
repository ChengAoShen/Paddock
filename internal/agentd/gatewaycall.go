package agentd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"paddock/internal/netproxy"
)

// gatewayCall sends method path to the gateway at base, never through a
// proxy, and gives up after three seconds. It reports whether the
// gateway answered 200, with out (when not nil) decoded from the reply.
func gatewayCall(ctx context.Context, method, base, path string, out any) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, base+path, nil)
	if err != nil {
		return false
	}
	resp, err := netproxy.Local.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	return out == nil || json.NewDecoder(resp.Body).Decode(out) == nil
}

// gatewayDrop tells the gateway that session is over, so the Claude Code
// runs the bridge keeps for it (idle, or waiting for a tool's result that
// will not come now) give their places back at once instead of after a
// minute and only when room is short. Not waited on; a gateway that is
// away or older is no matter.
func gatewayDrop(base, session string) {
	if base == "" || session == "" {
		return
	}
	go gatewayCall(context.Background(), "POST", base, "/paddock/sessions/"+url.PathEscape(session)+"/drop", nil)
}
