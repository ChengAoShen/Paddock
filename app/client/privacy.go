package client

import (
	"context"
	"encoding/json"
)

// SetMask turns masking on or off on the Hub's gateway.
func (l *Live) SetMask(ctx context.Context, on bool) error {
	b, _ := json.Marshal(map[string]bool{"mask": on})
	return l.putSettings(ctx, string(b))
}

// SetMask turns the sample's masking on or off.
func (m *Mock) SetMask(ctx context.Context, on bool) error {
	m.mu.Lock()
	m.st.ws.Mask = &on
	m.notify(Change{Kind: "workspace"})
	m.mu.Unlock()
	return nil
}
