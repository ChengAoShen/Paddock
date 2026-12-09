package agentd

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"paddock/internal/netproxy"
)

// gatewayDrop tells the gateway that session is over, so the Claude Code
// runs the bridge keeps for it (idle, or waiting for a tool's result that
// will not come now) give their places back at once instead of after a
// minute and only when room is short. Not waited on; a gateway that is
// away or older is no matter.
func gatewayDrop(base, session string) {
	if base == "" || session == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, "POST", base+"/paddock/sessions/"+url.PathEscape(session)+"/drop", nil)
		if err != nil {
			return
		}
		if resp, err := netproxy.Local.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
}
